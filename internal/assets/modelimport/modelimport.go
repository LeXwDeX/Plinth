// Package modelimport is the closed registry of raw model formats a person may
// import (#949, #953). A format has a cheap signature check, run when the file
// is uploaded and again when the import Task starts, and a converter, run only
// inside the import Task. Formats are declared in the Product Schema by ID;
// this registry is the wire knowledge Go keeps (magic numbers and converters),
// and Catalog refuses a declared ID that has no entry here.
//
// Every converter produces one static GLB that passes static-glb-v1 under the
// Task's own profile, or refuses with a Refusal whose reason the Schema words.
// A GLB that already passes the profile comes out byte-identical (same SHA-256).
// A file with motion (skeletons, animation, morph targets) is stripped: skinned
// meshes are baked once at their stored rest pose, then only the static
// geometry, its transforms and basic materials are kept; whatever was left out
// is named by a notice (Result.Notices, message task.notice.<code>). FBX (#956)
// follows the same contract through a sandboxed ufbx reader (fbx.go).
package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// HeadBytes is how much of a file a signature check may look at.
const HeadBytes = 512

// Result is what a converter produced. Notices are stable codes whose copy the
// Product Schema owns (task.notice.<code>); a pass-through never sets one.
type Result struct {
	Body    []byte
	Notices []string
}

// Format is one importable source format.
type Format struct {
	ID        string
	Extension string
	MediaType string
	// Label names the format in a message ({detail}); it is the name people
	// know it by, not translatable copy.
	Label string
	// Sniff reports whether the file's first bytes and total size look like
	// this format. It is a cheap upload-time check, not validation; it returns
	// a *Refusal.
	Sniff func(head []byte, size int64) error
	// Convert makes the static GLB the import Task delivers. policy is the
	// static-glb-v1 profile the result must pass; budget bounds the work.
	Convert func(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error)
}

var formats = []Format{
	{ID: "glb", Label: "GLB", Sniff: sniffGLB, Convert: convertGLB},
	{ID: "gltf", Label: "glTF", Sniff: sniffGLTF, Convert: convertGLTF},
	{ID: "obj", Label: "OBJ", Sniff: sniffOBJ, Convert: convertOBJ},
	{ID: "stl", Label: "STL", Sniff: sniffSTL, Convert: convertSTL},
	{ID: "ply", Label: "PLY", Sniff: sniffPLY, Convert: convertPLY},
	{ID: "fbx", Label: "FBX", Sniff: sniffFBX, Convert: convertFBX},
}

func init() {
	// The Schema-side identity (extension, media type) is the one Catalog
	// validation reads; the registry copies it so the two cannot differ.
	for i := range formats {
		declared, known := schema.ImportFormatByID(formats[i].ID)
		if !known {
			panic("modelimport: format " + formats[i].ID + " is not declared in schema.ImportFormats")
		}
		formats[i].Extension, formats[i].MediaType = declared.Extension, declared.MediaType
		formats[i].Sniff = labelled(formats[i].Label, formats[i].Sniff)
	}
}

// labelled fills the format name into the refusals of a sniff.
func labelled(label string, sniff func([]byte, int64) error) func([]byte, int64) error {
	return func(head []byte, size int64) error {
		err := sniff(head, size)
		if refusal, ok := err.(*Refusal); ok && refusal.Arg == "" {
			refusal.Arg = label
		}
		return err
	}
}

// ByID returns the registered format with this ID.
func ByID(id string) (Format, bool) {
	for _, format := range formats {
		if format.ID == id {
			return format, true
		}
	}
	return Format{}, false
}

// ByExtension returns the registered format of a file extension such as ".glb".
func ByExtension(extension string) (Format, bool) {
	extension = strings.ToLower(extension)
	for _, format := range formats {
		if format.Extension == extension {
			return format, true
		}
	}
	return Format{}, false
}

// Formats lists the registered formats in registry order.
func Formats() []Format { return append([]Format(nil), formats...) }

func sniffGLB(head []byte, size int64) error {
	if len(head) < 12 {
		return refuse("truncated", "", nil)
	}
	if string(head[:4]) != "glTF" {
		return refuse("format_mismatch", "", nil)
	}
	if binary.LittleEndian.Uint32(head[4:8]) != 2 {
		return refuse("version", "", nil)
	}
	if int64(binary.LittleEndian.Uint32(head[8:12])) != size {
		return refuse("length", "", nil)
	}
	return nil
}

func sniffGLTF(head []byte, size int64) error {
	text := bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	text = bytes.TrimLeft(text, " \t\r\n")
	if len(text) == 0 {
		return refuse("truncated", "", nil)
	}
	if text[0] != '{' || bytes.IndexByte(head, 0) >= 0 {
		return refuse("format_mismatch", "", nil)
	}
	// A head cut inside a multi-byte character is still text.
	trimmed := text
	for i := 0; i < utf8.UTFMax && len(trimmed) > 0 && !utf8.Valid(trimmed); i++ {
		trimmed = trimmed[:len(trimmed)-1]
	}
	if !utf8.Valid(trimmed) {
		return refuse("format_mismatch", "", nil)
	}
	return nil
}

// convertGLB passes a GLB through unchanged when the original bytes already
// pass static-glb-v1 (one predicate, not "nothing to strip was found"), and
// otherwise strips and normalizes it.
func convertGLB(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error) {
	_, err := modelinput.ValidateGLBBytes(ctx, raw, policy)
	if err == nil {
		return Result{Body: raw}, nil
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if refusal := RefusalOf(err); refusal.Class() == ClassUnavailable {
		return Result{}, refusal
	}
	m := newMeter(ctx, budget)
	document, bin, err := splitGLB(raw)
	if err != nil {
		return Result{}, err
	}
	doc, buffers, err := loadDocument(document, bin, true, policy, m)
	if err != nil {
		return Result{}, err
	}
	return convertDocument(ctx, doc, buffers, policy, m)
}

// convertGLTF reads a self-contained .gltf: base64 buffers and images only,
// no external file is ever followed.
func convertGLTF(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error) {
	m := newMeter(ctx, budget)
	doc, buffers, err := loadDocument(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), nil, false, policy, m)
	if err != nil {
		return Result{}, err
	}
	return convertDocument(ctx, doc, buffers, policy, m)
}
