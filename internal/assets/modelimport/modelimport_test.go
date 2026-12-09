package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func policy() modelinput.Policy {
	return modelinput.Policy{ProfileID: modelinput.ProfileID, Revision: modelinput.ProfileRevision, Limits: modelinput.Limits{
		MaxBytes: 2 << 20, MaxJSONBytes: 1 << 20, MaxDepth: 64, MaxElements: 100000, MaxVertices: 1000000, MaxTriangles: 1000000,
		MaxNodes: 10000, MaxWork: 64 << 20, MaxImagePixels: 1000000, MaxTotalImagePixels: 2000000}}
}

func TestRegistryIsClosedAndKeyedByExtension(t *testing.T) {
	glb, ok := ByID("glb")
	if !ok || glb.Extension != ".glb" || glb.MediaType != "model/gltf-binary" {
		t.Fatalf("glb format missing or wrong: %#v", glb)
	}
	if again, ok := ByExtension(".GLB"); !ok || again.ID != "glb" {
		t.Fatal("extension lookup must be case-insensitive")
	}
	for _, unknown := range []string{".obj", ".fbx", ".gltf", ".stl", ".ply", "", "glb"} {
		if _, ok := ByExtension(unknown); ok {
			t.Fatalf("%q must not be registered before its converter exists", unknown)
		}
	}
	if _, ok := ByID("obj"); ok {
		t.Fatal("unregistered format id resolved")
	}
}

func TestGLBSniffChecksMagicVersionAndDeclaredLength(t *testing.T) {
	d, b := modelinputtest.Document(modelinputtest.Options{})
	raw := modelinputtest.GLB(d, b)
	glb, _ := ByID("glb")
	if err := glb.Sniff(raw[:64], int64(len(raw))); err != nil {
		t.Fatalf("valid GLB header refused: %v", err)
	}
	bad := bytes.Clone(raw)
	copy(bad, "gltf")
	if err := glb.Sniff(bad[:64], int64(len(bad))); err == nil {
		t.Fatal("wrong magic accepted")
	}
	bad = bytes.Clone(raw)
	binary.LittleEndian.PutUint32(bad[4:], 1)
	if err := glb.Sniff(bad[:64], int64(len(bad))); err == nil {
		t.Fatal("GLB version 1 accepted")
	}
	bad = bytes.Clone(raw)
	binary.LittleEndian.PutUint32(bad[8:], uint32(len(bad)+4))
	if err := glb.Sniff(bad[:64], int64(len(bad))); err == nil {
		t.Fatal("declared length differing from the file size accepted")
	}
	if err := glb.Sniff([]byte("glTF"), 4); err == nil {
		t.Fatal("truncated header accepted")
	}
	// A PNG renamed .glb is not a GLB whatever its declared media type was.
	if err := glb.Sniff([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), 40); err == nil {
		t.Fatal("PNG bytes accepted as GLB")
	}
}

func TestGLBPassThroughKeepsTheSameBytes(t *testing.T) {
	d, b := modelinputtest.Document(modelinputtest.Options{Indexed: true, Textured: true})
	raw := modelinputtest.GLB(d, b)
	glb, _ := ByID("glb")
	result, err := glb.Convert(context.Background(), raw, policy())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result.Body, raw) || len(result.Notices) != 0 {
		t.Fatal("a GLB that already passes static-glb-v1 must come out byte-identical with no notice")
	}
}

func TestGLBPassThroughRefusesWhatTheProfileRefuses(t *testing.T) {
	d, b := modelinputtest.Document(modelinputtest.Options{})
	d["animations"] = []any{map[string]any{}}
	glb, _ := ByID("glb")
	_, err := glb.Convert(context.Background(), modelinputtest.GLB(d, b), policy())
	var input *modelinput.Error
	if !errors.As(err, &input) || input.Kind != modelinput.Unsupported {
		t.Fatalf("animated GLB must be refused as unsupported by this release, got %v", err)
	}
	d, b = modelinputtest.Document(modelinputtest.Options{})
	over := modelinputtest.GLB(d, b)
	tight := policy()
	tight.Limits.MaxBytes = int64(len(over) - 1)
	tight.Limits.MaxJSONBytes = tight.Limits.MaxBytes
	if _, err := glb.Convert(context.Background(), over, tight); !errors.As(err, &input) || input.Kind != modelinput.Limit {
		t.Fatalf("oversized GLB must report the limit kind, got %v", err)
	}
}

func TestExplainNamesTheConcreteCause(t *testing.T) {
	cases := map[string][]string{
		"skin":        {"骨骼", "没有生成模型"},
		"extensions":  {"扩展", "Draco"},
		"uri":         {"外部文件"},
		"byte_limit":  {"大小上限", "更小"},
		"glb_framing": {"已损坏", "glb_framing"},
	}
	kinds := map[string]modelinput.Kind{"skin": modelinput.Unsupported, "extensions": modelinput.Unsupported, "uri": modelinput.Unsupported, "byte_limit": modelinput.Limit, "glb_framing": modelinput.Invalid}
	for reason, want := range cases {
		text := Explain(&modelinput.Error{Kind: kinds[reason], Reason: reason})
		for _, fragment := range want {
			if !strings.Contains(text, fragment) {
				t.Errorf("%s: %q lacks %q", reason, text, fragment)
			}
		}
	}
	// #952: the static-model limit is no longer smaller than the upload limit,
	// so the text must not claim it is (#949 worded it that way as a stopgap).
	if text := Explain(&modelinput.Error{Kind: modelinput.Limit, Reason: "byte_limit"}); strings.Contains(text, "比上传上限更小") || strings.Contains(text, "上传上限") {
		t.Fatalf("byte limit text compares with the upload limit: %q", text)
	}
	if text := Explain(&SignatureError{Reason: "magic"}); !strings.Contains(text, "文件头") {
		t.Fatalf("signature failure not explained: %q", text)
	}
}

// Catalog validation reads the Schema-side list; a format listed there without
// a converter here (or the reverse) would declare something nobody can import.
func TestEveryDeclaredImportFormatHasAConverterAndNothingElse(t *testing.T) {
	declared := schema.ImportFormats()
	if len(declared) != len(formats) {
		t.Fatalf("schema declares %d import formats, %d converters are registered", len(declared), len(formats))
	}
	for _, want := range declared {
		got, ok := ByID(want.ID)
		if !ok || got.Extension != want.Extension || got.MediaType != want.MediaType || got.Sniff == nil || got.Convert == nil {
			t.Errorf("format %q: schema %+v, converter %+v registered=%v", want.ID, want, got, ok)
		}
	}
}
