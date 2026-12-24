package chat

import (
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// RetiredModelSwitch records that a turn named a retired generation model
// for Domain and the service moved it to the successor (#329 follow-up). The
// generation step of that domain tells the Agent so (result model_note).
// Domain is ModelShapeMultiviewTo3D when the turn's structured multiview
// request named the model: that is not a pick of the 3D domain (#1391).
type RetiredModelSwitch struct {
	Domain   string `json:"Domain"`
	From     string `json:"From"`
	FromName string `json:"FromName"`
	To       string `json:"To"`
	ToName   string `json:"ToName"`
}

// retiredModelIndex maps every name a pick or lock may use for a retired model
// to its entry: the model_id the picker sends, the "provider/model" pair and
// the model's Offering ids, the three forms the generation tools match (#844).
func retiredModelIndex(entries []catalog.RetiredModelSuccessor) map[string]catalog.RetiredModelSuccessor {
	if len(entries) == 0 {
		return nil
	}
	index := make(map[string]catalog.RetiredModelSuccessor, len(entries))
	for _, entry := range entries {
		index[entry.ModelID] = entry
		if entry.ProviderID != "" {
			index[entry.ProviderID+"/"+entry.ModelID] = entry
		}
		for _, offeringID := range entry.OfferingIDs {
			index[offeringID] = entry
		}
	}
	return index
}

// currentModel is the model a pick stands for today: the successor of a
// retired model, otherwise the pick itself.
func (service *Service) currentModel(model string) string {
	if entry, retired := service.retiredModels[model]; retired {
		return entry.SuccessorModelID
	}
	return model
}

// currentLock is the lock a stored lock stands for today. A lock on a retired
// Offering id moves to the successor's Offering of the same capability, not
// to the bare successor model_id: a lock on an Offering id applies to its own
// capability only (ApplicableModelLock), and the bare model_id would extend
// it to every capability of the successor. Other names move as currentModel.
func (service *Service) currentLock(lock string) string {
	return successorName(service.retiredModels, lock)
}

func successorName(index map[string]catalog.RetiredModelSuccessor, name string) string {
	if entry, retired := index[name]; retired {
		if successor, ok := entry.SuccessorOfferingIDs[name]; ok {
			return successor
		}
		return entry.SuccessorModelID
	}
	return name
}

// RetiredModelSuccessors returns the rule currentLock applies, for a stored
// name read outside the chat service (a production plan's pins, #1391).
func RetiredModelSuccessors(entries []catalog.RetiredModelSuccessor) func(string) string {
	index := retiredModelIndex(entries)
	return func(name string) string { return successorName(index, strings.TrimSpace(name)) }
}

// moveRetiredModels moves the turn's picks of retired models to their
// successors, the domain in view (AIModel) and every other domain
// (DomainModels), and records each switch once per domain. The request's
// own map is not changed.
//
// The session's explicit locks (ExplicitModel3D, ExplicitModelImage), frozen
// into the options from the stored session before this runs, move the same
// way and stay locks (#380); a lock left on a retired model would make every
// tool of its domain refuse. Only the turn's copy changes: the session row is
// the person's own click and is not rewritten (a restored or replaced pick is
// not either), so each turn moves it again, and a lock switch is not recorded
// in RetiredModels, which would repeat its note on every turn. The index holds
// only models that have a successor, so a model without one, in a lock as in
// a pick, is left as it is.
func (service *Service) moveRetiredModels(options *TurnOptions) {
	options.RetiredModels = nil
	if len(service.retiredModels) == 0 {
		return
	}
	recorded := map[string]bool{}
	record := func(domain, model string) {
		entry, retired := service.retiredModels[model]
		if !retired || domain == "" || recorded[domain] {
			return
		}
		recorded[domain] = true
		options.RetiredModels = append(options.RetiredModels, RetiredModelSwitch{
			Domain: domain, From: entry.ModelID, FromName: entry.ModelName,
			To: entry.SuccessorModelID, ToName: entry.SuccessorModelName,
		})
	}
	record(options.CreativeDomain, options.AIModel)
	options.AIModel = service.currentModel(options.AIModel)
	options.ExplicitModel3D = service.currentLock(options.ExplicitModel3D)
	options.ExplicitModelImage = service.currentLock(options.ExplicitModelImage)
	if len(options.DomainModels) == 0 {
		return
	}
	domains := make([]string, 0, len(options.DomainModels))
	for domain := range options.DomainModels {
		domains = append(domains, domain)
	}
	slices.Sort(domains)
	moved := make(map[string]string, len(options.DomainModels))
	for _, domain := range domains {
		model := options.DomainModels[domain]
		record(domain, model)
		moved[domain] = service.currentModel(model)
	}
	options.DomainModels = moved
}

// moveRetiredMultiview moves the model of the turn's structured multiview
// request as currentLock moves a lock (#1391). A request may name a retired
// model from before it was retired: an old message sent again, a card answer
// carrying its message's request, or a tab opened earlier. The request is
// copied, because it may be the one a stored message holds. The switch is
// recorded for the step's note; it stays after moveRetiredModels, which starts
// the record anew.
func (service *Service) moveRetiredMultiview(options *TurnOptions) {
	if options.Multiview == nil {
		return
	}
	model := strings.TrimSpace(options.Multiview.Model)
	entry, retired := service.retiredModels[model]
	if !retired {
		return
	}
	moved := *options.Multiview
	moved.Model = service.currentLock(model)
	options.Multiview = &moved
	options.RetiredModels = append(options.RetiredModels, RetiredModelSwitch{
		Domain: ModelShapeMultiviewTo3D, From: entry.ModelID, FromName: entry.ModelName,
		To: entry.SuccessorModelID, ToName: entry.SuccessorModelName,
	})
}

// moveRetiredChoiceSteps moves the model a direction-card option names (#1361)
// as currentLock moves a lock (#1391): a card opened before the model was
// retired would otherwise pin the answer's step to a model that cannot run. The
// price stays the one the card showed, so a dearer successor is still refused
// (ChoiceScope.CoversPrice). Only this read changes, not the stored card.
func (service *Service) moveRetiredChoiceSteps(choices []Choice) {
	for index := range choices {
		copied := false
		for position, option := range choices[index].Options {
			if option.Step == nil {
				continue
			}
			model := strings.TrimSpace(option.Step.Model)
			if _, retired := service.retiredModels[model]; !retired {
				continue
			}
			if !copied {
				choices[index].Options, copied = slices.Clone(choices[index].Options), true
			}
			step := *option.Step
			step.Model = service.currentLock(model)
			choices[index].Options[position].Step = &step
		}
	}
}

// RetiredModelFor is the switch the turn recorded for a domain, if any.
func (options TurnOptions) RetiredModelFor(domain string) (RetiredModelSwitch, bool) {
	if domain == "" {
		domain = options.CreativeDomain
	}
	for _, switched := range options.RetiredModels {
		if switched.Domain == domain {
			return switched, true
		}
	}
	return RetiredModelSwitch{}, false
}
