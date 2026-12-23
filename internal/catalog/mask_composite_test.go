package catalog

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// #1107: mask_composite needs one reference picture, one mask, the backdrop
// colour the reference is flattened over and an inline answer; anything else
// would load a declaration the adapter cannot carry out.
func TestLoadValidatesMaskComposite(t *testing.T) {
	const masked = "openai/gpt-image-2/image-to-image"
	parameter := func(offering map[string]any, name string) map[string]any {
		for _, raw := range offering["parameters"].([]any) {
			if p := raw.(map[string]any); p["name"] == name {
				return p
			}
		}
		t.Fatalf("no parameter %s", name)
		return nil
	}
	options := func(offering map[string]any) map[string]any { return offering["provider_options"].(map[string]any) }
	declare := func(tolerance any) func(map[string]any) {
		return func(o map[string]any) {
			options(o)["mask_composite"] = map[string]any{"background_tolerance": tolerance}
		}
	}
	for name, c := range map[string]struct {
		offering string
		mutate   func(map[string]any)
	}{
		"an Offering without a mask": {"gemini/gemini-nano-banana-3/image-to-image", declare(12)},
		"no reference semantic":      {masked, func(o map[string]any) { delete(parameter(o, "reference_assets"), "semantic") }},
		"no alpha_flatten":           {masked, func(o map[string]any) { delete(parameter(o, "reference_assets"), "alpha_flatten") }},
		"no tolerance":               {masked, declare(0)},
		"tolerance too big":          {masked, declare(256)},
		"no inline answer": {masked, func(o map[string]any) {
			response := options(o)["response"].(map[string]any)
			delete(response, "base64_field")
			response["url_field"] = "url"
			o["asset_hosts"] = []any{"example.test"}
		}},
	} {
		var doc map[string]any
		if err := json.Unmarshal(defaultCatalog, &doc); err != nil {
			t.Fatal(err)
		}
		for _, raw := range doc["offerings"].([]any) {
			if o := raw.(map[string]any); o["id"] == c.offering {
				c.mutate(o)
			}
		}
		raw, _ := json.Marshal(doc)
		if _, err := Load(bytes.NewReader(raw)); err == nil || !strings.Contains(err.Error(), "mask_composite") {
			t.Errorf("%s: %v, want a mask_composite refusal", name, err)
		}
	}
}
