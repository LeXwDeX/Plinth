package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #626: Meshy 7.1 text/image-to-3D and t2.5 image-to-3D freeze a Meshy-native
// quote that follows the official Pricing page (https://docs.meshy.ai/en/api/pricing,
// checked 2026-11-30): text-to-3D preview 20 + refine 10, refine 8K +5, Ultra
// geometry (2k/4k) +5; image-to-3D mesh 20 (t2.5: 5), texture +10, 8K texture
// +5, Ultra +5 (7.1 only). Every part above the mesh base needs the hidden
// consent flag.
func TestMeshy626NativeQuotesFollowOfficialTable(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id         generation.OfferingID
		input      string
		base       string
		extra      string
		components []string
	}{
		{"meshy/meshy-7.1/text-to-3d", `{"prompt":"crate"}`, "30", "10", []string{"texture_8k", "ultra_geometry"}},
		{"meshy/meshy-7.1/text-to-3d", `{"prompt":"crate","geometry_resolution":"2k","texture_resolution":"4k"}`, "30", "5", []string{"ultra_geometry"}},
		{"meshy/meshy-7.1/text-to-3d", `{"prompt":"crate","geometry_resolution":"standard","texture_resolution":"2k"}`, "30", "0", nil},
		{"meshy/meshy-7.1/image-to-3d", `{"reference_assets":["asset-1"]}`, "20", "20", []string{"texture", "texture_8k", "ultra_geometry"}},
		{"meshy/meshy-7.1/image-to-3d", `{"reference_assets":["asset-1"],"geometry_resolution":"standard","texture_resolution":"2k"}`, "20", "10", []string{"texture"}},
		{"meshy/meshy-7.1/image-to-3d", `{"reference_assets":["asset-1"],"geometry_resolution":"standard","should_texture":false}`, "20", "0", nil},
		{"meshy/meshy-t2.5/image-to-3d", `{"reference_assets":["asset-1"]}`, "5", "15", []string{"texture", "texture_8k"}},
		{"meshy/meshy-t2.5/image-to-3d", `{"reference_assets":["asset-1"],"texture_resolution":"2k"}`, "5", "10", []string{"texture"}},
		{"meshy/meshy-t2.5/image-to-3d", `{"reference_assets":["asset-1"],"should_texture":false}`, "5", "0", nil},
	} {
		offering, ok := taskCatalog.Get(tc.id)
		if !ok || offering.NativePricing == nil || offering.EstimatedCredits != 0 {
			t.Fatalf("%s is not natively priced", tc.id)
		}
		quote, err := offering.DefaultNativeQuote(json.RawMessage(tc.input))
		if err != nil {
			t.Fatalf("%s %s: %v", tc.id, tc.input, err)
		}
		var ids []string
		for _, component := range quote.Components {
			ids = append(ids, component.ID)
		}
		if quote.Unit != "meshy.credit" || quote.BaseAmount != tc.base || quote.ExtraAmount != tc.extra ||
			strings.Join(ids, ",") != strings.Join(tc.components, ",") {
			t.Fatalf("%s %s quote = %+v, want base %s extra %s components %v", tc.id, tc.input, quote, tc.base, tc.extra, tc.components)
		}

		_, _, err = taskCatalog.Normalize(offering.Capability, offering.ID, json.RawMessage(tc.input))
		if tc.extra == "0" {
			if err != nil {
				t.Fatalf("%s %s without extras needs no consent: %v", tc.id, tc.input, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "额外积分") {
			t.Fatalf("%s %s without consent err = %v", tc.id, tc.input, err)
		}
		consented := strings.TrimSuffix(tc.input, "}") + `,"authorize_extra_credits":true}`
		if _, _, err := taskCatalog.Normalize(offering.Capability, offering.ID, json.RawMessage(consented)); err != nil {
			t.Fatalf("%s %s with consent: %v", tc.id, consented, err)
		}
	}
}
