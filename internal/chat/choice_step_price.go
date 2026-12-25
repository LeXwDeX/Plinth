package chat

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// HeldStep is a call the answer turn did not submit because it cost more than
// the card showed (#1378): the step it would have run and its price. It is
// stored in the call's summary, so the card the reply opens next shows exactly
// that step, after a restart too, and one click runs it.
type HeldStep struct {
	Capability       generation.Capability `json:"capability"`
	OfferingID       generation.OfferingID `json:"offering_id"`
	EstimatedCredits int                   `json:"estimated_credits,omitempty"`
	NativeQuote      *schema.NativeQuote   `json:"native_quote,omitempty"`
	// NamesModel is a call whose model was named, by the Agent or by the option
	// it answered. Any other call runs the same service again when it is
	// repeated, whatever the new card's option says.
	NamesModel bool `json:"names_model,omitempty"`
}

// heldStepSummaryKey is the member of a tool call summary with its HeldStep.
const heldStepSummaryKey = "held_step"

// HeldStepSummary is the call summary that records a held step.
func HeldStepSummary(held HeldStep) json.RawMessage {
	encoded, _ := json.Marshal(map[string]any{heldStepSummaryKey: held})
	return encoded
}

// QuoteStepInput is the price of a step that runs offering with this partial
// input, by the evaluation that freezes it at submission; nil input is the
// price of the defaults.
func QuoteStepInput(offering generation.Offering, input json.RawMessage) (*schema.NativeQuote, int, error) {
	if offering.NativePricing != nil {
		quote, err := offering.DefaultNativeQuote(input)
		return quote, 0, err
	}
	credits, err := offering.DefaultTotalCredits(input)
	return nil, credits, err
}

// multiviewStepOffering is the model a step of the multiview tool runs when the
// option names none (#1378): the multiview shape of the model the person locked
// (#417), else the purpose's multiview recommendation, else the first multiview
// model. The capability alone resolves a single-picture model, which has
// another price. Any other step keeps quoted.
func (policy *ProductionPlanPolicy) multiviewStepOffering(command ToolCommand, step ChoiceStep, quoted generation.Offering) generation.Offering {
	domain := string(quoted.Domain)
	if policy.Multiview.Tool == "" || step.Tool != policy.Multiview.Tool || step.Model != "" {
		return quoted
	}
	multiview := func(offering generation.Offering) bool {
		_, takes := offering.MultiviewSpec(policy.Multiview.MultiviewDefaults())
		return takes
	}
	candidates := policy.availableOfferings(step.Capability)
	if policy.planModelLock(command, step.Capability, domain) != "" {
		if sibling, found := familyShape(candidates, quoted, multiview); found && !multiview(quoted) {
			return sibling
		}
		return quoted
	}
	candidates = slices.DeleteFunc(candidates, func(offering generation.Offering) bool { return !multiview(offering) })
	if len(candidates) == 0 {
		return quoted
	}
	resolver := PurposeParameters{Model3D: policy.Usage, Image2D: policy.Image2D}
	if profile, found := resolver.Profile(domain, command.Options.ProductionBrief, false); found {
		for _, name := range RecommendedOfferings(profile, ModelShapeMultiviewTo3D) {
			if offering, available := MatchModel(candidates, name); available {
				return offering
			}
		}
	}
	return candidates[0]
}

// takeHeldStep makes the option the step this reply was last held for (#1381):
// its capability, its model and its service, so the card shows what the click
// runs. The held price comes back with it. An option takes it when it means the
// same step (ChoiceScope.Covers: the same tool, and its own model if it names
// one), unless another option of the card is that step or its text asks for
// another service. options are the card's, text is this option's.
//
// A text that only names another brand may ask for it or merely mention it
// ("in the style of the Tripo one"). Either guess would show a price the click
// may not run at, so the step.model values to choose from come back (#1430) and
// the card returns to the Agent once; the same card again says it is a mention.
func (service *Service) takeHeldStep(ctx context.Context, command ToolCommand, quote choiceStepQuote, action *ChoiceAction,
	options []ChoiceOptionInput, label, description string) (choiceStepQuote, *HeldStep, []string) {
	// An option that switches to a function runs it with the defaults: its panel
	// is still empty, and what a held call passed is not in it either.
	if quote.step == nil || action != nil && action.Type == catalog.ChoiceActionSwitchOperation {
		return quote, nil, nil
	}
	policy, fixed := service.productionPlans, fixedFunctionService(command, action)
	var unclear []string
	for index := len(command.EarlierCalls) - 1; index >= 0; index-- {
		call := command.EarlierCalls[index]
		if call.Name == quote.step.Tool && call.TaskID != "" {
			break // the step ran since: the option is a new run, at its own price
		}
		held, found := heldStepOf(call)
		if !found {
			continue
		}
		offerings := policy.availableOfferings(string(held.Capability))
		ran := slices.IndexFunc(offerings, func(offering generation.Offering) bool { return offering.ID == held.OfferingID })
		if ran < 0 || !(&ChoiceScope{Step: quote.step}).Covers(call.Name, held.Capability, offerings[ran]) {
			continue
		}
		if fixed != "" {
			if fixed != string(held.OfferingID) {
				continue
			}
			return quote, &held, nil // the function decides the service, not the step
		}
		if quote.offering.ID != held.OfferingID && slices.ContainsFunc(options, func(option ChoiceOptionInput) bool {
			return slices.ContainsFunc(option.Steps, func(step ChoiceStep) bool {
				return step.Tool == quote.step.Tool && (step.Capability == "" || step.Capability == string(held.Capability)) &&
					(quote.step.Capability != string(held.Capability) || held.NamesModel && ModelNameMatches(offerings[ran], step.Model))
			})
		}) {
			continue
		}
		step := ChoiceStep{Tool: quote.step.Tool, Capability: string(held.Capability)}
		taken := quoteChoiceStep(&step, offerings[ran])
		var said ChoiceStepServices
		if quote.step.Model == "" && policy.StepServices != nil {
			said = policy.StepServices(ctx, command, step.Tool, step.Capability, label, description)
		}
		// A brand alone may only be mentioned. It keeps a model that was named off
		// the option, not the one the server picked for this call (its parameters,
		// or the other shape of a picture): that call would be held on every pick.
		otherBrand := held.NamesModel && len(said.Named) > 0 && !slices.Contains(said.Named, held.OfferingID)
		if otherBrand && quote.step.Capability != string(held.Capability) {
			own, _, refusal := policy.stepOffering(command, string(held.Capability), "", service.choiceStepMaskTools[step.Tool])
			otherBrand = refusal != "" || own.ID != held.OfferingID
		}
		declined := slices.Contains(said.Declined, held.OfferingID)
		otherModel := quote.step.Model == "" && len(service.otherModelsInChoiceText(taken, action, label+"\n"+description)) > 0
		// A generation model's full name asks for it; a processing service has
		// only its brand.
		mentioned := otherBrand && !declined && (!otherModel || offerings[ran].Domain == generation.DomainProcessing)
		if mentioned && slices.ContainsFunc(command.EarlierCalls[index+1:], func(call ToolCall) bool {
			return call.Name == command.Call.Name && sameJSON(call.Arguments, command.Call.Arguments)
		}) {
			otherModel, otherBrand = false, false
		}
		if otherModel || otherBrand || declined {
			if quote.offering.ID == held.OfferingID {
				return quote, &held, nil // only its price: the card quotes that service as it is
			}
			if mentioned && len(unclear) == 0 {
				unclear = service.mentionedModels(step, offerings, append([]generation.OfferingID{held.OfferingID}, said.Named...))
			}
			continue
		}
		// A tool that takes no model runs what the server picks, as the held call did.
		if policy.StepModels != nil {
			for _, model := range policy.StepModels(step.Tool, step.Capability) {
				if ModelNameMatches(offerings[ran], model) {
					step.Model = model
					break
				}
			}
		}
		return taken, &held, nil
	}
	return quote, nil, unclear
}

// mentionedModels are the step.model values of these services, in their order.
func (service *Service) mentionedModels(step ChoiceStep, offerings []generation.Offering, ids []generation.OfferingID) []string {
	if service.productionPlans.StepModels == nil {
		return nil
	}
	var values []string
	models := service.productionPlans.StepModels(step.Tool, step.Capability)
	for _, id := range ids {
		index := slices.IndexFunc(offerings, func(offering generation.Offering) bool { return offering.ID == id })
		if index < 0 {
			continue
		}
		for _, model := range models {
			if ModelNameMatches(offerings[index], model) && !slices.Contains(values, model) {
				values = append(values, model)
				break
			}
		}
	}
	return values
}

// priceChoiceStep sets the option's price to what its click costs (#1378): the
// service with the parameters the session already sets (the purpose, the
// person's panel, the values the Agent saved, a fixed function's own), or the
// price of the held call the option repeats when that is dearer. A price that
// cannot be read leaves the quote of the defaults.
func (service *Service) priceChoiceStep(ctx context.Context, command ToolCommand, quote choiceStepQuote, action *ChoiceAction, held *HeldStep) choiceStepQuote {
	if quote.step == nil || action != nil && action.Type == catalog.ChoiceActionSwitchOperation {
		return quote
	}
	if policy := service.productionPlans; policy.StepInput != nil {
		if fixedFunctionService(command, action) == "" {
			command.Options.Harness = nil
		}
		if input := policy.StepInput(ctx, command, *quote.step, quote.offering); input != nil {
			if native, credits, err := QuoteStepInput(quote.offering, input); err == nil {
				quote.native, quote.credits = native, credits
			}
		}
	}
	if held != nil {
		shown, actual := StepAmount(quote.native, quote.credits), StepAmount(held.NativeQuote, held.EstimatedCredits)
		if actual != nil && (shown == nil || shown.Unit != actual.Unit || shown.Micros < actual.Micros) {
			quote.native, quote.credits = held.NativeQuote, held.EstimatedCredits
		}
	}
	return quote
}

func heldStepOf(call ToolCall) (HeldStep, bool) {
	var summary map[string]json.RawMessage
	var held HeldStep
	if len(call.Summary) == 0 || json.Unmarshal(call.Summary, &summary) != nil || len(summary[heldStepSummaryKey]) == 0 ||
		json.Unmarshal(summary[heldStepSummaryKey], &held) != nil {
		return HeldStep{}, false
	}
	return held, held.OfferingID != ""
}
