package catalog_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1480: Qwen-Image 3.5 on Alibaba Cloud Model Studio's OpenAI-compatible image
// route. The facts are the official pages read on 2026-12-31.

var qwen35IDs = []string{"bailian/qwen-image-3.5/text-to-image", "bailian/qwen-image-3.5/image-to-image"}

func TestQwenImage35IsManualOnly(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := c.Application()
	for _, id := range qwen35IDs {
		offering, ok := c.Get(generation.OfferingID(id))
		if !ok || !offering.Enabled || offering.Recommended || offering.Default {
			t.Fatalf("%s must be offered for manual choice only: %+v", id, offering.Recommended)
		}
		if offering.ModelID != "qwen-image-3.5" || offering.ProviderID != "bailian" || offering.AdapterKey != "bailian-images.v1" {
			t.Fatalf("%s uses model %q provider %q adapter %q", id, offering.ModelID, offering.ProviderID, offering.AdapterKey)
		}
		if offering.IdempotentSubmission || offering.NativePricing != nil {
			t.Fatalf("%s: the vendor documents no idempotency key, and native pricing cannot count reference images", id)
		}
		for _, profile := range application.Chat.Image2DUsage.Profiles {
			for shape, ids := range profile.RecommendedOfferings {
				if slices.Contains(ids, id) {
					t.Fatalf("purpose %q shape %q recommends %s", profile.ID, shape, id)
				}
			}
		}
	}
	for _, connection := range application.Runtime.ProviderConnections {
		if connection.ID != "bailian-images" {
			continue
		}
		settings := application.Runtime.Configuration.Settings
		if key := settings[connection.APIKeySetting]; !key.Secret || key.Environment[0].Name != "DASHSCOPE_API_KEY" {
			t.Fatalf("key setting = %+v", key)
		}
		// The address holds the customer's workspace ID, so there is no default.
		if base := settings[connection.BaseURLSetting]; base.Default != "" || base.Environment[0].Name != "DASHSCOPE_BASE_URL" {
			t.Fatalf("address setting = %+v", base)
		}
		return
	}
	t.Fatal("the bailian-images connection is missing")
}

func TestQwenImage35Parameters(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range qwen35IDs {
		values, err := normalize55(t, c, id, map[string]any{"prompt": "x", "watermark": true, "response_format": "url"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		// prompt_extend is stated even when off: the vendor's default is on.
		for name, want := range map[string]any{"size": "2048x2048", "background": "auto", "prompt_extend": false, "watermark": false, "response_format": "b64_json"} {
			if got, set := values[name]; !set || got != want {
				t.Errorf("%s %s = %v (set %v), want %v", id, name, got, set, want)
			}
		}
		for size, valid := range map[string]bool{
			"2688x1512": true, "1512x2688": true, "2304x1728": true, "1728x2304": true, "2496x1664": true, "1664x2496": true,
			"512x512": true, "1024x1024": true, "5760x720": true,
			"auto": false, "2K": false, "511x512": false, "2048x2049": false, "5768x720": false, "2048*2048": false,
		} {
			if _, err := normalize55(t, c, id, map[string]any{"prompt": "x", "size": size}); (err == nil) != valid {
				t.Errorf("%s size %s: err = %v, want valid = %v", id, size, err, valid)
			}
		}
		for _, name := range []string{"negative_prompt", "mask", "seed", "n", "prompt_extend_mode", "enable_thinking"} {
			if name == "mask" && id == qwen35IDs[1] {
				continue // the edit takes one (#1483)
			}
			if _, err := normalize55(t, c, id, map[string]any{"prompt": "x", name: "1"}); err == nil {
				t.Errorf("%s accepts %s", id, name)
			}
		}
		if _, err := normalize55(t, c, id, map[string]any{"prompt": "x", "prompt_extend": "true"}); err == nil {
			t.Errorf("%s: prompt_extend takes a boolean only", id)
		}
	}
	if _, err := normalize55(t, c, qwen35IDs[0], map[string]any{"prompt": "x", "consistent_edit": true}); err == nil {
		t.Error("consistent editing needs a reference image: text to image must not take it")
	}
}

// The vendor forbids force_rgba together with consistent_edit. The step is
// refused with a sentence that says what to change; neither value is dropped.
func TestQwenImage35TransparentAndConsistentEditExcludeEachOther(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	edit := qwen35IDs[1]
	for _, input := range []map[string]any{
		{"prompt": "x", "background": "transparent"},
		{"prompt": "x", "consistent_edit": true},
	} {
		if _, err := normalize55(t, c, edit, input); err != nil {
			t.Fatalf("%v: %v", input, err)
		}
	}
	_, err = normalize55(t, c, edit, map[string]any{"prompt": "x", "background": "transparent", "consistent_edit": true})
	if err == nil || !strings.Contains(err.Error(), "透明背景与持续编辑不能同时开启") {
		t.Fatalf("both on: %v", err)
	}
	// The person reads the reason itself, in their language, not a generic "invalid input".
	refusal := generation.UserFacingError(err)
	if refusal == nil || refusal.Code != generation.ErrInvalidInput {
		t.Fatalf("the reason does not reach the person: %#v", err)
	}
	if got := refusal.LocalizedDetail(func(text string) string { return "EN " + text }); got != "EN "+refusal.Detail {
		t.Fatalf("the reason is not translated: %q", got)
	}
	if _, err := normalize55(t, c, edit, map[string]any{"prompt": "x", "consistent_edit": "true"}); err == nil {
		t.Fatal("consistent_edit takes a boolean only")
	}
	// The panel locks each one while the other is on.
	offering, _ := c.Get(generation.OfferingID(edit))
	locked := map[string]string{}
	for _, parameter := range offering.Parameters {
		if parameter.Presentation != nil && len(parameter.Presentation.DisabledWhen) == 1 {
			locked[parameter.Name] = parameter.Presentation.DisabledWhen[0].Parameter
		}
	}
	if len(locked) != 2 || locked["background"] != "consistent_edit" || locked["consistent_edit"] != "background" {
		t.Fatalf("locks = %v", locked)
	}
	for count, valid := range map[int]bool{0: false, 1: true, 10: true, 11: false} {
		references := make([]string, count)
		for index := range references {
			references[index] = strings.Repeat("a", index+1)
		}
		if _, err := normalize55(t, c, edit, map[string]any{"prompt": "x", "reference_assets": references}); (err == nil) != valid {
			t.Errorf("%d reference images: %v, want valid = %v", count, err, valid)
		}
	}
}
