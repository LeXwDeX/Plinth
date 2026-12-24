package chat

import (
	"context"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// ChoiceStepServices is what the processing tools know, before a direction card
// opens, about the service of a step that names none (#1376).
type ChoiceStepServices struct {
	// Runs is the service that runs the step; nil when it is not certain.
	Runs *generation.Offering
	// Candidates are the services that could run it on the models it may mean;
	// empty when no model of the session takes the step.
	Candidates []generation.Offering
	// Named are the services the option's label asks for, read as the tool reads
	// the message of the pick: the page sends the label and not the
	// description, and a service the label declines is not asked for. For a
	// generation step, the models of the brands its label or description names.
	Named []generation.OfferingID
	// Declined are the services the option's label or description turns down.
	Declined []generation.OfferingID
}

// settleProcessingStep quotes a processing step that names no service at the
// one that runs it and writes that service in the step, so the first card shows
// the right price and one click runs it (#1376). When the service is not
// certain and the possible ones differ in price, it returns the step.model
// values the Agent can choose from. An option whose label asks for the quoted
// service is left as it is, and one whose text names another is handed back for
// that (otherModelsInChoiceText). A text that only mentions the quoted service
// ("finer than Meshy", "not Meshy") does not run it, so its price is not
// certain either. A fixed function, a switch to one and a locked model already
// decide the service.
func (service *Service) settleProcessingStep(ctx context.Context, command ToolCommand, quote choiceStepQuote,
	action *ChoiceAction, label, description string) (choiceStepQuote, []string) {
	policy := service.productionPlans
	if quote.step == nil || quote.step.Model != "" || quote.offering.Domain != generation.DomainProcessing ||
		policy.StepServices == nil || policy.StepModels == nil || fixedFunctionService(command, action) != "" ||
		action != nil && action.Type == catalog.ChoiceActionSwitchOperation ||
		policy.planModelLock(command, quote.step.Capability, string(quote.offering.Domain)) != "" ||
		SameDefaultPrice(policy.availableOfferings(quote.step.Capability)) {
		return quote, nil
	}
	models := policy.StepModels(quote.step.Tool, quote.step.Capability)
	services := policy.StepServices(ctx, command, quote.step.Tool, quote.step.Capability, label, description)
	if runs := services.Runs; runs != nil && slices.Contains(models, string(runs.ID)) && !unpriced(*runs) {
		settled := quoteChoiceStep(quote.step, *runs)
		if len(service.otherModelsInChoiceText(settled, action, label+"\n"+description)) == 0 {
			step := *quote.step
			step.Model = string(runs.ID)
			settled.step = &step
			return settled, nil
		}
	}
	if slices.Contains(services.Named, quote.offering.ID) || SameDefaultPrice(append(slices.Clone(services.Candidates), quote.offering)) {
		return quote, nil
	}
	var values []string
	for _, offering := range services.Candidates {
		if slices.Contains(models, string(offering.ID)) {
			values = append(values, string(offering.ID))
		}
	}
	return quote, values
}

// SameDefaultPrice reports that every service costs the same amount of the same
// unit by default; free services are the same whatever their unit.
func SameDefaultPrice(offerings []generation.Offering) bool {
	price := func(offering generation.Offering) (budget.Amount, bool) {
		amount := budget.EstimateOffering(offering)
		if amount.Micros == 0 {
			amount.Unit = ""
		}
		amount.UnitLabel = ""
		return amount, offering.CreditsMetered
	}
	for _, offering := range offerings {
		amount, metered := price(offering)
		if first, firstMetered := price(offerings[0]); amount != first || metered != firstMetered {
			return false
		}
	}
	return true
}
