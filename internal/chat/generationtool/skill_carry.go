package generationtool

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// This file holds the rules of a style Skill a turn carried from the one that
// opened the answered card or proposed the approved plan (#1447). The person
// already decided there what runs, so the Skill gives way: it never changes the
// model or the price, and a model that cannot apply it runs the step without it
// instead of refusing it. A Skill picked for the turn itself, and a model nobody
// but the Agent decided on, keep the refusals of skill_choice.go and skill_fit.go.

// carriesStyleSkill reports whether the call's style Skill is the one its turn
// carried; a Skill the Agent named itself keeps the ordinary rules.
func carriesStyleSkill(command chat.ToolCommand, skill callSkill) bool {
	return command.Options.SkillCarried && skill.Used != nil && skill.Used.Source == "user"
}

// carriedStepDecided reports whether the person already decided the steps of
// this turn with their model and price: a plan's continuation, the answer of a
// card option that names its step, or a turn beside an active approved plan that
// has a step of one of the capabilities: the tool's, then the one the call
// resolved to, because a plan of edits only does not decide a new picture; none
// given asks about the turn alone. A plan of 3D steps decides no picture.
func (executor *Executor) carriedStepDecided(ctx context.Context, command chat.ToolCommand, capabilities ...generation.Capability) bool {
	if command.Options.PlanContinuation != "" || command.ChoiceScope != nil && command.ChoiceScope.Step != nil {
		return true
	}
	summary, active := executor.activeBudgetPlan(ctx, command)
	return active && slices.ContainsFunc(capabilities, func(capability generation.Capability) bool {
		return summary.Plan.Allows(string(capability), "") || len(summary.Plan.PinnedOfferings(string(capability))) > 0
	})
}

// chooseStepOffering is chooseOffering for a call that may carry a Skill. An
// active plan decides only the models it allows: when the choice lands on
// another one, the step is not decided, so a call that names no model goes to
// one that takes the Skill, and CarriedStepDecided follows the final model.
func (executor *Executor) chooseStepOffering(ctx context.Context, command *chat.ToolCommand, capability generation.Capability,
	arguments map[string]json.RawMessage, input modelInput, planPin string) (offeringChoice, error) {
	choice, err := executor.chooseOffering(*command, capability, arguments, input, planPin)
	if err != nil || choice.Refusal != "" || !command.CarriedStepDecided || executor.carriedStepDecided(ctx, *command) ||
		executor.planAllowsStep(ctx, *command, capability, choice.Offering) {
		return choice, err
	}
	command.CarriedStepDecided = false
	choice, err = executor.chooseOffering(*command, capability, arguments, input, planPin)
	command.CarriedStepDecided = err == nil && choice.Refusal == "" && executor.planAllowsStep(ctx, *command, capability, choice.Offering)
	return choice, err
}

// stepModelChoice is modelChoiceOf for a call that may carry a Skill. Beside an
// active plan the model may have been chosen among those that take the Skill
// (chooseStepOffering), also when the call is read back after a wait: a purpose
// that recommended it there is still named.
func (executor *Executor) stepModelChoice(ctx context.Context, command chat.ToolCommand, offering generation.Offering, input json.RawMessage) *modelChoice {
	choice := executor.modelChoiceOf(command, offering, input)
	if choice == nil || choice.Source != "default" || !command.CarriedStepDecided || executor.carriedStepDecided(ctx, command) {
		return choice
	}
	command.CarriedStepDecided = false
	return executor.modelChoiceOf(command, offering, input)
}

// carriedSkillGivesWay reports whether the step runs without the carried Skill:
// its model cannot take it, and that model is the person's, by the decided step
// the session's lock or the arguments of the card option they picked. An active
// plan decides only the models it allows. On a model the Agent chose the call is refused for free instead, and the Agent
// names another one in the same reply.
func (executor *Executor) carriedSkillGivesWay(ctx context.Context, command chat.ToolCommand, skill callSkill, offering generation.Offering, capability generation.Capability, prompt string) bool {
	return carriesStyleSkill(command, skill) &&
		!executor.carriedSkillFits(command, offering, capability, prompt) &&
		(executor.planModelLock(command, capability) != "" || executor.carriedStepDecided(ctx, command) ||
			executor.planAllowsStep(ctx, command, capability, offering) ||
			executor.answeredOptionNames(ctx, command, offering))
}

// answeredOptionNames reports whether the turn answers a card, on the card,
// whose picked option carries the arguments of a call of this tool that name
// the Offering's model (a concept direction). Such a card names no step, so
// ChoiceScope does not tell.
func (executor *Executor) answeredOptionNames(ctx context.Context, command chat.ToolCommand, offering generation.Offering) bool {
	latest := executor.latestUserIndex(command.History, len(command.History))
	if executor.choices == nil || latest < 0 || command.History[latest].ID == "" || command.Tool.ModelArgument == "" {
		return false
	}
	cards, err := executor.choices.ListChoices(ctx, command.OwnerID, command.SessionID, executor.chat.Choice.ListLimit)
	return err == nil && slices.ContainsFunc(cards, func(card chat.Choice) bool {
		if card.State != chat.ChoiceAnswered || card.AnswerSource != chat.ChoiceAnsweredOnCard ||
			card.AnswerMessageID != command.History[latest].ID || card.ToolName != command.Tool.Name {
			return false
		}
		option, found := card.Option(card.AnswerOptionID)
		var arguments map[string]json.RawMessage
		if !found || json.Unmarshal(option.Arguments, &arguments) != nil {
			return false
		}
		model := strings.TrimSpace(rawString(arguments[command.Tool.ModelArgument]))
		return model != "" && modelMatches(offering, model)
	})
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
// to say so. The command keeps the Skill's ID, which its fingerprint names on a
// resume.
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
	// A model disabled since then is no longer listed; the step ran without the Skill all the same.
	offering := generation.Offering{ID: prepared.OfferingID, ModelID: string(prepared.OfferingID), ModelName: string(prepared.OfferingID)}
	for _, candidate := range executor.gateway.Offerings(prepared.Capability) {
		if candidate.ID == prepared.OfferingID {
			offering = candidate
			break
		}
	}
	executor.leaveCarriedSkill(command, skill, offering)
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
