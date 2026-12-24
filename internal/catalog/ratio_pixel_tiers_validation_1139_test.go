package catalog

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

const retiredTierKey = "retired_gemini_3_pro_image_size"

// editDefaultCatalog loads the default Catalog document, lets the test change
// it, and loads the result.
func editDefaultCatalog(t *testing.T, change func(document map[string]any)) error {
	t.Helper()
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	change(document)
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Load(strings.NewReader(string(encoded)))
	return err
}

func ratioTables(document map[string]any) (ratioPixels map[string]any, tiers map[string]any) {
	artboard := document["application"].(map[string]any)["canvas"].(map[string]any)["frontend"].(map[string]any)["artboard"].(map[string]any)
	return artboard["ratio_pixels"].(map[string]any), artboard["ratio_pixel_tiers"].(map[string]any)
}

// #1139: one pixel size read as a ratio must be one ratio, in ratio_pixels and
// in every tier table (the retired table included), checked when the Catalog
// loads. The default Catalog passes; the same shape under two names (1:1 and
// 2:2) agrees.
func TestRatioPixelsOneSizeIsOneRatioWhenLoading(t *testing.T) {
	t.Parallel()
	if err := editDefaultCatalog(t, func(map[string]any) {}); err != nil {
		t.Fatalf("default Catalog: %v", err)
	}
	size := map[string]any{"width": 1024, "height": 1024}
	for name, c := range map[string]struct {
		change func(document map[string]any)
		// table is the edited table; "" means the change is accepted. The error
		// names it, either as the conflicting entry or as the earlier owner of
		// the pixel size, and names where the size was first given.
		table string
	}{
		"the same shape under another name": {func(document map[string]any) {
			_, tiers := ratioTables(document)
			tiers[retiredTierKey].(map[string]any)["1K"].(map[string]any)["2:2"] = size
		}, ""},
		"retired table gives a square size to another ratio": {func(document map[string]any) {
			_, tiers := ratioTables(document)
			tiers[retiredTierKey].(map[string]any)["1K"].(map[string]any)["50:51"] = size
		}, "ratio_pixel_tiers." + retiredTierKey + ".1K"},
		"an official tier gives a square size to another ratio": {func(document map[string]any) {
			_, tiers := ratioTables(document)
			tiers["image_size"].(map[string]any)["1K"].(map[string]any)["50:51"] = size
		}, "ratio_pixel_tiers.image_size.1K"},
		"ratio_pixels gives a tier size to another ratio": {func(document map[string]any) {
			ratioPixels, _ := ratioTables(document)
			ratioPixels["50:51"] = size
		}, "ratio_pixels"},
	} {
		t.Run(name, func(t *testing.T) {
			err := editDefaultCatalog(t, c.change)
			if c.table == "" {
				if err != nil {
					t.Fatalf("rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "同一像素不能对应不同比例") ||
				!strings.Contains(err.Error(), "frontend.artboard."+c.table+"[") && !strings.Contains(err.Error(), "已由 frontend.artboard."+c.table+" ") ||
				!strings.Contains(err.Error(), "已由 frontend.artboard.") || !strings.Contains(err.Error(), `"50:51"`) {
				t.Fatalf("err = %v, want the ambiguous pixel size of %s refused with the table that gave it first", err, c.table)
			}
		})
	}
}

// #1139: a ratio_pixel_tiers key that only identifies old pixels (declared in
// ratio_pixel_identification_keys, #1156) must not be the name of an Offering parameter, or it would become that parameter's size
// table. Disabled Offerings count too.
// The name check runs before the ratio coverage check, so a retired table that
// does not cover the parameter's ratios still reports the name clash, not a
// coverage gap of that table.
func TestRetiredRatioPixelTierKeyIsNoOfferingParameterWhenLoading(t *testing.T) {
	t.Parallel()
	for name, partial := range map[string]bool{"retired table covers the ratios": false, "retired table misses a ratio": true} {
		t.Run(name, func(t *testing.T) {
			err := editDefaultCatalog(t, func(document map[string]any) {
				if partial {
					_, tiers := ratioTables(document)
					delete(tiers[retiredTierKey].(map[string]any)["1K"].(map[string]any), "1:1")
				}
				offerings := document["offerings"].([]any)
				for _, item := range offerings {
					offering := item.(map[string]any)
					parameters, _ := offering["parameters"].([]any)
					for _, parameter := range parameters {
						if parameter.(map[string]any)["name"] == "image_size" {
							parameter.(map[string]any)["name"] = retiredTierKey
							return
						}
					}
				}
				t.Fatal("no Offering with an image_size parameter")
			})
			if err == nil || !strings.Contains(err.Error(), retiredTierKey) || !strings.Contains(err.Error(), "只用于识别旧像素") {
				t.Fatalf("err = %v, want the parameter named like the identification-only key refused", err)
			}
		})
	}
}

func TestValidateRatioPixelTierKeys(t *testing.T) {
	artboard := CanvasArtboardSchema{
		RatioPixelTiers: map[string]map[string]map[string]CanvasPixelSize{
			"image_size":   {"1K": {"1:1": {Width: 1024, Height: 1024}}},
			retiredTierKey: {"1K": {"1:1": {Width: 1024, Height: 1024}}},
		},
		RatioPixelIdentificationKeys: []string{retiredTierKey},
	}
	parameter := func(name string) schemacontract.Offering {
		return schemacontract.Offering{Parameters: []schemacontract.Parameter{{Name: name}}}
	}
	for _, name := range []string{"image_size", "aspect_ratio", "retired_other"} {
		if err := validateRatioPixelTierKeys(parameter(name), artboard); err != nil {
			t.Fatalf("parameter %s: %v", name, err)
		}
	}
	if err := validateRatioPixelTierKeys(parameter(retiredTierKey), artboard); err == nil {
		t.Fatal("a parameter named like the identification-only key was accepted")
	}
}
