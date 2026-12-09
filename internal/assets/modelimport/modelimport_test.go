package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func policy() modelinput.Policy { return testPolicy() }

func TestImportRegistryIsClosedAndKeyedByExtension(t *testing.T) {
	glb, ok := ByID("glb")
	if !ok || glb.Extension != ".glb" || glb.MediaType != "model/gltf-binary" {
		t.Fatalf("glb format missing or wrong: %#v", glb)
	}
	if again, ok := ByExtension(".GLB"); !ok || again.ID != "glb" {
		t.Fatal("extension lookup must be case-insensitive")
	}
	for _, registered := range []string{".gltf", ".obj", ".stl", ".ply"} {
		if _, ok := ByExtension(registered); !ok {
			t.Fatalf("%q must be registered", registered)
		}
	}
	// FBX is #956's: until its converter exists the registry must not claim it.
	for _, unknown := range []string{".fbx", ".usdz", ".3mf", "", "glb"} {
		if _, ok := ByExtension(unknown); ok {
			t.Fatalf("%q must not be registered before its converter exists", unknown)
		}
	}
	if _, ok := ByID("fbx"); ok {
		t.Fatal("unregistered format id resolved")
	}
}

func TestImportGLBSniffChecksMagicVersionAndDeclaredLength(t *testing.T) {
	d, b := modelinputtest.Document(modelinputtest.Options{})
	raw := modelinputtest.GLB(d, b)
	glb, _ := ByID("glb")
	if err := glb.Sniff(raw[:64], int64(len(raw))); err != nil {
		t.Fatalf("valid GLB header refused: %v", err)
	}
	for name, mutate := range map[string]func([]byte) ([]byte, int64){
		"format_mismatch": func(b []byte) ([]byte, int64) { copy(b, "gltf"); return b, int64(len(b)) },
		"version":         func(b []byte) ([]byte, int64) { binary.LittleEndian.PutUint32(b[4:], 1); return b, int64(len(b)) },
		"length": func(b []byte) ([]byte, int64) {
			binary.LittleEndian.PutUint32(b[8:], uint32(len(b)+4))
			return b, int64(len(b))
		},
	} {
		bad, size := mutate(bytes.Clone(raw))
		err := glb.Sniff(bad[:64], size)
		var refusal *Refusal
		if !errors.As(err, &refusal) || refusal.Reason != name || refusal.Arg != "GLB" {
			t.Fatalf("%s: got %v", name, err)
		}
	}
	if err := glb.Sniff([]byte("glTF"), 4); err == nil {
		t.Fatal("truncated header accepted")
	}
	// A PNG renamed .glb is not a GLB whatever its declared media type was.
	if err := glb.Sniff([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), 40); err == nil {
		t.Fatal("PNG bytes accepted as GLB")
	}
}

func TestImportEveryFormatRefusesAPNGWearingItsExtension(t *testing.T) {
	// A picture declared as image/png but named .obj (or any model extension)
	// must not pass the cheap check of a text or binary model format.
	png := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 200)...)
	for _, format := range Formats() {
		if err := format.Sniff(png, int64(len(png))); err == nil {
			t.Errorf("%s accepted PNG bytes", format.ID)
		}
	}
}

func TestImportGLBPassThroughKeepsTheSameBytes(t *testing.T) {
	d, b := modelinputtest.Document(modelinputtest.Options{Indexed: true, Textured: true})
	raw := modelinputtest.GLB(d, b)
	glb, _ := ByID("glb")
	result, err := glb.Convert(context.Background(), raw, policy(), testBudget())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result.Body, raw) || len(result.Notices) != 0 {
		t.Fatal("a GLB that already passes static-glb-v1 must come out byte-identical with no notice")
	}
}

func TestImportGLBOverTheByteLimitIsRefusedAsALimit(t *testing.T) {
	d, b := modelinputtest.Document(modelinputtest.Options{})
	over := modelinputtest.GLB(d, b)
	tight := policy()
	tight.Limits.MaxBytes = int64(len(over) - 1)
	tight.Limits.MaxJSONBytes = tight.Limits.MaxBytes
	glb, _ := ByID("glb")
	_, err := glb.Convert(context.Background(), over, tight, testBudget())
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Class() != ClassLimit {
		t.Fatalf("oversized GLB must report a limit, got %v", err)
	}
}

func TestImportDeclaredFormatsAreExactlyTheRegisteredOnes(t *testing.T) {
	declared := schema.ImportFormats()
	if len(declared) != len(formats) {
		t.Fatalf("schema declares %d import formats, %d converters are registered", len(declared), len(formats))
	}
	for _, want := range declared {
		got, ok := ByID(want.ID)
		if !ok || got.Extension != want.Extension || got.MediaType != want.MediaType || got.Label == "" || got.Sniff == nil || got.Convert == nil {
			t.Errorf("format %q: schema %+v, converter %+v registered=%v", want.ID, want, got, ok)
		}
	}
}

// Every reason a converter may name is a Schema code, and its refusal carries
// the stable key and argument the Schema wording is looked up by: Go keeps no
// sentence of its own (#1029), so there is nothing here that could drift from
// the Schema text.
func TestImportEveryReasonCarriesItsSchemaKeyAndArgument(t *testing.T) {
	for _, code := range schema.ImportReasons() {
		refusal := refuse(code, "GLB", nil)
		domain := refusal.DomainError("test")
		if domain.DetailKey != schema.ImportReasonKey(code) || refusal.ReasonKey() != domain.DetailKey {
			t.Errorf("reason %q: key %q", code, domain.DetailKey)
		}
		if len(domain.DetailValues) != 2 || domain.DetailValues[0] != "{detail}" || domain.DetailValues[1] != "GLB" {
			t.Errorf("reason %q: values %v", code, domain.DetailValues)
		}
		if domain.DetailTemplate != "" || !domain.UserFacing || domain.Detail != "model_import."+code {
			t.Errorf("reason %q keeps prose or is not user facing: %+v", code, domain)
		}
	}
	// A code the Schema has no text for is worded as corrupt, never left to
	// show its diagnostic name.
	if key := refuse("not_a_schema_reason", "", nil).DomainError("test").DetailKey; key != schema.ImportReasonKey("corrupt") {
		t.Errorf("unknown reason key: %q", key)
	}
}

func TestImportRefusalOfSortsModelInputFailures(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"vertices":  {&modelinput.Error{Kind: modelinput.Limit, Reason: "vertex_limit"}, "limit_geometry"},
		"bytes":     {&modelinput.Error{Kind: modelinput.Limit, Reason: "byte_limit"}, "limit_size"},
		"work":      {&modelinput.Error{Kind: modelinput.Limit, Reason: "work_limit"}, "limit_work"},
		"texture":   {&modelinput.Error{Kind: modelinput.Invalid, Reason: "image_structure"}, "corrupt_texture"},
		"empty":     {&modelinput.Error{Kind: modelinput.Invalid, Reason: "empty_scene"}, "no_geometry"},
		"broken":    {&modelinput.Error{Kind: modelinput.Invalid, Reason: "accessor_range"}, "corrupt"},
		"transient": {&modelinput.Error{Kind: modelinput.IO, Reason: "unreadable_file"}, "unavailable"},
	}
	for name, tc := range cases {
		if got := RefusalOf(tc.err).Reason; got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
