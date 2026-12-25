package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// ChatSkillAvailabilitySchema declares what a picked instruction Skill puts in
// the turn and why a model takes no style Skill (#1447). Which models take one
// is not declared here: it is the Skill feature of their Offerings. Every
// field is optional, so a custom Catalog written before it still starts.
type ChatSkillAvailabilitySchema struct {
	// InstructionDirectiveTemplate is the system-context block of a picked
	// instruction Skill, with {name}, {slug}, {preamble} (the directory's
	// instruction_preamble) and {prompt} (the body).
	InstructionDirectiveTemplate string `json:"instruction_directive_template,omitempty"`
	// InstructionTruncatedTemplate, with {maximum}, follows a body cut at the
	// directory's max_instruction_characters.
	InstructionTruncatedTemplate string `json:"instruction_truncated_template,omitempty"`
	// StyleModelReasons say why a model takes no style Skill, by model ID. A
	// model without one gets the general sentence.
	StyleModelReasons []ChatSkillModelReason `json:"style_model_reasons,omitempty"`
}

// ChatSkillModelReason is the reason of one model (ID is its model_id).
type ChatSkillModelReason struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

const (
	instructionDirectiveFallback = "\n\n[Selected instruction Skill] {name} ({slug})\n{preamble}\n\n{prompt}"
	instructionTruncatedFallback = "(Only the first {maximum} characters of this Skill are included.)"
	instructionLimitFallback     = 4000
)

// StyleModelReason is the declared reason a model takes no style Skill, or "".
func (skills ChatSkillsSchema) StyleModelReason(modelID string) string {
	for _, entry := range skills.StyleModelReasons {
		if entry.ID == modelID {
			return entry.Reason
		}
	}
	return ""
}

// InstructionBody is an instruction Skill's body within the directory's bound,
// and whether it was cut there.
func (directory ChatSkillDirectorySchema) InstructionBody(prompt string) (string, bool) {
	maximum := directory.instructionLimit()
	if utf8.RuneCountInString(prompt) <= maximum {
		return prompt, false
	}
	return string([]rune(prompt)[:maximum]), true
}

func (directory ChatSkillDirectorySchema) instructionLimit() int {
	if directory.MaxInstructionCharacters > 0 {
		return directory.MaxInstructionCharacters
	}
	return instructionLimitFallback
}

// InstructionDirective is the system-context block of a picked instruction
// Skill: the fixed preamble and the body, and a note when the body was cut.
func (skills ChatSkillsSchema) InstructionDirective(skill SkillSchema) string {
	template := skills.InstructionDirectiveTemplate
	if strings.TrimSpace(template) == "" {
		template = instructionDirectiveFallback
	}
	body, cut := skills.Directory.InstructionBody(skill.Prompt)
	block := strings.NewReplacer(
		"{name}", SkillDisplayName(skill),
		"{slug}", SkillSlug(skill),
		"{preamble}", skills.Directory.InstructionPreamble,
		"{prompt}", body,
	).Replace(template)
	if !cut {
		return block
	}
	note := skills.InstructionTruncatedTemplate
	if strings.TrimSpace(note) == "" {
		note = instructionTruncatedFallback
	}
	return block + "\n" + strings.ReplaceAll(note, "{maximum}", fmt.Sprint(skills.Directory.instructionLimit()))
}

// StylePromptTemplate is the template a style Skill uses for a capability: its
// own image-to-image template when it has one, else the execution settings'.
func StylePromptTemplate(skill SkillSchema, execution ChatSkillExecutionSchema, capability schemacontract.Capability) string {
	if capability == schemacontract.ImageToImage && skill.ImageToImageTemplate != "" {
		return skill.ImageToImageTemplate
	}
	return execution.PromptTemplates[capability]
}

// StyleSkillLength is how many characters a style Skill takes of a prompt
// before the person's own words: the template with the Skill in it.
func StyleSkillLength(skill SkillSchema, execution ChatSkillExecutionSchema, capability schemacontract.Capability) int {
	return utf8.RuneCountInString(strings.NewReplacer(
		execution.PromptTemplateFields.UserInput, "",
		execution.PromptTemplateFields.SkillPrompt, skill.Prompt,
	).Replace(StylePromptTemplate(skill, execution, capability)))
}

// TakesStyleSkill reports whether an Offering applies style Skills: it declares
// the Schema's Skill feature.
func (skills ChatSkillsSchema) TakesStyleSkill(offering schemacontract.Offering) bool {
	return skills.Feature != "" && slices.Contains(offering.Features, skills.Feature)
}

// PromptMaxLength is the Offering's prompt max_length; 0 when it declares none.
func PromptMaxLength(offering schemacontract.Offering) int {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == schemacontract.SemanticPrompt && parameter.MaxLength > 0 {
			return parameter.MaxLength
		}
	}
	return 0
}

// validateSkillAvailability checks the declared templates and reasons.
func validateSkillAvailability(skills ChatSkillsSchema) error {
	if template := skills.InstructionDirectiveTemplate; template != "" {
		for _, placeholder := range []string{"{name}", "{preamble}", "{prompt}"} {
			if !strings.Contains(template, placeholder) {
				return errors.New("skills.instruction_directive_template 必须包含 " + placeholder)
			}
		}
	}
	seen := map[string]bool{}
	for index, entry := range skills.StyleModelReasons {
		if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.Reason) == "" || seen[entry.ID] {
			return fmt.Errorf("skills.style_model_reasons[%d] 的 id 与 reason 不能为空，id 不能重复", index)
		}
		seen[entry.ID] = true
	}
	return nil
}
