package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// styleSkillModel is one image model of the Skills page's list (#1447).
type styleSkillModel struct {
	ModelID   string `json:"model_id"`
	Name      string `json:"name"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

type skillSwitchModel struct {
	ModelID string `json:"model_id"`
	Name    string `json:"name"`
}

// unavailableSkill says why a Skill cannot be picked now, in the reader's
// locale, and which models the person can switch to for it.
type unavailableSkill struct {
	ID           string             `json:"id"`
	Message      string             `json:"message"`
	SwitchModels []skillSwitchModel `json:"switch_models"`
}

// skillAvailability answers which Skills one effective-configuration request
// can use. Everything it knows about a model comes from the Product Schema.
type skillAvailability struct {
	server       *Server
	locale       string
	domain       string
	modelID      string
	enabledTools []string
	models       []chat.StyleSkillModel
	// styled: an enabled tool of this domain submits a capability style Skills have a template for.
	styled bool
}

func (s *Server) skillAvailability(r *http.Request, domain, modelID string, enabledTools []string) skillAvailability {
	result := skillAvailability{server: s, locale: requestLocale(r), domain: domain, modelID: modelID, enabledTools: enabledTools}
	if s.generation != nil {
		result.models = chat.StyleSkillModelList(s.generation.Offerings(""), s.application.Chat.Skills, s.generation.OfferingAvailable)
	}
	for _, tool := range s.application.Chat.Tools {
		if !slices.Contains(tool.Execution.Domains, domain) || !slices.Contains(enabledTools, tool.Name) {
			continue
		}
		for capability := range s.application.Chat.Skills.Execution.PromptTemplates {
			result.styled = result.styled || slices.Contains(tool.Execution.Capabilities, capability)
		}
	}
	return result
}

// message is a Schema message in the reader's locale; a custom Catalog without
// it (#1447 added most of these) gets the general sentence it already had.
func (a skillAvailability) message(key string, replacements ...string) string {
	text := a.server.messageIn(a.locale, key)
	if strings.TrimSpace(text) == "" {
		return a.server.messageIn(a.locale, "ui.workspace.skills.unavailable")
	}
	return strings.NewReplacer(replacements...).Replace(text)
}

func (a skillAvailability) name(model chat.StyleSkillModel) string {
	if model.Name == "" {
		return model.ID
	}
	return a.server.textIn(a.locale, model.Name)
}

// reason is why a model takes no style Skill: the Schema's own, else the general one.
func (a skillAvailability) reason(model chat.StyleSkillModel) string {
	if model.Reason != "" {
		return a.server.textIn(a.locale, model.Reason)
	}
	return a.server.messageIn(a.locale, "ui.workspace.skills.unavailable_model_default")
}

func (a skillAvailability) wireModels() []styleSkillModel {
	models := make([]styleSkillModel, 0, len(a.models))
	for _, model := range a.models {
		wire := styleSkillModel{ModelID: model.ID, Name: a.name(model), Supported: model.Supported}
		if !model.Supported {
			wire.Reason = a.reason(model)
		}
		models = append(models, wire)
	}
	return models
}

// refuse is nil when the Skill can be picked now.
//
//   - A tool-binding Skill needs its tool enabled for the domain.
//   - An instruction Skill is read by the Agent, so nothing limits it.
//   - A style Skill goes into an image prompt: it needs a 2D stage and a model
//     (the chosen one, or any when none is) that takes Skills and holds this one.
func (a skillAvailability) refuse(skill catalog.SkillSchema) *unavailableSkill {
	refusal := func(message string, models []skillSwitchModel) *unavailableSkill {
		return &unavailableSkill{ID: skill.ID, Message: message, SwitchModels: models}
	}
	none := []skillSwitchModel{}
	switch skill.Kind() {
	case catalog.SkillKindInstruction:
		return nil
	case catalog.SkillKindTool:
		if slices.Contains(a.enabledTools, skill.Tool) && a.server.toolServesDomain(skill.Tool, a.domain) {
			return nil
		}
		if a.domain != "image" && slices.Contains(a.enabledTools, skill.Tool) && a.server.toolServesDomain(skill.Tool, "image") {
			return refusal(a.message("ui.workspace.skills.unavailable_stage"), none)
		}
		return refusal(a.message("ui.unavailable.reason.picker.skill_not_enabled"), none)
	}
	if a.domain != "image" {
		return refusal(a.message("ui.workspace.skills.unavailable_stage"), none)
	}
	if !a.styled {
		return refusal(a.message("ui.unavailable.reason.picker.skill_not_enabled"), none)
	}
	execution := a.server.application.Chat.Skills.Execution
	holding := none
	var chosen, closest *chat.StyleSkillModel
	for index := range a.models {
		model := &a.models[index]
		if model.ID == a.modelID {
			chosen = model
		}
		if !model.Supported {
			continue
		}
		if fits, _, _ := model.Hold(skill, execution); fits {
			holding = append(holding, skillSwitchModel{ModelID: model.ID, Name: a.name(*model)})
		} else if closest == nil {
			closest = model
		}
	}
	if a.modelID == "" {
		if len(holding) > 0 {
			return nil
		}
		chosen = closest
	}
	if chosen == nil && len(holding) > 0 { // a model ID this list does not have
		return refusal(a.message("ui.workspace.skills.unavailable"), holding)
	}
	if chosen == nil {
		return refusal(a.message("ui.workspace.skills.unavailable_no_model"), holding)
	}
	if !chosen.Supported {
		return refusal(a.message("ui.workspace.skills.unavailable_model", "{model}", a.name(*chosen), "{reason}", a.reason(*chosen)), holding)
	}
	fits, length, maximum := chosen.Hold(skill, execution)
	if fits {
		return nil
	}
	return refusal(a.message("ui.workspace.skills.unavailable_too_long", "{model}", a.name(*chosen),
		"{length}", fmt.Sprint(length), "{maximum}", fmt.Sprint(maximum)), holding)
}

// withSkillType adds how a Skill takes effect, style or instruction, under the
// Catalog's field (#1447), so the page can name each Skill's type. A Skill
// stored before the choice existed is a style Skill, as everywhere else. A
// tool-binding Skill and a Catalog without the field add nothing.
func withSkillType(field string, skill catalog.SkillSchema, projected map[string]any) map[string]any {
	if field == "" || skill.Tool != "" {
		return projected
	}
	projected[field] = catalog.SkillApplyGenerationPrompt
	if skill.Kind() == catalog.SkillKindInstruction {
		projected[field] = catalog.SkillApplyInstruction
	}
	return projected
}
