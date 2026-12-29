package catalog_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #759: the per-session bounds of the parameter store are declared by the
// Product Schema (application.chat.session_parameters), not a Go constant. A
// declared bound must be a positive integer.
func TestSessionParameterStoreBoundsAreDeclaredBySchema(t *testing.T) {
	t.Parallel()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	config := loaded.Application().Chat.SessionParameters
	if config.StoreMaxRows <= 0 || config.StoreMaxBytes <= 0 {
		t.Fatalf("default Catalog declares store_max_rows=%d store_max_bytes=%d, want both positive", config.StoreMaxRows, config.StoreMaxBytes)
	}
	for _, field := range []string{"store_max_rows", "store_max_bytes"} {
		for _, value := range []any{-1, 1.5, "192"} {
			_, err := loadMutatedCatalog(t, func(document map[string]any) {
				chat := document["application"].(map[string]any)["chat"].(map[string]any)
				chat["session_parameters"].(map[string]any)[field] = value
			})
			if err == nil {
				t.Fatalf("%s=%v loaded", field, value)
			}
		}
	}
}

// #759: whether a panel value is kept for the model's other step shapes is a
// per-parameter declaration (share_across_model_family), off by default. Only
// a parameter the person sets on an Offering of a declared model family may
// declare it; an input such as reference_views may not.
func TestShareAcrossModelFamilyIsDeclaredPerParameter(t *testing.T) {
	t.Parallel()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	shared := map[string][]string{}
	for _, offering := range loaded.List("") {
		for _, parameter := range offering.Parameters {
			if parameter.ShareAcrossModelFamily {
				shared[offering.ModelFamily] = append(shared[offering.ModelFamily], parameter.Name)
			}
		}
	}
	for family := range shared {
		sort.Strings(shared[family])
		shared[family] = dedupe(shared[family])
	}
	want := map[string]string{
		"tripo-v3.1": "auto_size,texture",
		"tripo-h3.5": "auto_size,texture",
		"tripo-p2":   "auto_size,texture",
		"meshy-7.5":  "auto_size,should_texture",
	}
	for family, names := range want {
		if got := strings.Join(shared[family], ","); got != names {
			t.Errorf("%s shares %q, want %q", family, got, names)
		}
	}
	for family := range shared {
		if _, declared := want[family]; !declared {
			t.Errorf("unexpected shared parameters in %q: %v", family, shared[family])
		}
	}
	for _, tc := range []struct{ offering, parameter string }{
		{"tripo/tripo-v3.1-multiview/image-to-3d", "reference_views"},   // an input, not a preference
		{"tripo/tripo-v3.1-full/text-to-3d", "pbr"},                     // advised: the person cannot set it
		{"tripo/tripo-v3.1-full/image-to-3d", "reference_assets"},       // an input picture
		{"openai/gpt-image-2/text-to-image", "size"},                    // no model_family
		{"tripo/tripo-v3.1-full/text-to-3d", "authorize_extra_credits"}, // the consent switch
	} {
		_, err := loadMutatedCatalog(t, func(document map[string]any) {
			for _, raw := range catalogOffering(t, document, tc.offering)["parameters"].([]any) {
				if parameter := raw.(map[string]any); parameter["name"] == tc.parameter {
					parameter["share_across_model_family"] = true
				}
			}
		})
		if err == nil {
			t.Errorf("%s %s may not declare share_across_model_family, yet the Catalog loaded", tc.offering, tc.parameter)
		}
	}
}

func dedupe(sorted []string) []string {
	out := sorted[:0]
	for i, name := range sorted {
		if i == 0 || name != sorted[i-1] {
			out = append(out, name)
		}
	}
	return out
}
