package chat

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// StyleSkillModels are the models that can apply a style Skill now (#620):
// the model IDs, in Catalog order and each named once, of the enabled
// Offerings available at runtime that declare the Product Schema's Skill
// feature (chat.skills.feature). The Agent is told these before it picks a
// model for a style Skill, so whether a model applies one is read from the
// Schema rather than learnt by submitting. An empty feature lists none.
func StyleSkillModels(offerings []generation.Offering, feature string, available func(generation.OfferingID) bool) []string {
	if feature == "" {
		return nil
	}
	var models []string
	for _, offering := range offerings {
		if !offering.Enabled || !slices.Contains(offering.Features, feature) {
			continue
		}
		if available != nil && !available(offering.ID) {
			continue
		}
		if offering.ModelID != "" && !slices.Contains(models, offering.ModelID) {
			models = append(models, offering.ModelID)
		}
	}
	return models
}

// StyleSkillModel is one image model the Skills page lists (#1447).
type StyleSkillModel struct {
	ID   string
	Name string
	// Supported: some Offering of the model applies style Skills.
	Supported bool
	// Reason is the Schema's reason of a model that applies none, or "".
	Reason string
	// offerings are the model's Offerings that apply style Skills.
	offerings []generation.Offering
}

// Hold reports whether the model's prompt holds the Skill, and the length and
// limit of the closest Offering when it does not.
func (model StyleSkillModel) Hold(skill catalog.SkillSchema, execution catalog.ChatSkillExecutionSchema) (fits bool, length, maximum int) {
	for _, offering := range model.offerings {
		needed, limit := catalog.StyleSkillLength(skill, execution, offering.Capability), catalog.PromptMaxLength(offering)
		// The person's own words need room too: a Skill that fills the prompt fits none.
		if limit <= 0 || needed < limit {
			return true, needed, limit
		}
		if maximum == 0 || needed-limit < length-maximum {
			length, maximum = needed, limit
		}
	}
	return false, length, maximum
}

// StyleSkillModelList is every image model a style Skill could go to (#1447),
// in Catalog order: the enabled Offerings available at runtime whose
// capability has a Skill template, each marked by the same feature
// StyleSkillModels and list_offerings read.
func StyleSkillModelList(offerings []generation.Offering, skills catalog.ChatSkillsSchema, available func(generation.OfferingID) bool) []StyleSkillModel {
	var models []StyleSkillModel
	for _, offering := range offerings {
		if _, styled := skills.Execution.PromptTemplates[offering.Capability]; !styled || !offering.Enabled || offering.ModelID == "" ||
			(available != nil && !available(offering.ID)) {
			continue
		}
		index := slices.IndexFunc(models, func(model StyleSkillModel) bool { return model.ID == offering.ModelID })
		if index < 0 {
			index = len(models)
			models = append(models, StyleSkillModel{ID: offering.ModelID, Name: offering.ModelName, Reason: skills.StyleModelReason(offering.ModelID)})
		}
		if skills.TakesStyleSkill(offering) {
			model := &models[index]
			model.Supported, model.Reason = true, ""
			model.offerings = append(model.offerings, offering)
		}
	}
	return models
}
