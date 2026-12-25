package catalog

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// ChatSkillRecipeSchema is an executable, versioned Skill definition.
// Offering-specific parameter names are resolved from their semantic roles.
type ChatSkillRecipeSchema struct {
	ID       string                      `json:"id"`
	Revision string                      `json:"revision"`
	Steps    []ChatSkillRecipeStepSchema `json:"steps"`
}

type ChatSkillRecipeStepSchema struct {
	Key            string            `json:"key"`
	Label          string            `json:"label"`
	Capability     schema.Capability `json:"capability"`
	PromptTemplate string            `json:"prompt_template"`
	OutputRole     string            `json:"output_role"`
	SourceStepKey  string            `json:"source_step_key,omitempty"`
	// AdditionalSourceStepKeys are the earlier steps whose pictures this step also
	// takes, sent in this order after the SourceStepKey one (#1429). They need a
	// SourceStepKey, and the step starts only once every one of them is accepted.
	AdditionalSourceStepKeys []string                   `json:"additional_source_step_keys,omitempty"`
	StaticInput              map[string]json.RawMessage `json:"static_input,omitempty"`
	// IncludeSourceAsset sends the run's original picture as this step's last
	// reference, after the views it is drawn from (#409). It needs a SourceStepKey;
	// a step without one already takes the original picture.
	IncludeSourceAsset bool `json:"include_source_asset,omitempty"`
	// Optional: the run is complete without this step (#65).
	Optional bool `json:"optional,omitempty"`
}

func validateSkillRecipes(recipes []ChatSkillRecipeSchema) error {
	seen := map[string]bool{}
	for _, recipe := range recipes {
		if strings.TrimSpace(recipe.ID) == "" || strings.TrimSpace(recipe.Revision) == "" ||
			seen[recipe.ID] || len(recipe.Steps) == 0 || len(recipe.Steps) > 16 {
			return fmt.Errorf("invalid skill recipe %q", recipe.ID)
		}
		seen[recipe.ID] = true
		prior, optional := map[string]bool{}, map[string]bool{}
		for _, step := range recipe.Steps {
			if strings.TrimSpace(step.Key) == "" || prior[step.Key] ||
				strings.TrimSpace(step.Label) == "" || step.Capability != schema.ImageToImage ||
				strings.TrimSpace(step.PromptTemplate) == "" || strings.TrimSpace(step.OutputRole) == "" ||
				(step.SourceStepKey != "" && !prior[step.SourceStepKey]) ||
				(step.IncludeSourceAsset && step.SourceStepKey == "") {
				return fmt.Errorf("invalid step %q in skill recipe %q", step.Key, recipe.ID)
			}
			used := map[string]bool{step.SourceStepKey: true}
			for _, source := range step.AdditionalSourceStepKeys {
				if step.SourceStepKey == "" || !prior[source] || used[source] {
					return fmt.Errorf("step %q in skill recipe %q: additional_source_step_keys %q must be distinct earlier steps after source_step_key",
						step.Key, recipe.ID, source)
				}
				used[source] = true
			}
			for source := range used {
				if !step.Optional && optional[source] {
					return fmt.Errorf("step %q in skill recipe %q is always made, so it cannot use the optional step %q", step.Key, recipe.ID, source)
				}
			}
			for key, value := range step.StaticInput {
				if strings.TrimSpace(key) == "" || len(value) == 0 || !json.Valid(value) {
					return fmt.Errorf("invalid static input %q in skill recipe %q", key, recipe.ID)
				}
			}
			prior[step.Key], optional[step.Key] = true, step.Optional
		}
	}
	return nil
}
