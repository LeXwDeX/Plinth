package generationtool

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// callStyleSkill is the style Skill the call applies, read from its frozen
// configuration, with the execution settings. It is empty for no Skill and for
// a tool that takes none (create_three_view asks for a model with the turn's
// options, but its steps apply no Skill).
func (executor *Executor) callStyleSkill(command chat.ToolCommand) (catalog.SkillSchema, catalog.ChatSkillExecutionSchema, bool) {
	if command.Options.SkillID == "" || command.Tool.Capability == "" {
		return catalog.SkillSchema{}, catalog.ChatSkillExecutionSchema{}, false
	}
	skills, execution := executor.promptSkills(command)
	skill, exists := skills[command.Options.SkillID]
	return skill, execution, exists && skill.Kind() == catalog.SkillKindStyle
}

// holdsStyleSkill reports whether an Offering applies the Skill to a prompt of
// that many characters (the Skill and its template included).
func (executor *Executor) holdsStyleSkill(offering generation.Offering, length int) bool {
	maximum := promptLengthLimit(offering)
	return executor.chat.Skills.TakesStyleSkill(offering) && (maximum <= 0 || length <= maximum)
}

// styleSkillOfferings narrows the Offerings of a call no layer named a model
// for to those that apply its style Skill (#1447): the Skills page offers the
// Skill while the model is left to the Agent, so the purpose or the default
// must not land on a model that refuses it. Candidates stay as they are when
// none applies the Skill; the call is then refused with a readable reason. A
// step the person already decided on a card or a plan keeps its model.
func (executor *Executor) styleSkillOfferings(command chat.ToolCommand, candidates []generation.Offering, input modelInput) []generation.Offering {
	skill, execution, applied := executor.callStyleSkill(command)
	if !applied || command.CarriedStepDecided {
		return candidates
	}
	fits := executor.modelFits(command, input)
	var taking []generation.Offering
	for _, offering := range candidates {
		if fits(offering) && executor.holdsStyleSkill(offering, catalog.StyleSkillLength(skill, execution, offering.Capability)) {
			taking = append(taking, offering)
		}
	}
	if len(taking) == 0 {
		return candidates
	}
	return taking
}

// styleSkillTooLong is the refusal of a prompt that is over the model's limit
// with its style Skill in it (#1447). The Skill stands at the end of the prompt,
// so cutting it would drop the Skill's text: such a call is refused whatever
// prompt_report.over_limit says, and nothing is submitted or charged. The
// answer names the models that hold the whole prompt. It is empty when the
// prompt fits or carries no style Skill.
func (executor *Executor) styleSkillTooLong(command chat.ToolCommand, offering generation.Offering, capability generation.Capability, prompt string) string {
	maximum, length := promptLengthLimit(offering), utf8.RuneCountInString(prompt)
	if maximum <= 0 || length <= maximum {
		return ""
	}
	skill, _, applied := executor.callStyleSkill(command)
	if !applied {
		return ""
	}
	messages := executor.chat.Skills.Directory.Messages
	template := messages.TooLong
	if strings.TrimSpace(template) == "" {
		if template = executor.chat.Agent.PromptReport.TooLongTemplate; strings.TrimSpace(template) == "" {
			template = "The prompt has {length} characters, over the limit of {maximum} of {model}. Nothing was submitted; shorten it by {excess}."
		}
	}
	refusal := strings.NewReplacer(
		"{name}", catalog.SkillDisplayName(skill),
		"{model}", executor.localized(command, OfferingModelName(offering)),
		"{length}", fmt.Sprint(length),
		"{maximum}", fmt.Sprint(maximum),
		"{excess}", fmt.Sprint(length-maximum),
		"{unit}", executor.promptUnit(command),
	).Replace(executor.localized(command, template))
	var models []string
	for _, candidate := range executor.availableOfferings(capability) {
		if executor.holdsStyleSkill(candidate, length) && !slices.Contains(models, candidate.ModelID) {
			models = append(models, candidate.ModelID)
		}
	}
	if len(models) > 0 && messages.TooLongModels != "" {
		refusal += strings.ReplaceAll(executor.localized(command, messages.TooLongModels), "{models}", strings.Join(models, "、"))
	}
	return refusal
}
