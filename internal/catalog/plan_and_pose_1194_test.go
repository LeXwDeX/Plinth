package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1194: a plan that does not include the request has its own text in both
// languages. It says topping up does not help and gives the person a way on:
// another model, preferably from another provider.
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
		needles := []string{"套餐", "充值", "其他服务商", "模型"}
		if strings.HasPrefix(name, "en") {
			needles = []string{"plan", "credits", "other provider", "model"}
		}
		for _, needle := range needles {
			if !strings.Contains(strings.ToLower(text), needle) {
				t.Errorf("%s does not say %q: %q", name, needle, text)
			}
		}
		// No shipped Offering is documented to pass once the pose is dropped (nano-banana-3 needs no Pro plan
		// with or without one, the free plan refuses every create), so the person is never told to clear it.
		if strings.HasSuffix(name, "public") && (strings.Contains(text, "姿势") || strings.Contains(strings.ToLower(text), "pose")) {
			t.Errorf("%s sends the person to the pose setting: %q", name, text)
		}
		if strings.HasSuffix(name, "agent") && !strings.Contains(text, "ask_choice") {
			t.Errorf("%s names no one-step way on: %q", name, text)
		}
	}
	// Some capabilities ship a single usable model (uv-unwrap, for one), so another model is offered only if there is one.
	for name, condition := range map[string]string{
		"zh public": "如果这项功能还有其他可用的模型",
		"en public": "If another model is available",
		"zh agent":  "没有其他可用模型时不要开选择卡",
		"en agent":  "no other available model, open no choice card",
	} {
		if text, _ := texts[name].(string); !strings.Contains(text, condition) {
			t.Errorf("%s offers another model without a condition: %q", name, text)
		}
	}
	// The server refuses another model than the one the person locked (model_choice_conflict), so a card would lead nowhere.
	for name, lock := range map[string]string{
		"zh agent": "服务端会拒绝改用别的模型，也不要开选择卡",
		"en agent": "the server refuses any other model, so open no choice card either",
	} {
		if text, _ := texts[name].(string); !strings.Contains(text, lock) {
			t.Errorf("%s offers a card although the person locked the model: %q", name, text)
		}
	}
	// ask_choice refuses a card with fewer than two options, so a single other model needs a second, unpaid one.
	for name, second := range map[string]string{
		"zh agent": "只有一个可换的模型时，第二项写“先不做这一步”",
		"en agent": "when only one other model is available, make the second one \"Skip this step for now\"",
	} {
		if text, _ := texts[name].(string); !strings.Contains(text, second) {
			t.Errorf("%s names no second option when one other model is left: %q", name, text)
		}
	}
}

// #1194: with a pose, Meshy ignores aspect_ratio on the Nano Banana
// text-to-image Offering: the control is locked and the value is not sent.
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
	if checked != 1 {
		t.Fatalf("checked %d aspect_ratio parameters, want the one Nano Banana Offering", checked)
	}
}
