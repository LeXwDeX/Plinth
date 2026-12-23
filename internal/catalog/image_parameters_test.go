package catalog_test

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"testing"
)

func TestImageParameterBoundaries(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, input string
		valid     bool
	}{
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","size":"2048x1152","n":10}`, true},
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","quality":"xhigh"}`, true},
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","quality":"max"}`, true},
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","size":"1025x1024"}`, false},
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","size":"3840x3840"}`, false},
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","n":1.5}`, false},
		{"openai/gpt-image-2/text-to-image", `{"prompt":"x","output_format":"jpeg","background":"transparent"}`, true},
		// Seedream 5.5 的尺寸合同见 seedream55_819_test.go；4.5 已停用（#840），不再接受新请求。
		// advised 不再覆盖非法值：仍按声明的合法范围拒绝。
		{"gemini/gemini-nano-banana-3/text-to-image", `{"prompt":"x","image_size":"512"}`, false},
		{"gemini/gemini-nano-banana-3/text-to-image", `{"prompt":"x","aspect_ratio":"16:9","image_size":"4K"}`, true},
	} {
		t.Run(tc.id+tc.input, func(t *testing.T) {
			o, _ := c.Get(generation.OfferingID(tc.id))
			_, _, err := c.Normalize(o.Capability, o.ID, []byte(tc.input))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
	// 合法质量建议值保留，组合 forced_when 仍生效；规范化保持幂等。
	gpt, _ := c.Get("openai/gpt-image-2/text-to-image")
	for _, background := range []string{"transparent", "opaque", "auto"} {
		in := `{"prompt":"x","quality":"low","output_format":"jpeg","background":"` + background + `"}`
		_, first, err := c.Normalize(gpt.Capability, gpt.ID, []byte(in))
		if err != nil {
			t.Fatal(err)
		}
		_, second, err := c.Normalize(gpt.Capability, gpt.ID, first)
		if err != nil {
			t.Fatal(err)
		}
		var a, b map[string]any
		_ = json.Unmarshal(first, &a)
		_ = json.Unmarshal(second, &b)
		if a["output_format"] != "png" || b["output_format"] != "png" || a["quality"] != "low" || b["quality"] != "low" {
			t.Fatalf("background=%s format=%v/%v quality=%v/%v", background, a["output_format"], b["output_format"], a["quality"], b["quality"])
		}
	}
	gemini, _ := c.Get("gemini/gemini-nano-banana-3/text-to-image")
	_, fixed, err := c.Normalize(gemini.Capability, gemini.ID, []byte(`{"prompt":"x","image_size":"1K"}`))
	if err != nil {
		t.Fatal(err)
	}
	var geminiValues map[string]any
	_ = json.Unmarshal(fixed, &geminiValues)
	if geminiValues["image_size"] != "1K" {
		t.Fatalf("gemini image_size = %v, want legal advised 1K", geminiValues["image_size"])
	}
}

// The max_total_items input rule (a reference picture count plus a generated
// picture count over one limit) was only declared by the Seedream 4.5 Offerings,
// removed with the model (#933), so it is exercised on a test-local copy of the
// Seedream 5.5 image-to-image Offering that declares it the way 4.5 did: a group
// count parameter, shown only for group generation, and the rule over it and the
// reference pictures. The same-ratio size lift (a size forced_when) 4.5 also
// had is not declared by Seedream 5.5 (seedream55_819_test.go asserts it has
// no forced mapping), so it is gone from the Catalog with 4.5; the picker's
// handling of such a rule (selectableOptions) is covered by a test-local
// parameter in src/lib/agent-offerings.test.ts.
func TestMaxTotalItemsInputRuleOnATestLocalOffering(t *testing.T) {
	t.Parallel()
	var doc map[string]any
	if err := json.Unmarshal(catalogtest.DefaultCatalogBytes(t), &doc); err != nil {
		t.Fatal(err)
	}
	const id = "jimeng/seedream-5-5/image-to-image"
	for _, raw := range doc["offerings"].([]any) {
		offering := raw.(map[string]any)
		if offering["id"] != id {
			continue
		}
		var added []any
		for _, parameter := range []string{
			`{"name":"sequential_image_generation","label":"Group generation","adjustment_policy":"advised","adjustment_reason":"Off by default","type":"select","options":[{"value":"disabled","label":"Off"},{"value":"auto","label":"Auto"}],"presentation":{"surface":"readonly","control":"select"},"default":"disabled"}`,
			`{"name":"max_images","label":"Pictures per task","adjustment_policy":"advised","adjustment_reason":"One by default","type":"number","minimum":1,"maximum":15,"integer":true,"presentation":{"surface":"readonly","control":"number","step":1,"disabled_when":[{"parameter":"sequential_image_generation","operator":"equals","value":"disabled"}]},"wire_name":"sequential_image_generation_options.max_images","default":1,"omit_when":[{"parameter":"sequential_image_generation","operator":"equals","value":"disabled"}]}`,
		} {
			var value any
			if err := json.Unmarshal([]byte(parameter), &value); err != nil {
				t.Fatal(err)
			}
			added = append(added, value)
		}
		offering["parameters"] = append(offering["parameters"].([]any), added...)
		offering["input_rules"] = []any{map[string]any{
			"parameters": []string{"reference_assets", "max_images"}, "max_total_items": 15, "message": "At most 15 pictures in all",
		}}
	}
	raw, _ := json.Marshal(doc)
	c, err := catalog.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := c.Get(id)
	// Seedream 5.5 takes at most 10 reference pictures; with 6 generated ones
	// that is 16 over the limit of 15.
	refs := make([]string, 10)
	for i := range refs {
		refs[i] = "asset"
	}
	for _, mode := range []string{"auto", "disabled"} {
		input, _ := json.Marshal(map[string]any{"prompt": "x", "reference_assets": refs, "sequential_image_generation": mode, "max_images": 6})
		_, _, err := c.Normalize(o.Capability, o.ID, input)
		if (err == nil) != (mode == "disabled") {
			t.Fatalf("combined limit mode=%s error=%v", mode, err)
		}
	}
}

// #267: no output-size parameter offers or defaults to a value that leaves the
// picture's proportions to the model, and a retired value still maps to an
// explicit size for callers and stored pins that send it.
func TestOutputSizeIsAlwaysAnExplicitTarget(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, offering := range append(c.List(generation.TextToImage), c.List(generation.ImageToImage)...) {
		for _, parameter := range offering.Parameters {
			if parameter.Semantic != "output-size" {
				continue
			}
			for _, retired := range []string{"auto", "2K", "4K"} {
				if parameter.Name != "aspect_ratio" && strings.Contains(string(parameter.Default), `"`+retired+`"`) {
					t.Fatalf("%s %s defaults to %s", offering.ID, parameter.Name, retired)
				}
				for _, option := range parameter.Options {
					if option.Value == retired {
						t.Fatalf("%s %s still offers %s", offering.ID, parameter.Name, retired)
					}
				}
			}
		}
	}
	gpt, _ := c.Get("openai/gpt-image-2/text-to-image")
	_, normalized, err := c.Normalize(gpt.Capability, gpt.ID, []byte(`{"prompt":"x","size":"auto"}`))
	if err != nil || !strings.Contains(string(normalized), `"size":"`+declaredDefaultSize(t, gpt)+`"`) {
		t.Fatalf("legacy auto = %s, %v", normalized, err)
	}
}
