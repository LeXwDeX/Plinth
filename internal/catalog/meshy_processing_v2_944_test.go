package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #944: the five Meshy processing Offerings that moved to the v2 task routes
// (OpenAPI v2, read 2026-12-09). Each must create on /openapi/v2/<endpoint>, be
// read on /openapi/v2/tasks/{id}, check the response type and take its results
// from output.*; the Retexture wire follows the v2 request.
func TestMeshyProcessingOfferingsUseTheV2TaskRoutes(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, endpoint string
		results      []string
	}{
		{"meshy/processing/retexture", "retexture", []string{"output.model_urls", "output.texture_urls", "output.thumbnail_url"}},
		{"meshy/processing/remesh", "remesh", []string{"output.model_urls", "output.texture_urls", "output.thumbnail_url"}},
		{"meshy/processing/convert", "convert", []string{"output.model_urls"}},
		{"meshy/processing/resize", "resize", []string{"output.model_urls.glb"}},
		{"meshy/processing/uv-unwrap", "uv-unwrap", []string{"output.model_urls.glb", "output.thumbnail_url"}},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			offering := meshy329Offering(t, product, generation.OfferingID(tc.id))
			// Retexture's revision moved with its native price (#1025).
			// Remesh, Convert and Retexture moved again with their GLB/glTF source (#1017).
			wantRevision := "2026-12-09.944.1"
			if tc.endpoint == "retexture" || tc.endpoint == "remesh" || tc.endpoint == "convert" {
				wantRevision = "2026-12-09.1017.1"
			}
			// Convert moved once more with its native price (#1081).
			if tc.endpoint == "convert" {
				wantRevision = "2026-12-23.1081.1"
			}
			if offering.Revision != wantRevision {
				t.Fatalf("revision = %s", offering.Revision)
			}
			var options struct {
				APIVersion   string `json:"api_version"`
				TaskEndpoint string `json:"task_endpoint"`
				TaskType     string `json:"task_type"`
				Inline       struct {
					MediaType string `json:"media_type"`
				} `json:"inline_model_input"`
				ResultAssets []struct {
					Path string `json:"path"`
				} `json:"result_assets"`
			}
			var raw map[string]any
			if err := json.Unmarshal(offering.ProviderOptions, &raw); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			if raw["endpoint"] != tc.endpoint || options.APIVersion != "v2" || options.TaskEndpoint != "tasks" || options.TaskType != tc.endpoint {
				t.Fatalf("provider_options = %v", raw)
			}
			// A GLB goes in as the official data URI (data:model/gltf-binary;base64,...).
			if options.Inline.MediaType != "model/gltf-binary" {
				t.Fatalf("inline media type = %q", options.Inline.MediaType)
			}
			var paths []string
			for _, asset := range options.ResultAssets {
				paths = append(paths, asset.Path)
			}
			if strings.Join(paths, ",") != strings.Join(tc.results, ",") {
				t.Fatalf("result paths = %v, want %v", paths, tc.results)
			}
		})
	}
}

// Retexture's v2 request renames the model, prompt and style fields; the
// internal parameter names stay (the legacy HTTP mapping depends on them).
func TestMeshyRetextureV2WireNames(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	retexture := meshy329Offering(t, product, "meshy/processing/retexture")
	for name, wire := range map[string]string{"prompt": "texture_prompt", "style_asset": "texture_image_url"} {
		parameter, ok := meshy329Parameter(retexture, name)
		if !ok || parameter.WireName != wire {
			t.Errorf("%s wire = %q (found %v), want %s", name, parameter.WireName, ok, wire)
		}
	}
	options := meshy329Options(t, retexture)
	if options["model_parameter"] != "texture_model" || options["model_parameter_value"] != "meshy-7" {
		t.Fatalf("retexture model = %v / %v", options["model_parameter"], options["model_parameter_value"])
	}
}
