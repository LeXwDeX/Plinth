package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1194: a plan that does not include the request has its own text in both
// languages. It says topping up does not help and gives the person a way on:
// another model, or the same request without the pose.
func TestPlanUpgradeTextsOfferAWayOn1194(t *testing.T) {
	application := applicationOf(t, defaultCatalogDocument(t))
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)
	byClass := application["chat"].(map[string]any)["presentation"].(map[string]any)["messages"].(map[string]any)["generation_failed_by_class"].(map[string]any)
	texts := map[string]any{
		"zh public": application["content"].(map[string]any)["messages"].(map[string]any)["failure.plan_upgrade_required"],
		"en public": english["messages"].(map[string]any)["failure.plan_upgrade_required"],
		"zh agent":  byClass["plan_upgrade_required"],
		"en agent":  english["fields"].(map[string]any)["chat.presentation.messages.generation_failed_by_class.plan_upgrade_required"],
	}
	for name, value := range texts {
		text, _ := value.(string)
		needles := []string{"套餐", "充值", "姿势模式", "模型"}
		if strings.HasPrefix(name, "en") {
			needles = []string{"plan", "credits", "pose mode", "model"}
		}
		for _, needle := range needles {
			if !strings.Contains(strings.ToLower(text), needle) {
				t.Errorf("%s does not say %q: %q", name, needle, text)
			}
		}
		if strings.HasSuffix(name, "agent") && !strings.Contains(text, "ask_choice") {
			t.Errorf("%s names no one-step way on: %q", name, text)
		}
	}
}

// #1194: with a pose, Meshy ignores aspect_ratio on the two Nano Banana
// text-to-image Offerings: the control is locked and the value is not sent.
func TestNanoBananaPoseLocksAndOmitsAspectRatio1194(t *testing.T) {
	checked := 0
	for _, offering := range shippedProduct(t).List(generation.TextToImage) {
		if offering.ProviderID != "meshy" {
			continue
		}
		for _, parameter := range offering.Parameters {
			if parameter.Name != "aspect_ratio" {
				continue
			}
			checked++
			for _, tc := range []struct {
				values map[string]any
				want   bool
			}{
				{map[string]any{"aspect_ratio": "16:9"}, false},
				{map[string]any{"aspect_ratio": "16:9", "pose_mode": ""}, false},
				{map[string]any{"aspect_ratio": "16:9", "pose_mode": "a-pose"}, true},
				{map[string]any{"aspect_ratio": "16:9", "pose_mode": "t-pose"}, true},
				{map[string]any{"aspect_ratio": "16:9", "generate_multi_view": true}, true},
			} {
				locked := false
				for _, condition := range parameter.Presentation.DisabledWhen {
					locked = locked || schema.ConditionMatches(condition, tc.values)
				}
				if omitted := schema.ParameterOmitted(parameter, tc.values); omitted != tc.want || locked != tc.want {
					t.Errorf("%s %v: omitted %v, locked %v, want %v", offering.ID, tc.values, omitted, locked, tc.want)
				}
			}
		}
	}
	if checked != 2 {
		t.Fatalf("checked %d aspect_ratio parameters, want the two Nano Banana Offerings", checked)
	}
}
