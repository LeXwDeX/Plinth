package localmodel_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/localmodel"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
)

// #956 through the real kernel, SQLite and CAS on the default Schema: an FBX
// uploaded for import becomes a SUCCEEDED free Task whose stored result is a
// static GLB that passes static-glb-v1, and the Schema words every refusal.

// glbDocument reads the JSON chunk of a GLB the importer wrote.
func glbDocument(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	if len(raw) < 20 {
		t.Fatal("not a GLB")
	}
	length := int(binary.LittleEndian.Uint32(raw[12:]))
	var document map[string]any
	if err := json.Unmarshal(raw[20:20+length], &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func (s importStack) storedBody(t *testing.T, task generation.Task) []byte {
	t.Helper()
	if len(task.Assets) != 1 {
		t.Fatalf("%d result assets", len(task.Assets))
	}
	body, err := s.blobs.Open(context.Background(), task.Assets[0])
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	stored, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func TestImportFBXThroughTheKernelProducesAStaticModelAndWordsEveryRefusal(t *testing.T) {
	stack := newImportStack(t)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := uploadPolicyFrom(t, product)

	succeeds := map[string]struct {
		raw     []byte
		notices []string
	}{
		"binary with skeleton, animation and an embedded texture": {fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, Texture: true, ZUp: true, UnitCM: 1}), []string{"import_ignored_motion"}},
		"ascii with skeleton and animation":                       {fbxfixture.ASCII(fbxfixture.SceneOpts{Skin: true, ZUp: true}), []string{"import_ignored_motion"}},
		"binary without animation":                                {fbxfixture.Binary(fbxfixture.SceneOpts{}), nil},
		"external texture is not followed":                        {fbxfixture.Binary(fbxfixture.SceneOpts{External: true}), []string{"import_external_ignored"}},
	}
	i := 0
	for name, tc := range succeeds {
		i++
		upload := stack.uploadAs(t, "mine.fbx", "model/fbx", tc.raw)
		accepted, err := stack.submit(t, upload.ID, "import-fbx-"+string(rune('a'+i)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		task := stack.settle(t, accepted.TaskID)
		if task.State != generation.TaskSucceeded || len(task.Assets) != 1 {
			t.Fatalf("%s: %s assets=%d failure=%+v", name, task.State, len(task.Assets), task.Failure)
		}
		var codes []string
		for _, notice := range task.Notices {
			codes = append(codes, notice.Code)
		}
		if len(codes) != len(tc.notices) || (len(codes) == 1 && codes[0] != tc.notices[0]) {
			t.Fatalf("%s: notices %v, want %v", name, codes, tc.notices)
		}
		if task.Assets[0].Role != "model" || task.Assets[0].MediaType != "model/gltf-binary" {
			t.Fatalf("%s: result %+v", name, task.Assets[0])
		}
		stored := stack.storedBody(t, task)
		if _, err := modelinput.ValidateGLBBytes(context.Background(), stored, policy); err != nil {
			t.Fatalf("%s: the stored result fails static-glb-v1: %v", name, err)
		}
		document := glbDocument(t, stored)
		for _, key := range []string{"skins", "animations", "cameras"} {
			if _, present := document[key]; present {
				t.Errorf("%s: the stored result has %q", name, key)
			}
		}
		if nodes := document["nodes"].([]any); len(nodes) != 1 {
			t.Errorf("%s: %d nodes, only the static mesh may remain", name, len(nodes))
		}
	}

	refused := map[string]struct {
		raw    []byte
		reason string
	}{
		"damaged":                   {append([]byte("Kaydara FBX Binary  \x00\x1a\x00\xe8\x1c\x00\x00"), bytes.Repeat([]byte{0xA5}, 400)...), "failure.reason.import_corrupt"},
		"a version from the future": {fbxfixture.WriteBinary(fbxfixture.BuildScene(fbxfixture.SceneOpts{Binary: true}), 9000), "failure.reason.import_fbx_version"},
	}
	for name, tc := range refused {
		i++
		upload := stack.uploadAs(t, "broken.fbx", "model/fbx", tc.raw)
		accepted, err := stack.submit(t, upload.ID, "import-fbx-"+string(rune('a'+i)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		task := stack.settle(t, accepted.TaskID)
		if task.State != generation.TaskFailed || task.Failure == nil || task.Failure.Reason != tc.reason || task.Failure.SafeDetail == "" || len(task.Assets) != 0 {
			t.Fatalf("%s: %s %+v", name, task.State, task.Failure)
		}
	}
}

// Start stores the stripped static model and says what was ignored, with the
// Offering's own frozen Schema limits (the memory ceiling included).
func TestImportFBXStartStoresTheStaticModelAndSaysWhatWasIgnored(t *testing.T) {
	offering := importOffering(t)
	raw := fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, Texture: true, ZUp: true})
	asset := importUpload(raw)
	asset.OriginalFilename, asset.MediaType = "figure.fbx", "model/fbx"
	store := &capturingStore{}
	port, _ := localmodel.New(localmodel.Config{Inputs: &inputMemory{body: bytes.Clone(raw)}, Assets: store})
	observation, err := port.Start(context.Background(), importRequest(offering, asset))
	if err != nil {
		t.Fatal(err)
	}
	if len(store.writes) != 1 || bytes.Equal(store.bodies[0], raw) || store.writes[0].MediaType != "model/gltf-binary" {
		t.Fatal("the converted GLB must be stored, not the uploaded FBX")
	}
	if len(observation.Notices) != 1 || observation.Notices[0].Code != "import_ignored_motion" {
		t.Fatalf("notices = %+v", observation.Notices)
	}
}

// The ceiling is the frozen Offering's: a declared 128 MiB sandbox refuses a
// file that inflates past it, as a limit the Schema words, and a declaration
// without one is not an Offering the adapter will run.
func TestImportFBXMemoryCeilingComesFromTheFrozenOffering(t *testing.T) {
	zeros := make([]float64, 1<<25) // 256 MiB when inflated
	vertices := fbxfixture.N("Vertices", zeros)
	vertices.Deflate = true
	geometry := fbxfixture.N("Geometry", int64(1001), "G\x00\x01Geometry", "Mesh").Add(vertices, fbxfixture.N("PolygonVertexIndex", []int32{0, 1, -3}))
	raw := fbxfixture.WriteBinary([]*fbxfixture.Node{
		fbxfixture.N("Objects").Add(geometry, fbxfixture.N("Model", int64(2), "M\x00\x01Model", "Mesh")),
		fbxfixture.N("Connections").Add(fbxfixture.N("C", "OO", int64(1001), int64(2)), fbxfixture.N("C", "OO", int64(2), int64(0)))}, 7400)
	narrow := importOffering(t)
	setImportLimit(&narrow, func(x *schema.ModelConversionOptions) { x.MaxFBXMemoryPages = 2048 })
	if err := localmodel.ValidateOffering(narrow); err != nil {
		t.Fatal(err)
	}
	asset := importUpload(raw)
	asset.OriginalFilename, asset.MediaType = "bomb.fbx", "model/fbx"
	port, _ := localmodel.New(localmodel.Config{Inputs: &inputMemory{body: bytes.Clone(raw)}, Assets: &capturingStore{}})
	_, err := port.Start(context.Background(), importRequest(narrow, asset))
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Reason != "failure.reason.import_limit_work" {
		t.Fatalf("a 128 MiB sandbox: %v", err)
	}
	undeclared := importOffering(t)
	setImportLimit(&undeclared, func(x *schema.ModelConversionOptions) { x.MaxFBXMemoryPages = 0 })
	if err := localmodel.ValidateOffering(undeclared); err == nil {
		t.Fatal("an import Offering without an FBX memory ceiling was accepted")
	}
}
