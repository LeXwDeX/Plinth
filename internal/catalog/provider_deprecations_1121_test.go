package catalog

import (
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #1121: Google's native generateContent carries the model only in the endpoint
// path (v1beta/models/<model>:generateContent), never in a request body field,
// so the deprecation guard must read the path as well.

const nativeGeminiEndpoint = "v1beta/models/gemini-nano-banana-3:generateContent"

// addGeminiDeprecation registers one more deprecated model on the Catalog's
// existing gemini entry (model_fields lists model, which no native Offering
// sends in a body field; the path alone carries it).
func addGeminiDeprecation(document map[string]any, model map[string]any) {
	for _, raw := range document["application"].(map[string]any)["provider_deprecations"].([]any) {
		if entry := raw.(map[string]any); entry["provider_id"] == "gemini" {
			entry["models"] = append(entry["models"].([]any), model)
			return
		}
	}
	panic("gemini provider_deprecations entry missing")
}

func TestProviderDeprecationsReadTheModelFromTheEndpointPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		model   map[string]any
		wantErr bool
	}{
		{"deprecated model in the endpoint path", map[string]any{"value": "gemini-nano-banana-3", "reason": "test"}, true},
		{"endpoint scope names the native endpoint", map[string]any{"value": "gemini-nano-banana-3", "endpoints": []any{nativeGeminiEndpoint}, "reason": "test"}, true},
		{"endpoint scope names another endpoint", map[string]any{"value": "gemini-nano-banana-3", "endpoints": []any{"v1beta/models/other:generateContent"}, "reason": "test"}, false},
		{"another model is not sent", map[string]any{"value": "gemini-nano-banana-2", "reason": "test"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) { addGeminiDeprecation(document, tc.model) })
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("catalog rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "provider_deprecations") || !strings.Contains(err.Error(), "gemini-nano-banana-3") {
				t.Fatalf("deprecated path model accepted or wrong error: %v", err)
			}
		})
	}
}

func TestCollectOfferingWireModelsFromEndpointPath(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		want     []string
	}{
		{"v1beta/models/gemini-nano-banana-3:generateContent", []string{"gemini-nano-banana-3"}},
		{"/v1/publishers/google/models/imagen-4.0:predict?alt=sse", []string{"imagen-4.0"}},
		// Path segments named models that carry no model: Tripo/Meshy style
		// operations, and a path without the :method suffix.
		{"models/convert", nil},
		{"models/texture", nil},
		{"v1/models/some-model", nil},
		{"images/generations", nil},
		{"", nil},
	} {
		offering := schemacontract.Offering{ProviderOptions: []byte(`{"endpoint":"` + tc.endpoint + `"}`)}
		wire, err := collectOfferingWire(offering, []string{"model"})
		if err != nil {
			t.Fatal(err)
		}
		if len(wire.models) != len(tc.want) {
			t.Fatalf("%q: models = %v, want %v", tc.endpoint, wire.models, tc.want)
		}
		for _, model := range tc.want {
			if _, ok := wire.models[model]; !ok {
				t.Fatalf("%q: models = %v, want %v", tc.endpoint, wire.models, tc.want)
			}
		}
	}
}
