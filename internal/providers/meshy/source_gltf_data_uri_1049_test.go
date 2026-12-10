package meshy_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
)

// #1049: a saved model goes out as a data URI named by its own type. A GLB keeps
// the official data:model/gltf-binary token; a self-contained glTF file (the
// asset store refuses a standalone glTF that points at another file) is not
// labelled as a GLB. Each case sends the same asset bytes under a different
// recorded media type.
func TestInlineSourceModelDataURINamesTheAssetType(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		capability generation.Capability
		offering   string
		path       string
		input      string
	}{
		{generation.Remesh, "meshy/processing/remesh", "/openapi/v2/remesh", `{"source_asset":"asset-model"}`},
		{generation.FormatConversion, "meshy/processing/convert", "/openapi/v2/convert", `{"source_asset":"asset-model"}`},
		{generation.Retexture, "meshy/processing/retexture", "/openapi/v2/retexture", `{"source_asset":"asset-model","prompt":"worn leather","authorize_extra_credits":true}`},
	} {
		for _, kind := range []struct{ mediaType, wantToken string }{
			{"model/gltf-binary", "model/gltf-binary"},
			{"model/gltf+json", "model/gltf+json"},
		} {
			t.Run(tc.offering+" "+kind.mediaType, func(t *testing.T) {
				content := []byte(`{"asset":{"version":"2.0"}}`)
				offering, input, err := c.Normalize(tc.capability, generation.OfferingID(tc.offering), json.RawMessage(tc.input))
				if err != nil {
					t.Fatal(err)
				}
				upstream := newProcessing944(t)
				adapter := newMeshyAdapter(t, meshy.Config{
					BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(),
					InputAssets: memoryInputAssets{content: content},
				})
				assets := remeshInlineAssets()
				assets["source_asset"][0].MediaType = kind.mediaType
				if _, err := adapter.Start(context.Background(), generation.StartRequest{Offering: offering, Input: input, InputAssets: assets}); err != nil {
					t.Fatal(err)
				}
				bodies := upstream.posts("/meshy" + tc.path)
				if len(bodies) != 1 {
					t.Fatalf("create bodies on %s = %v", tc.path, bodies)
				}
				got, _ := bodies[0]["model_url"].(string)
				want := "data:" + kind.wantToken + ";base64," + base64.StdEncoding.EncodeToString(content)
				if got != want {
					t.Fatalf("model_url = %q, want %q", got, want)
				}
			})
		}
	}
}

// #1049: the official Rigging page takes a GLB file only (a URL ending in .glb
// or a data URI of a GLB, "Only .glb is supported"). A saved model in another
// format, or a glTF file, is refused before approval rather than by the
// upstream after it.
func TestRiggingSourceModelMustBeGLB(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, input, err := c.Normalize(generation.Rigging, "meshy/processing/rigging", json.RawMessage(`{"source_asset":"asset-model"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mediaType string
		refused   bool
	}{
		{"model/gltf-binary", false},
		{"model/fbx", true},
		{"model/obj", true},
		{"model/gltf+json", true},
		{"application/zip", true},
	} {
		t.Run(tc.mediaType, func(t *testing.T) {
			adapter := newMeshyAdapter(t, meshy.Config{BaseURL: "http://127.0.0.1:1", APIKey: "test", InputAssets: memoryInputAssets{content: []byte("x")}})
			assets := remeshInlineAssets()
			assets["source_asset"][0].MediaType = tc.mediaType
			assets["source_asset"][0].Role = "model"
			err := adapter.ValidateInput(context.Background(), generation.InputValidationRequest{
				OwnerID: "owner-a", Offering: offering, Input: input, InputAssets: assets,
			})
			if tc.refused != (err != nil) {
				t.Fatalf("%s: refused = %v, error = %v", tc.mediaType, err != nil, err)
			}
			if tc.refused {
				refusal := generation.UserFacingError(err)
				if refusal == nil || !strings.Contains(refusal.Detail, "GLB") {
					t.Fatalf("the refusal does not name the accepted format: %v", err)
				}
			}
		})
	}
}
