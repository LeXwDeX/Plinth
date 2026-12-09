package meshy

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1017: Remesh, Convert and Retexture send a saved model as a data URI, which
// the official v2 pages say holds a GLB or glTF file. A model of another format
// is refused where the input is validated, before approval, not by the upstream
// after it.
func inlineModelRequest(t *testing.T, role, mediaType string) generation.InputValidationRequest {
	t.Helper()
	options, err := json.Marshal(wireOptions{Endpoint: "remesh", APIVersion: "v2", InlineModelInput: &inlineModelInput{MaxBytes: 70 << 20, MediaType: "model/gltf-binary"}})
	if err != nil {
		t.Fatal(err)
	}
	offering := generation.Offering{
		ProviderID: "meshy", ProviderOptions: options,
		ExecutionMessages: schema.ExecutionMessages{InputSourceMediaType: "来源文件的格式 {media_type} 不受支持。支持的格式：{formats}。"},
		Parameters: []schema.Parameter{{
			Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset, WireName: "model_url", MaxBytes: 70 << 20,
			MediaTypes: []string{"model/gltf-binary", "model/gltf+json"}, Extensions: []string{".glb", ".gltf"},
		}},
	}
	asset := generation.InputAsset{ID: "model", OwnerID: "owner", StorageKey: "key", MediaType: mediaType, Role: role, Size: 10, SHA256: strings.Repeat("a", 64)}
	return generation.InputValidationRequest{
		OwnerID: "owner", Offering: offering, Input: json.RawMessage(`{"source_asset":"model"}`),
		InputAssets: map[string][]generation.InputAsset{"source_asset": {asset}},
	}
}

func TestSavedModelSourceMustBeGLBOrGLTF(t *testing.T) {
	for _, tc := range []struct {
		name, role, mediaType string
		refused               bool
	}{
		{"a GLB a Task delivered", "model", "model/gltf-binary", false},
		{"a glTF a Task delivered", "model", "model/gltf+json", false},
		{"an FBX a Task delivered", "model", "model/fbx", true},
		{"an FBX a Meshy Task delivered, typed as binary", "model", "application/octet-stream", true},
		{"an OBJ a Task delivered", "model", "model/obj", true},
		{"an STL a Task delivered", "model", "model/stl", true},
		// A glTF file package (a glTF with its .bin and textures) is a ZIP, not a
		// standalone glTF file; the asset store refuses a standalone glTF that
		// points at another file (#1049).
		{"a glTF file package a Task delivered", "model", "application/zip", true},
		// A direct upload is bound by the upload profile where it is resolved.
		{"a direct upload", "", "application/octet-stream", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (&Adapter{}).ValidateInput(context.Background(), inlineModelRequest(t, tc.role, tc.mediaType))
			if !tc.refused {
				if err != nil {
					t.Fatalf("the source was refused: %v", err)
				}
				return
			}
			var refusal *generation.Error
			if !schemaUserFacing(err, &refusal) || refusal.Code != generation.ErrInvalidInput {
				t.Fatalf("the source was not refused as user-facing invalid input: %v", err)
			}
			for _, want := range []string{tc.mediaType, "GLB", "GLTF"} {
				if !strings.Contains(refusal.Detail, want) {
					t.Errorf("the refusal %q does not say %q", refusal.Detail, want)
				}
			}
		})
	}
}

func schemaUserFacing(err error, target **generation.Error) bool {
	refusal := generation.UserFacingError(err)
	*target = refusal
	return refusal != nil
}
