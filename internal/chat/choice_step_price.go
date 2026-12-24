package chat

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// HeldStep is the price of a call the answer turn did not submit because it
// cost more than the card showed (#1378). It is stored in the call's summary,
// so the card the reply opens next shows exactly that price, after a restart
// too, and one click runs the step.
type HeldStep struct {
	Capability       generation.Capability `json:"capability"`
	OfferingID       generation.OfferingID `json:"offering_id"`
	EstimatedCredits int                   `json:"estimated_credits,omitempty"`
	NativeQuote      *schema.NativeQuote   `json:"native_quote,omitempty"`
	// NamesModel is a call that named its model itself.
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

// priceChoiceStep sets the option's price to what its click costs (#1378): the
// service with the parameters the session already sets (the purpose, the
// person's panel, the values the Agent saved, a fixed function's own), or, when
// this reply was just held for that step, the price that call had. A price that
// cannot be read leaves the quote of the defaults. options are the card's.
func (service *Service) priceChoiceStep(ctx context.Context, command ToolCommand, quote choiceStepQuote, action *ChoiceAction, options []ChoiceOptionInput) choiceStepQuote {
	if quote.step == nil {
		return quote
	}
	policy := service.productionPlans
	// An option that switches to a function runs it with the defaults: its panel
	// is still empty, and what a held call passed is not in it either.
	if action != nil && action.Type == catalog.ChoiceActionSwitchOperation {
		return quote
	}
	if policy.StepInput != nil {
		if fixedFunctionService(command, action) == "" {
			command.Options.Harness = nil
		}
		if input := policy.StepInput(ctx, command, *quote.step, quote.offering); input != nil {
			if native, credits, err := QuoteStepInput(quote.offering, input); err == nil {
				quote.native, quote.credits = native, credits
			}
		}
	}
	offerings := policy.Offerings()
	for index := len(command.EarlierCalls) - 1; index >= 0; index-- {
		call := command.EarlierCalls[index]
		if call.Name == quote.step.Tool && call.TaskID != "" {
			break // the step ran since: the option is a new run, at its own price
		}
		held, found := heldStepOf(call)
		ran := slices.IndexFunc(offerings, func(offering generation.Offering) bool { return offering.ID == held.OfferingID })
		if !found || ran < 0 || !(&ChoiceScope{Step: quote.step}).Covers(call.Name, held.Capability, offerings[ran]) {
			continue
		}
		shown, actual := StepAmount(quote.native, quote.credits), StepAmount(held.NativeQuote, held.EstimatedCredits)
		if actual != nil && shown != nil && shown.Unit != actual.Unit && quote.step.Model == "" &&
			quote.offering.Domain != generation.DomainProcessing {
			shape := ChoiceStep{Tool: quote.step.Tool, Capability: string(held.Capability)}
			if held.NamesModel || slices.ContainsFunc(options, func(option ChoiceOptionInput) bool {
				return slices.ContainsFunc(option.Steps, func(step ChoiceStep) bool {
					return step.Tool == shape.Tool && step.Capability == shape.Capability
				})
			}) {
				// The call named another provider's model, or it is the step of
				// another option of this card. A generation option that names no
				// model runs the session's own, so this price is not its own.
				continue
			}
			// The Agent called the other shape of a picture without naming a
			// model, and no option of the card is that shape: this one takes it,
			// so the price is the one its click pays and repeating the call is
			// not held again.
			quote.step, quote.offering = &shape, offerings[ran]
		}
		if actual != nil && (shown == nil || shown.Unit != actual.Unit || shown.Micros < actual.Micros) {
			quote.native, quote.credits, quote.metered = held.NativeQuote, held.EstimatedCredits, offerings[ran].CreditsMetered
		}
		break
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
