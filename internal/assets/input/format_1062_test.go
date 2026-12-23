package input_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// saved1062 answers every read with one stored asset.
type saved1062 struct{ asset generation.InputAsset }

func (saved1062) CreateInputAsset(context.Context, generation.InputAsset) error { return nil }

func (saved saved1062) GetInputAsset(context.Context, generation.AssetID) (generation.InputAsset, error) {
	return saved.asset, nil
}

func (saved saved1062) LoadInputAssets(_ context.Context, _ generation.OwnerID, ids []generation.AssetID) (map[generation.AssetID]generation.InputAsset, error) {
	return map[generation.AssetID]generation.InputAsset{ids[0]: saved.asset}, nil
}

func resolve1062(t *testing.T, parameter generation.Parameter, messages schema.ExecutionMessages, asset generation.InputAsset, content string) (generation.InputAsset, error) {
	t.Helper()
	store, err := local.New(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	blob, err := store.PutBlob(context.Background(), strings.NewReader(content), "application/octet-stream", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	asset.ID, asset.OwnerID, asset.StorageKey, asset.Size = "asset-1", "owner-a", blob.StorageKey, blob.Size
	service, err := inputassets.New(saved1062{asset}, store)
	if err != nil {
		t.Fatal(err)
	}
	var value any = "asset-1"
	if parameter.Type == "asset-array" {
		value = []string{"asset-1"}
	}
	input, err := json.Marshal(map[string]any{parameter.Name: value})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := service.Resolve(context.Background(), "owner-a",
		generation.Offering{Parameters: []generation.Parameter{parameter}, ExecutionMessages: messages}, input)
	if err != nil {
		return generation.InputAsset{}, err
	}
	return resolved[parameter.Name][0], nil
}

// #1062: naming an asset of an unsupported type is refused in the Schema's
// words, with the formats the parameter takes, for every Offering of the
// default Catalog that declares media types.
func TestEveryDeclaredMediaTypeRefusalNamesTheFormats1062(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, offering := range loaded.List("") {
		for _, parameter := range offering.Parameters {
			if len(parameter.MediaTypes) == 0 || (parameter.Type != "asset" && parameter.Type != "asset-array") {
				continue
			}
			checked++
			t.Run(string(offering.ID)+"/"+parameter.Name, func(t *testing.T) {
				_, err := resolve1062(t, parameter, offering.ExecutionMessages,
					generation.InputAsset{MediaType: "text/x-unsupported", Role: "model"}, "content")
				refusal := generation.UserFacingError(err)
				if refusal == nil || refusal.Code != generation.ErrInvalidInput {
					t.Fatalf("not refused in the Schema's words: %v", err)
				}
				formats := parameter.FormatNames()
				if formats == "" || !strings.Contains(refusal.Detail, formats) || !strings.Contains(refusal.Detail, "text/x-unsupported") {
					t.Fatalf("the refusal %q does not name %q", refusal.Detail, formats)
				}
				if model := strings.Contains(refusal.Detail, "导入模型"); model != (parameter.Semantic == schema.SemanticSourceAsset) {
					t.Fatalf("the refusal %q, want the model text = %v", refusal.Detail, !model)
				}
			})
		}
	}
	if checked < 35 {
		t.Fatalf("only %d parameters declare media types", checked)
	}
}

func TestExtensionRefusalAndCatalogWithoutText1062(t *testing.T) {
	parameter := generation.Parameter{Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset,
		MediaTypes: []string{"application/octet-stream"}, Extensions: []string{".glb"}}
	asset := generation.InputAsset{MediaType: "application/octet-stream", OriginalFilename: "hero.FBX"}
	_, err := resolve1062(t, parameter, schema.ExecutionMessages{InputSourceMediaType: "{media_type}|{formats}"}, asset, "fbx")
	if refusal := generation.UserFacingError(err); refusal == nil || refusal.Detail != ".fbx|GLB" {
		t.Fatalf("extension refusal = %v", err)
	}
	_, err = resolve1062(t, parameter, schema.ExecutionMessages{}, asset, "fbx")
	if !generation.IsCode(err, generation.ErrInvalidInput) || generation.UserFacingError(err) != nil {
		t.Fatalf("refusal without Schema text = %v", err)
	}
}

// A model an old Task saved without a type is accepted as the source binding
// accepts it, and a GLB is recognised by its bytes; an upload or a picture
// without a type stays refused, because the type is sent with the file.
func TestSavedModelWithoutATypeResolves1062(t *testing.T) {
	parameter := generation.Parameter{Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset,
		MediaTypes: []string{"model/gltf-binary"}, Extensions: []string{".glb"}}
	messages := schema.ExecutionMessages{InputSourceMediaType: "{media_type}|{formats}"}
	for _, test := range []struct{ name, role, content, want string }{
		{"a GLB", "model", "glTF\x02\x00\x00\x00", "model/gltf-binary"},
		{"another file", "model", "Kaydara", ""},
		{"a file shorter than the header", "model", "gl", ""},
	} {
		asset, err := resolve1062(t, parameter, messages, generation.InputAsset{Role: test.role}, test.content)
		if err != nil || asset.MediaType != test.want {
			t.Fatalf("%s: type %q err %v, want %q", test.name, asset.MediaType, err, test.want)
		}
	}
	if _, err := resolve1062(t, parameter, messages, generation.InputAsset{}, "glTF\x02\x00\x00\x00"); generation.UserFacingError(err) == nil {
		t.Fatalf("an upload without a type: %v", err)
	}
	picture := generation.Parameter{Name: "image", Type: "asset", Semantic: schema.SemanticReferenceImage,
		MediaTypes: []string{"image/png"}, Extensions: []string{".png"}}
	for _, content := range []string{"glTF\x02\x00\x00\x00", "Kaydara"} {
		if _, err := resolve1062(t, picture, messages, generation.InputAsset{Role: "model"}, content); generation.UserFacingError(err) == nil {
			t.Fatalf("a model without a type as a picture (%q): %v", content, err)
		}
	}
}
