package catalog

import (
	"strings"
	"testing"
)

// #944: the v1 wire the v2 processing requests no longer accept.
// The v1 names the v2 requests no longer accept are listed as deprecated, so a
// later edit that sends one is refused by the Catalog.
func TestMeshyProcessingV1WireIsDeprecatedOnV2(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, document map[string]any)
	}{
		{"retexture text_style_prompt", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/retexture")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "legacy_prompt", "wire_name": "text_style_prompt", "label": "风格", "type": "text"})
		}},
		{"retexture image_style_url", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/retexture")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "legacy_style", "wire_name": "image_style_url", "label": "风格图", "type": "text"})
		}},
		{"retexture enable_original_uv", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/retexture")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "enable_original_uv", "label": "保留 UV", "type": "boolean"})
		}},
		{"retexture ai_model", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/retexture")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "ai_model", "label": "模型", "type": "text"})
		}},
		{"remesh resize_height", func(t *testing.T, document map[string]any) {
			offering := offeringByID(t, document, "meshy/processing/remesh")
			offering["parameters"] = append(offeringParameters(offering), map[string]any{"name": "resize_height", "label": "高度", "type": "number"})
		}},
		{"retexture model sent as the v1 ai_model", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/processing/retexture"))["model_parameter"] = "ai_model"
		}},
		// texture_model is not a model_fields entry (the generation Offerings send
		// meshy-7 there), so the retired and moving values are refused by value.
		{"retexture texture_model meshy-5", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/processing/retexture"))["model_parameter_value"] = "meshy-5"
		}},
		{"retexture texture_model latest", func(t *testing.T, document map[string]any) {
			providerOptions(offeringByID(t, document, "meshy/processing/retexture"))["model_parameter_value"] = "latest"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) { tc.change(t, document) })
			if err == nil || !strings.Contains(err.Error(), "provider_deprecations") {
				t.Fatalf("v1 wire accepted or wrong error: %v", err)
			}
		})
	}
}
