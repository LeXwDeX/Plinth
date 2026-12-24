package generationtool

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// ChoiceStepInput is the input an option's step would freeze before the Agent
// passes anything of its own (#1378), built by the layers the tools themselves
// run with: a fixed function's panel, the purpose's values for a processing
// step, and for a generation step also the person's panel and the values saved
// for the session. It carries no prompt, picture or source, which no price
// depends on, and it only reads. Nil when it cannot be told.
func (executor *Executor) ChoiceStepInput(ctx context.Context, command chat.ToolCommand, step chat.ChoiceStep,
	offering generation.Offering) json.RawMessage {
	index := slices.IndexFunc(executor.chat.Tools, func(tool catalog.ChatToolSchema) bool { return tool.Name == step.Tool })
	if index < 0 {
		return nil
	}
	command.Tool = executor.chat.Tools[index]
	command.Call.Name, command.Call.Arguments = step.Tool, json.RawMessage(`{}`)
	switch {
	case activeHarness(command):
		return harnessPanelInput(command)
	case command.Tool.Processing != nil:
		input := map[string]json.RawMessage{}
		executor.applyPurposeValues(command, offering, input, false)
		encoded, _ := json.Marshal(input)
		return encoded
	}
	// An asset of the panel would be stored to be read; it has no price.
	command.Options.Parameters = withoutAssets(offering, command.Options.Parameters)
	command.ExplicitParameters = withoutAssets(offering, command.ExplicitParameters)
	input, _, err := executor.buildInput(ctx, command, offering, map[string]json.RawMessage{}, "", nil, nil, nil, nil)
	if err != nil {
		executor.logger.Warn("direction card quotes a step at its defaults", "session_id", command.SessionID,
			"call_id", command.Call.ID, "tool", step.Tool, "offering_id", offering.ID, "error", err)
		return nil
	}
	return input
}

func withoutAssets(offering generation.Offering, values map[string]json.RawMessage) map[string]json.RawMessage {
	if values == nil {
		return nil
	}
	kept := make(map[string]json.RawMessage, len(values))
	for name, value := range values {
		if !slices.ContainsFunc(offering.Parameters, func(parameter generation.Parameter) bool {
			return parameter.Name == name && (parameter.Type == "asset" || parameter.Type == "asset-array")
		}) {
			kept[name] = value
		}
	}
	return kept
}

// harnessPanelInput is what the fixed function's panel set, and showed the
// price of.
func harnessPanelInput(command chat.ToolCommand) json.RawMessage {
	input := command.Options.Harness.Input
	if input == nil {
		input = map[string]json.RawMessage{}
	}
	encoded, _ := json.Marshal(input)
	return encoded
}

// cardPriceRefusal holds the chosen step to the price on its card (#1361,
// #1376), compared with the quote just frozen for this call, so the parameters
// (#1378) and a model that changed since the card opened (#1367) count. A call
// that costs more, or in another unit, is not submitted: the refusal tells the
// Agent to open the card again in this reply, and its summary carries the step
// that card shows. awaitsApproval is a step that stops on its approval card,
// where the person reads the price before it runs.
func (executor *Executor) cardPriceRefusal(ctx context.Context, command chat.ToolCommand, capability generation.Capability,
	offering generation.Offering, prepared generation.PreparedInput, awaitsApproval bool) (chat.ToolResult, bool) {
	scope := command.ChoiceScope
	if scope == nil || !scope.Covers(command.Call.Name, capability, offering) || freeRoute(command, offering) {
		// Not the option's step: the approved plan or the free route let it by.
		return chat.ToolResult{}, false
	}
	showsCost := prepared.NativeQuote != nil || offering.CreditsMetered
	actual := chat.StepAmount(prepared.NativeQuote, prepared.EstimatedCredits)
	if actual == nil {
		return chat.ToolResult{}, false // the kernel never freezes a quote it cannot read
	}
	fixed := activeHarness(command)
	if fixed && scope.SwitchesFunction {
		// The option only switched to the function; the person then read this
		// price in its panel, for the service they picked there.
		native, credits, err := chat.QuoteStepInput(offering, harnessPanelInput(command))
		if shown := chat.StepAmount(native, credits); err == nil && shown != nil {
			panel := *scope
			panel.Quote, panel.CostHidden = shown, !showsCost
			scope = &panel
		}
	}
	// The Agent chose a model of its own; the option named none.
	unwritten := !fixed && scope.Step.Model == ""
	named := unwritten && callNamesModel(command)
	switched := named || unwritten && !scope.Permits(command.Call.Name, string(capability))
	if scope.Quote == nil && unwritten && !switched {
		return chat.ToolResult{}, false // the picked step, on a card whose price cannot be read
	}
	// Two services that show no cost look the same on both cards: the person
	// would pick again without seeing why (#1381). A card that did show a number
	// does not stand for a service whose cost nobody can read, nor does a card
	// without one for a service that shows its cost.
	if scope.Quote != nil && !showsCost && scope.CostHidden && !named ||
		showsCost != scope.CostHidden && scope.CoversPrice(*actual) {
		return chat.ToolResult{}, false
	}
	// The approval card shows the price of the step the person picked. A model
	// the Agent changed to on its own, or the other shape of a picture, is held
	// all the same: the Agent can still run what was picked.
	if awaitsApproval && !switched || executor.planAllowsStep(ctx, command, capability, offering) {
		return chat.ToolResult{}, false
	}
	executor.logger.Info("a step dearer than its direction card was not submitted", "session_id", command.SessionID,
		"call_id", command.Call.ID, "tool", command.Call.Name, "offering_id", offering.ID, "choice_id", scope.ChoiceID,
		"option_id", scope.OptionID)
	return chat.ToolResult{
		AgentContent: scope.MismatchFor(command.Call.Name, string(offering.ID), func(text string) string {
			return executor.localized(command, text)
		}),
		NoSubmission: true,
		Summary: chat.HeldStepSummary(chat.HeldStep{Capability: capability, OfferingID: offering.ID,
			EstimatedCredits: prepared.EstimatedCredits, NativeQuote: prepared.NativeQuote,
			NamesModel: scope.Step.Model != "" || callNamesModel(command)}),
	}, true
}
