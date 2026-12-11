package modelsource_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/assets/modelsource"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func policy() modelinput.Policy {
	return modelinput.Policy{ProfileID: modelinput.ProfileID, Revision: modelinput.ProfileRevision, Limits: modelinput.Limits{MaxBytes: 10 << 20, MaxJSONBytes: 2 << 20, MaxDepth: 64, MaxElements: 250000, MaxVertices: 500000, MaxTriangles: 500000, MaxNodes: 10000, MaxWork: 64 << 20, MaxImagePixels: 16777216, MaxTotalImagePixels: 33554432}}
}
func fixture(t *testing.T) (*inputassets.Service, *modelsource.Service) {
	t.Helper()
	dir := t.TempDir()
	repo, err := sqlitetest.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	blobs, err := local.New(filepath.Join(dir, "storage"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	native, err := inputassets.New(repo, blobs)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := modelsource.New(native, policy())
	if err != nil {
		t.Fatal(err)
	}
	return native, wrapped
}
func upload(t *testing.T, native *inputassets.Service, body []byte) generation.InputAsset {
	t.Helper()
	asset, err := native.UploadAsset(context.Background(), "owner", generation.InputAssetUpload{Body: bytes.NewReader(body), OriginalFilename: "mesh.glb", AssetType: "model", MediaType: "model/gltf-binary", MaxBytes: 10 << 20})
	if err != nil {
		t.Fatal(err)
	}
	return asset
}
func offering(requireTextures bool) generation.Offering {
	return generation.Offering{Parameters: []generation.Parameter{{Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset, UploadedModel: &schema.UploadedModel{ProfileID: modelinput.ProfileID, RequireTextures: requireTextures}}}}
}
func values(asset generation.InputAsset) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"source_asset": string(asset.ID)})
	return raw
}
func TestResolveUploadedModelsChecksActualBytes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     []byte
		textures bool
		code     schema.ErrorCode
	}{
		{"static geometry", modelinputtest.Triangle(modelinputtest.Options{}), false, ""},
		{"textured geometry", modelinputtest.Triangle(modelinputtest.Options{Textured: true}), true, ""},
		{"malformed bytes", []byte("not a GLB"), false, "invalid_model_input"},
		{"missing texture", modelinputtest.Triangle(modelinputtest.Options{}), true, "unsupported_model_input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			native, wrapped := fixture(t)
			asset := upload(t, native, tc.body)
			result, err := wrapped.Resolve(context.Background(), "owner", offering(tc.textures), values(asset))
			if tc.code != "" {
				var domain *generation.Error
				if !errors.As(err, &domain) || domain.Code != tc.code {
					t.Fatalf("want %s, got %v (assets=%v)", tc.code, err, result)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result["source_asset"][0].ID != asset.ID || result["source_asset"][0].SHA256 != asset.SHA256 {
				t.Fatal("original upload identity changed")
			}
		})
	}
}
func TestResolveRequiresAnUploadedModelRoute(t *testing.T) {
	native, wrapped := fixture(t)
	asset := upload(t, native, modelinputtest.Triangle(modelinputtest.Options{}))
	route := offering(false)
	route.Parameters[0].UploadedModel = nil
	_, err := wrapped.Resolve(context.Background(), "owner", route, values(asset))
	var domain *generation.Error
	if !errors.As(err, &domain) || domain.Code != "unsupported_model_input" {
		t.Fatalf("undeclared uploaded route accepted: %v", err)
	}
}

// --- import-source (#949) ---

func importOffering() generation.Offering {
	return generation.Offering{Capability: generation.ModelImport, Parameters: []generation.Parameter{{
		Name: "import_source", Type: "asset", Required: true, Semantic: schema.SemanticImportSource,
		ImportSource: &schema.ImportSource{AssetType: schema.ImportSourceAssetType},
		MediaTypes:   []string{"model/gltf-binary"}, Extensions: []string{".glb"}, MaxBytes: 100 << 20,
	}}}
}
func importValues(asset generation.InputAsset) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"import_source": string(asset.ID)})
	return raw
}
func uploadAs(t *testing.T, native *inputassets.Service, body []byte, assetType, name, media string) generation.InputAsset {
	t.Helper()
	asset, err := native.UploadAsset(context.Background(), "owner", generation.InputAssetUpload{Body: bytes.NewReader(body), OriginalFilename: name, AssetType: assetType, MediaType: media, MaxBytes: 100 << 20})
	if err != nil {
		t.Fatal(err)
	}
	return asset
}

func TestResolveImportSourceTakesOnlyTheOwnersImportUpload(t *testing.T) {
	native, wrapped := fixture(t)
	good := modelinputtest.Triangle(modelinputtest.Options{Indexed: true})
	// An import upload is not judged as a GLB on resolve: skins and animation
	// would fail static-glb-v1, and that verdict belongs to the import Task.
	document, binary := modelinputtest.Document(modelinputtest.Options{})
	document["animations"] = []any{map[string]any{}}
	animated := modelinputtest.GLB(document, binary)
	for name, body := range map[string][]byte{"static": good, "animated": animated} {
		asset := uploadAs(t, native, body, schema.ImportSourceAssetType, "mine.glb", "model/gltf-binary")
		result, err := wrapped.Resolve(context.Background(), "owner", importOffering(), importValues(asset))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := result["import_source"]; len(got) != 1 || got[0].ID != asset.ID || got[0].SHA256 != asset.SHA256 || got[0].AssetType != schema.ImportSourceAssetType {
			t.Fatalf("%s: upload identity changed: %#v", name, got)
		}
	}
	refuse := func(name string, asset generation.InputAsset, owner generation.OwnerID, want schema.ErrorCode) {
		t.Helper()
		_, err := wrapped.Resolve(context.Background(), owner, importOffering(), importValues(asset))
		var domain *generation.Error
		if !errors.As(err, &domain) || domain.Code != want {
			t.Errorf("%s: want %s, got %v", name, want, err)
		}
	}
	plain := upload(t, native, good) // asset type "model"
	refuse("plain model upload", plain, "owner", "unsupported_model_input")
	other := uploadAs(t, native, good, "image", "mine.glb", "model/gltf-binary")
	refuse("other asset type", other, "owner", "unsupported_model_input")
	mine := uploadAs(t, native, good, schema.ImportSourceAssetType, "mine.glb", "model/gltf-binary")
	// Someone else's import upload reads as missing: no existence oracle.
	if _, err := wrapped.Resolve(context.Background(), "foreign", importOffering(), importValues(mine)); err == nil {
		t.Error("foreign owner resolved another person's import upload")
	}
	// The bytes must be a GLB whatever the name or declared type says.
	fake := uploadAs(t, native, []byte("\x89PNG\r\n\x1a\n not a glb at all, just filler bytes"), schema.ImportSourceAssetType, "mine.glb", "model/gltf-binary")
	refuse("png bytes named glb", fake, "owner", "invalid_model_input")
	refuse("unknown id", generation.InputAsset{ID: "missing"}, "owner", "invalid_input")
}

// A saved Task model has the same file name, media type and bytes shape as an
// import upload, so the type of the stored row is what keeps it out.
func TestResolveImportSourceNeverTakesATaskOutput(t *testing.T) {
	native, wrapped := fixture(t)
	taskOutput := generation.InputAsset{ID: "task-output", OwnerID: "owner", Role: "model", TaskID: "task-1", MediaType: "model/gltf-binary", OriginalFilename: "model.glb", Size: 10}
	repo := stubOutputs{InputAssetResolver: native, outputs: map[generation.AssetID]generation.InputAsset{"task-output": taskOutput}}
	service, err := modelsource.New(repo, policy())
	if err != nil {
		t.Fatal(err)
	}
	_ = wrapped
	_, err = service.Resolve(context.Background(), "owner", importOffering(), importValues(taskOutput))
	var domain *generation.Error
	if !errors.As(err, &domain) || domain.Code != "unsupported_model_input" {
		t.Fatalf("a Task output reached an import parameter: %v", err)
	}
}

// stubOutputs adds a Task output to what Resolve projects, as LoadInputAssets
// does in production, without making it a native upload.
type stubOutputs struct {
	generation.InputAssetResolver
	outputs map[generation.AssetID]generation.InputAsset
}

func (s stubOutputs) Resolve(ctx context.Context, owner generation.OwnerID, offering generation.Offering, input json.RawMessage) (map[string][]generation.InputAsset, error) {
	var values map[string]string
	_ = json.Unmarshal(input, &values)
	result := map[string][]generation.InputAsset{}
	for name, id := range values {
		if asset, ok := s.outputs[generation.AssetID(id)]; ok {
			result[name] = []generation.InputAsset{asset}
		}
	}
	return result, nil
}
func (s stubOutputs) OpenOwnedUpload(ctx context.Context, owner generation.OwnerID, id generation.AssetID) (generation.InputAsset, io.ReadCloser, error) {
	return generation.InputAsset{}, nil, &generation.Error{Code: generation.ErrNotFound}
}

func TestImportSourceNeverSatisfiesAModelSourceParameterOrPreview(t *testing.T) {
	native, wrapped := fixture(t)
	good := modelinputtest.Triangle(modelinputtest.Options{Indexed: true})
	asset := uploadAs(t, native, good, schema.ImportSourceAssetType, "mine.glb", "model/gltf-binary")
	// Even a static GLB that would pass static-glb-v1 is not a validated model
	// upload: a downstream source parameter must be given a plain upload.
	_, err := wrapped.Resolve(context.Background(), "owner", offering(false), values(asset))
	var domain *generation.Error
	if !errors.As(err, &domain) || domain.Code != "unsupported_model_input" {
		t.Fatalf("import-source accepted by a source-asset parameter: %v", err)
	}
	// Refused in words that say what the file is and what to use instead, not
	// with the generic format text (#1077): the reason is a Schema message key.
	if !domain.UserFacing || domain.DetailKey != "error.import_source_not_input" {
		t.Fatalf("refusal is not the import-source reason: %+v", domain)
	}
	param := offering(false).Parameters[0]
	if _, _, err := wrapped.InspectForParameter(context.Background(), "owner", asset.ID, param); err == nil {
		t.Fatal("import-source selectable as a harness model source")
	}
	if _, _, err := wrapped.Inspect(context.Background(), "owner", asset.ID); err == nil {
		t.Fatal("import-source inspectable as an uploaded model")
	}
	if _, body, err := wrapped.OpenPreview(context.Background(), "owner", asset.ID); err == nil {
		_ = body.Close()
		t.Fatal("import-source previewed through the GLB preview route")
	}
}

func TestImportUploadValidatorSkipsGLBValidationAndChecksTheSignatureOnly(t *testing.T) {
	validator := modelsource.WithImportUploads(modelsource.UploadValidator(policy(), "model", []string{".glb"}, []string{"model/gltf-binary"}))
	dir := t.TempDir()
	write := func(body []byte) *os.File {
		path := filepath.Join(dir, "f")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { file.Close() })
		return file
	}
	document, binary := modelinputtest.Document(modelinputtest.Options{})
	document["animations"] = []any{map[string]any{}}
	animated := modelinputtest.GLB(document, binary)
	upload := func(assetType, name string) generation.InputAssetUpload {
		return generation.InputAssetUpload{AssetType: assetType, OriginalFilename: name, MediaType: "model/gltf-binary"}
	}
	// import-source: an animated GLB is accepted (its Task decides), PNG bytes and unknown formats are not.
	if err := validator(context.Background(), write(animated), upload(schema.ImportSourceAssetType, "a.glb")); err != nil {
		t.Fatalf("import upload judged as static GLB: %v", err)
	}
	for name, body := range map[string][]byte{"png": []byte("\x89PNG\r\n\x1a\n0000000000"), "tiny": []byte("glTF")} {
		err := validator(context.Background(), write(body), upload(schema.ImportSourceAssetType, "a.glb"))
		var domain *generation.Error
		if !errors.As(err, &domain) || domain.Code != generation.ErrInvalidModelInput || domain.Detail == "" {
			t.Errorf("%s: want a described invalid_model_input, got %v", name, err)
		}
	}
	for _, name := range []string{"a.usdz", "a.3mf", "a"} {
		err := validator(context.Background(), write(animated), upload(schema.ImportSourceAssetType, name))
		var domain *generation.Error
		if !errors.As(err, &domain) || domain.Code != generation.ErrUnsupportedModelInput || domain.DetailKey != "failure.reason.import_unsupported_format" {
			t.Errorf("%s: unregistered format accepted: %v", name, err)
		}
	}
	// Registered formats are judged by their own signature: GLB bytes named .obj are not an OBJ.
	err := validator(context.Background(), write(animated), upload(schema.ImportSourceAssetType, "a.obj"))
	var domain *generation.Error
	if !errors.As(err, &domain) || domain.Code != generation.ErrInvalidModelInput || domain.DetailKey != "failure.reason.import_format_mismatch" ||
		len(domain.DetailValues) != 2 || domain.DetailValues[1] != "OBJ" {
		t.Errorf("GLB bytes accepted as OBJ: %v", err)
	}
	for name, body := range map[string][]byte{
		"a.obj": []byte("# cube\nv 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"),
		"a.ply": []byte("ply\nformat ascii 1.0\nend_header\n"),
		"a.stl": []byte("solid x\nendsolid x\n"),
		"a.fbx": append([]byte("Kaydara FBX Binary  \x00\x1a\x00\xe8\x1c\x00\x00"), make([]byte, 30)...),
	} {
		if err := validator(context.Background(), write(body), upload(schema.ImportSourceAssetType, name)); err != nil {
			t.Errorf("%s: a plain signature was refused: %v", name, err)
		}
	}
	// Any other upload keeps the ordinary model rule: an animated GLB is refused.
	if err := validator(context.Background(), write(animated), upload("model", "a.glb")); err == nil {
		t.Error("plain model upload escaped static-glb-v1 validation")
	}
}
