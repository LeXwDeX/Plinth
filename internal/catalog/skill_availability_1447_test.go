package catalog_test

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// loadEdited1447 loads the shipped Catalog after a change to its document.
func loadEdited1447(t *testing.T, change func(application, skills map[string]any)) (*catalog.Catalog, error) {
	t.Helper()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	application := document["application"].(map[string]any)
	change(application, application["chat"].(map[string]any)["skills"].(map[string]any))
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return catalog.Load(bytes.NewReader(encoded))
}

// #1447: a custom Catalog written before the new fields and messages still
// loads; the reason is then empty and the instruction block uses the built-in text.
func TestCatalogWithoutTheSkillAvailabilityFieldsLoads1447(t *testing.T) {
	t.Parallel()
	loaded, err := loadEdited1447(t, func(application, skills map[string]any) {
		delete(skills, "instruction_directive_template")
		delete(skills, "instruction_truncated_template")
		delete(skills, "style_model_reasons")
		delete(skills["fields"].(map[string]any), "apply")
		messages := skills["directory"].(map[string]any)["messages"].(map[string]any)
		delete(messages, "too_long")
		delete(messages, "too_long_models")
		delete(messages, "carried_not_applied")
		english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)
		for _, table := range []map[string]any{application["content"].(map[string]any)["messages"].(map[string]any), english["messages"].(map[string]any)} {
			for key := range table {
				for _, added := range []string{"unavailable_", "switch_model", "scope.", "kind."} {
					if strings.HasPrefix(key, "ui.workspace.skills."+added) {
						delete(table, key)
					}
				}
			}
		}
		fields := english["fields"].(map[string]any)
		for key := range fields {
			for _, added := range []string{"instruction_directive", "instruction_truncated", "style_model_reasons", "directory.messages.too_long", "directory.messages.carried_not_applied"} {
				if strings.HasPrefix(key, "chat.skills."+added) {
					delete(fields, key)
				}
			}
		}
	})
	if err != nil {
		t.Fatalf("an older custom Catalog does not start: %v", err)
	}
	skills := loaded.Application().Chat.Skills
	if skills.StyleModelReason("doubao-seedream-5-5-261028") != "" {
		t.Fatal("a reason came from outside the Catalog")
	}
	if block := skills.InstructionDirective(catalog.SkillSchema{ID: "x", Name: "修图", Prompt: "正文"}); !strings.Contains(block, "正文") || !strings.Contains(block, "修图") {
		t.Fatalf("fallback block = %q", block)
	}
}

// #1447: a wrong declaration is refused at load, not shown to people.
func TestCatalogRefusesAnUnusableSkillAvailabilityDeclaration1447(t *testing.T) {
	t.Parallel()
	reason := func(id, text string) map[string]any { return map[string]any{"id": id, "reason": text} }
	for name, test := range map[string]struct {
		field string
		value any
	}{
		"template without the body": {"instruction_directive_template", "{name} {preamble}"},
		"reason without a text":     {"style_model_reasons", []any{reason("a", " ")}},
		"two reasons for a model":   {"style_model_reasons", []any{reason("a", "x"), reason("a", "y")}},
	} {
		if _, err := loadEdited1447(t, func(_, skills map[string]any) { skills[test.field] = test.value }); err == nil || !strings.Contains(err.Error(), test.field) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// #1447: GPT Image and the Nano Banana models take style Skills for both
// capabilities, Seedream does not and says why; none of that needs every model
// to have a quality parameter or every recommended size.
func TestShippedStyleSkillModels1447(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	skills := product.Application().Chat.Skills
	withoutQuality := 0
	for _, offering := range product.List("") {
		if !offering.Enabled || offering.Capability != generation.TextToImage && offering.Capability != generation.ImageToImage {
			continue
		}
		takes := skills.TakesStyleSkill(offering)
		if want := !strings.Contains(offering.ModelID, "seedream"); takes != want {
			t.Errorf("%s takes style Skills = %v, want %v", offering.ID, takes, want)
		}
		if !takes && skills.StyleModelReason(offering.ModelID) == "" {
			t.Errorf("%s declares no reason", offering.ID)
		}
		if takes && !slices.ContainsFunc(offering.Parameters, func(parameter generation.Parameter) bool { return parameter.Semantic == generation.SemanticQuality }) {
			withoutQuality++
		}
	}
	if withoutQuality == 0 {
		t.Fatal("no Skill model lacks the quality parameter: the override rule is not exercised")
	}
	for size, valid := range map[string]bool{"1024x1024": true, "16:9": true, "7x7": false} {
		err := catalog.ValidateSkillCatalogAgainstProductSchema(catalog.SkillCatalogSchema{Revision: "r", Skills: []catalog.SkillSchema{{
			ID: "personal-test", Name: "Test", RecommendedSize: size, Prompt: "style"}}}, product.Application(), product.List(""))
		if (err == nil) != valid {
			t.Errorf("recommended_size %q: err = %v, want valid = %v", size, err, valid)
		}
	}
}
