package catalog_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #819: Seedream 5.5 (doubao-seedream-5-5-261028) rides the Jimeng connection
// and adapter of 4.5 and differs only in what the Schema declares. The facts
// are the current official Ark pages (read 2026-12-03).

func seedream55IDs() []string {
	return []string{"jimeng/seedream-5-5/text-to-image", "jimeng/seedream-5-5/image-to-image"}
}

func normalize55(t *testing.T, c *catalog.Catalog, id string, input map[string]any) (map[string]any, error) {
	t.Helper()
	offering, ok := c.Get(generation.OfferingID(id))
	if !ok {
		t.Fatalf("%s is not in the Catalog", id)
	}
	if offering.Capability == "image-to-image" {
		if _, has := input["reference_assets"]; !has {
			input["reference_assets"] = []string{"asset"}
		}
	}
	raw, _ := json.Marshal(input)
	_, normalized, err := c.Normalize(offering.Capability, offering.ID, raw)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	_ = json.Unmarshal(normalized, &values)
	return values, nil
}

func TestSeedream55SameConnectionAndModel(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range seedream55IDs() {
		offering, ok := c.Get(generation.OfferingID(id))
		if !ok || !offering.Enabled {
			t.Fatalf("%s must be an enabled Offering", id)
		}
		if offering.ModelID != "doubao-seedream-5-5-261028" || offering.ProviderID != "jimeng" || offering.AdapterKey != "jimeng-images.v1" {
			t.Fatalf("%s uses model %q provider %q adapter %q", id, offering.ModelID, offering.ProviderID, offering.AdapterKey)
		}
		for _, parameter := range offering.Parameters {
			switch parameter.Name {
			case "sequential_image_generation", "max_images":
				t.Fatalf("%s declares %s: Seedream 5.5 has no group generation", id, parameter.Name)
			}
		}
		if offering.EstimatedCreditsUnitParameter != "" {
			t.Fatalf("%s has no per-image count parameter to scale the estimate", id)
		}
		if len(offering.InputRules) != 0 {
			t.Fatalf("%s: the 15 picture total only applies to group generation", id)
		}
	}
}

// Seedream 5.5 declares its own size contract (#819): explicit width x height
// only (the 1K, 1.5K and 2K tiers leave the ratio to the model, #267), each
// ratio at its highest resolution under the 8294400 pixel ceiling, no forced
// remapping and no retired values carried over from 4.5.
func TestSeedream55SizeIsItsOwnContract(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range seedream55IDs() {
		offering, _ := c.Get(generation.OfferingID(id))
		for _, parameter := range offering.Parameters {
			if parameter.Name == "prompt" && parameter.MaxLength != 0 {
				t.Fatalf("%s: the official 300 characters is advice, not a limit the platform enforces (#700)", id)
			}
			if parameter.Name == "prompt_optimization" {
				t.Fatalf("%s: 5.5 only has the default standard prompt optimization, nothing to declare", id)
			}
			if parameter.Name != "size" {
				continue
			}
			if len(parameter.ForcedWhen) != 0 || len(parameter.LegacyValues) != 0 {
				t.Fatalf("%s size must not carry 4.5's forced mapping or legacy values", id)
			}
			if len(parameter.Options) != 5 {
				t.Fatalf("%s size options = %d, want the five top-of-ratio sizes", id, len(parameter.Options))
			}
		}
		for _, chosen := range []string{"", "2880x2880", "3840x2160", "2160x3840", "3264x2448", "2448x3264"} {
			input := map[string]any{"prompt": "x"}
			want := chosen
			if chosen == "" {
				want = "2880x2880"
			} else {
				input["size"] = chosen
			}
			values, err := normalize55(t, c, id, input)
			if err != nil || values["size"] != want {
				t.Fatalf("%s size %q -> %v (%v), want %s", id, chosen, values["size"], err, want)
			}
		}
		for _, refused := range []string{"2K", "4K", "1K", "4096x4096", "5504x3040", "2900x2900", "3840x2400", "1024x768"} {
			if _, err := normalize55(t, c, id, map[string]any{"prompt": "x", "size": refused}); err == nil {
				t.Fatalf("%s size %s is not a declared size and must be refused", id, refused)
			}
		}
	}
}

func TestSeedream55OutputIsPNGAndBackgroundIsChoosable(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range seedream55IDs() {
		values, err := normalize55(t, c, id, map[string]any{"prompt": "x", "output_format": "jpeg"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if values["output_format"] != "png" || values["response_format"] != "b64_json" || values["watermark"] != false {
			t.Fatalf("%s must send png, b64_json and no watermark whatever is asked: %v", id, values)
		}
		for _, background := range []string{"auto", "opaque", "transparent"} {
			values, err := normalize55(t, c, id, map[string]any{"prompt": "x", "background": background})
			if err != nil || values["background"] != background {
				t.Fatalf("%s background %s: %v %v", id, background, values["background"], err)
			}
		}
		if values, _ := normalize55(t, c, id, map[string]any{"prompt": "x"}); values["background"] != "auto" {
			t.Fatalf("%s background defaults to auto, got %v", id, values["background"])
		}
	}
}

func TestSeedream55TakesAtMostTenReferencePictures(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	id := "jimeng/seedream-5-5/image-to-image"
	for count, wantErr := range map[int]bool{1: false, 10: false, 11: true, 14: true} {
		refs := make([]string, count)
		for index := range refs {
			refs[index] = fmt.Sprintf("asset-%d", index)
		}
		_, err := normalize55(t, c, id, map[string]any{"prompt": "x", "reference_assets": refs})
		if (err != nil) != wantErr {
			t.Fatalf("%d references: error = %v, want error %v", count, err, wantErr)
		}
	}
}
