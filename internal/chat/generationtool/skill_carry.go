package generationtool

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// This file holds the rules of a style Skill a turn carried from the one that
// opened the answered card or proposed the approved plan (#1447). The person
// already decided there what runs, so the Skill gives way: it never changes the
// model or the price, and a model that cannot apply it runs the step without it
// instead of refusing it. A Skill picked for the turn itself keeps the refusals
// of skill_choice.go and skill_fit.go.

// carriesStyleSkill reports whether the call's style Skill is the one its turn
// carried; a Skill the Agent named itself keeps the ordinary rules.
func carriesStyleSkill(command chat.ToolCommand, skill callSkill) bool {
	return command.Options.SkillCarried && skill.Used != nil && skill.Used.Source == "user"
}

// carriedStepDecided reports whether the person already decided the steps of
// this turn with their model and price: a plan's continuation, the answer of a
// card option that names its step, or a turn beside an active approved plan.
func (executor *Executor) carriedStepDecided(ctx context.Context, command chat.ToolCommand) bool {
	if command.Options.PlanContinuation != "" || command.ChoiceScope != nil && command.ChoiceScope.Step != nil {
		return true
	}
	_, active := executor.activeBudgetPlan(ctx, command)
	return active
}

// carriedSkillFits reports whether the Offering applies the carried Skill and
// holds the whole prompt with it, the style lock included.
func (executor *Executor) carriedSkillFits(command chat.ToolCommand, offering generation.Offering, capability generation.Capability, prompt string) bool {
	skills, execution := executor.promptSkills(command)
	application, applied := executor.promptSkillApplication(command, offering, capability, skills, execution)
	if !applied {
		return false
	}
	whole := executor.applyStyleLockPrompt(command, offering, application.styled(prompt))
	return executor.holdsStyleSkill(offering, utf8.RuneCountInString(whole))
}

// leaveCarriedSkill records that the step runs without the carried Skill: no
// Skill on the approval card or in the reply, and a note that tells the Agent
// to say so.
func (executor *Executor) leaveCarriedSkill(command chat.ToolCommand, skill *callSkill, offering generation.Offering) {
	template := executor.chat.Skills.Directory.Messages.CarriedNotApplied
	if strings.TrimSpace(template) == "" {
		template = `The person's style Skill "{name}" is not applied: {model} does not take it, or the prompt with it is over that model's limit. The step goes on as the person decided. Tell them honestly; do not redo it.`
	}
	skill.Note = strings.NewReplacer("{name}", skill.Used.DisplayName, "{model}", executor.localized(command, OfferingModelName(offering))).
		Replace(executor.localized(command, template))
	if reason := executor.chat.Skills.StyleModelReason(offering.ModelID); reason != "" {
		skill.Note += " " + offering.ModelID + ": " + executor.localized(command, reason)
	}
	skill.Used = nil
}

// restoreCarriedSkill answers a call that resumes after a restart or a wait
// like its first run did: the prepared step says whether the Skill was applied.
func (executor *Executor) restoreCarriedSkill(ctx context.Context, command chat.ToolCommand, skill *callSkill) {
	if !carriesStyleSkill(command, *skill) || !executor.UsesExecutionGrants() {
		return
	}
	op, err := executor.operations.LoadAgentOperation(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID, command.Call.ID)
	if err != nil {
		return
	}
	prepared, err := executor.gateway.(preparedGateway).GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID)
	if err != nil || prepared.SkillChoice != nil {
		return
	}
	for _, offering := range executor.gateway.Offerings(prepared.Capability) {
		if offering.ID == prepared.OfferingID {
			executor.leaveCarriedSkill(command, skill, offering)
			return
		}
	}
}

// overridesKeepPrice reports whether the Skill's parameter overrides (quality)
// leave the step at the price it has without them. No price depends on the
// prompt or the pictures, so neither is given (as in ChoiceStepInput).
func (executor *Executor) overridesKeepPrice(ctx context.Context, command chat.ToolCommand, offering generation.Offering,
	arguments map[string]json.RawMessage, overrides map[generation.ParameterSemantic]json.RawMessage) bool {
	command.Options.Parameters = withoutAssets(offering, command.Options.Parameters)
	command.ExplicitParameters = withoutAssets(offering, command.ExplicitParameters)
	price := func(overrides map[generation.ParameterSemantic]json.RawMessage) (any, int, bool) {
		input, _, err := executor.buildInput(ctx, command, offering, withoutAssets(offering, arguments), "", nil, overrides, nil, nil)
		if err != nil {
			return nil, 0, false
		}
		native, credits, err := chat.QuoteStepInput(offering, input)
		return native, credits, err == nil
	}
	plainNative, plainCredits, plainRead := price(nil)
	native, credits, read := price(overrides)
	return plainRead && read && plainCredits == credits && reflect.DeepEqual(plainNative, native)
}
