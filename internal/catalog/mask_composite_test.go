package catalog

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// #1107: mask_composite needs one reference picture, one mask, the backdrop
// colour the reference is flattened over and an inline answer; anything else
// would load a declaration the adapter cannot carry out.
func TestLoadValidatesMaskComposite(t *testing.T) {
	t.Parallel()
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

// A Catalog written before #1107 has neither the declaration nor the masked
// size note; it still loads. A note without its placeholders does not.
// The same holds for the texts of an edit that is not composed (#1328).
func TestLoadTakesACatalogWithoutTheMaskedSizeNote(t *testing.T) {
	t.Parallel()
	const uncomposed, mcpNote = "canvas_output_size_uncomposed_template", "masked_size_note"
	load := func(change func(map[string]any)) error {
		var doc map[string]any
		if err := json.Unmarshal(defaultCatalog, &doc); err != nil {
			t.Fatal(err)
		}
		application := doc["application"].(map[string]any)
		context := application["chat"].(map[string]any)["context"].(map[string]any)
		change(context)
		if _, kept := context[uncomposed]; !kept {
			localization := application["localization"].(map[string]any)
			localization["coverage"] = slices.DeleteFunc(localization["coverage"].([]any), func(path any) bool { return path == "chat.context."+uncomposed })
			fields := localization["bundles"].(map[string]any)["en"].(map[string]any)["fields"].(map[string]any)
			delete(fields, "chat.context."+uncomposed)
			delete(fields, "mcp_public.messages."+mcpNote)
			delete(application["mcp_public"].(map[string]any)["messages"].(map[string]any), mcpNote)
		}
		for _, raw := range doc["offerings"].([]any) {
			if options, ok := raw.(map[string]any)["provider_options"].(map[string]any); ok {
				delete(options, "mask_composite")
				delete(options, "mask_reference") // needs the composition (#1483)
			}
		}
		raw, _ := json.Marshal(doc)
		_, err := Load(bytes.NewReader(raw))
		return err
	}
	const key = "canvas_output_size_masked_template"
	if err := load(func(context map[string]any) { delete(context, key) }); err != nil {
		t.Errorf("without the note: %v", err)
	}
	if err := load(func(context map[string]any) { context[key] = "{size}" }); err == nil || !strings.Contains(err.Error(), key) {
		t.Errorf("a note without {canvas}: %v, want a refusal", err)
	}
	if err := load(func(context map[string]any) { delete(context, uncomposed) }); err != nil {
		t.Errorf("without the texts of an uncomposed edit: %v", err)
	}
	if err := load(func(context map[string]any) { context[uncomposed] = "{size}" }); err == nil || !strings.Contains(err.Error(), uncomposed) {
		t.Errorf("an uncomposed note without {canvas}: %v, want a refusal", err)
	}
}
