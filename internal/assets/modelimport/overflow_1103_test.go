package modelimport

import (
	"errors"
	"math"
	"testing"
)

// #1103: byteStride, byteOffset, byteLength and the sparse offsets come from the
// file as 64-bit integers; a sum or product of them must be checked without
// overflow, so a few hundred bytes of JSON never turn into a slice-bounds panic
// in a scheduler worker. Every malformed case is a "corrupt" refusal.

// convertNoPanic converts raw and reports a panic as a test failure of this
// case, so one panicking input does not hide the others.
func convertNoPanic(t *testing.T, id string, raw []byte) (err error) {
	t.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("%s converter panicked: %v", id, recovered)
		}
	}()
	_, err = convert(t, id, raw)
	return err
}

// overflowCase sets the file-controlled numbers of the unit quad: its position
// accessor (view 0) and, when sparseIndexOffset is not nil, a sparse overlay on
// that accessor (indices view and values view appended after the quad's own).
type overflowCase struct {
	stride, viewOffset, viewLength int64
	accessorOffset, count          int64
	sparse                         bool
	sparseIndexOffset              int64
	sparseValueOffset              int64
	sparseIndexViewOffset          int64
	sparseValueViewOffset          int64
}

func (c overflowCase) glb() []byte {
	b := plainQuad()
	position := b.accessors[0].(map[string]any)
	view := b.views[0].(map[string]any)
	if c.stride != 0 {
		view["byteStride"] = c.stride
	}
	if c.viewOffset != 0 {
		view["byteOffset"] = c.viewOffset
	}
	if c.viewLength != 0 {
		view["byteLength"] = c.viewLength
	}
	if c.accessorOffset != 0 {
		position["byteOffset"] = c.accessorOffset
	}
	if c.count != 0 {
		position["count"] = c.count
	}
	if c.sparse {
		indices := b.view(u16(1), 0)
		values := b.view(f32(5, 5, 5), 0)
		if c.sparseIndexViewOffset != 0 {
			b.views[indices].(map[string]any)["byteOffset"] = c.sparseIndexViewOffset
		}
		if c.sparseValueViewOffset != 0 {
			b.views[values].(map[string]any)["byteOffset"] = c.sparseValueViewOffset
		}
		position["sparse"] = map[string]any{
			"count":   1,
			"indices": map[string]any{"bufferView": indices, "byteOffset": c.sparseIndexOffset, "componentType": 5123},
			"values":  map[string]any{"bufferView": values, "byteOffset": c.sparseValueOffset},
		}
	}
	return b.glb()
}

func TestImportGLTFRangeArithmeticNeverOverflowsIntoAPanic(t *testing.T) {
	for name, c := range map[string]overflowCase{
		"stride 2^62 count 3 (accessor product)":      {stride: 1 << 62, count: 3},
		"stride MaxInt64-3 count 4":                   {stride: math.MaxInt64 - 3, count: 4},
		"view byteOffset MaxInt64 byteLength 1":       {viewOffset: math.MaxInt64, viewLength: 1},
		"view byteOffset MaxInt64 byteLength MaxInt":  {viewOffset: math.MaxInt64, viewLength: math.MaxInt64},
		"accessor byteOffset MaxInt64-3 (aligned)":    {accessorOffset: math.MaxInt64 - 3},
		"accessor byteOffset 2^62 stride 2^62":        {accessorOffset: 1 << 62, stride: 1 << 62, count: 3},
		"sparse indices byteOffset MaxInt64":          {sparse: true, sparseIndexOffset: math.MaxInt64},
		"sparse values byteOffset MaxInt64":           {sparse: true, sparseValueOffset: math.MaxInt64},
		"sparse indices view byteOffset MaxInt64":     {sparse: true, sparseIndexViewOffset: math.MaxInt64},
		"sparse values view byteOffset MaxInt64":      {sparse: true, sparseValueViewOffset: math.MaxInt64},
		"sparse indices byteOffset 2^63-2 (2 bytes)":  {sparse: true, sparseIndexOffset: math.MaxInt64 - 1},
		"sparse values byteOffset 2^63-12 (12 bytes)": {sparse: true, sparseValueOffset: math.MaxInt64 - 11},
	} {
		t.Run(name, func(t *testing.T) {
			err := convertNoPanic(t, "glb", c.glb())
			if err == nil {
				t.Fatal("malformed range was imported")
			}
			if got := reason(t, err); got != "corrupt" {
				t.Fatalf("reason = %q, want corrupt", got)
			}
		})
	}
}

// A sparse overlay and a strided accessor that fit are still imported: the
// arithmetic is exact at the boundary, not conservative.
func TestImportGLTFRangeArithmeticKeepsValidBoundaries(t *testing.T) {
	// The sparse overlay moves vertex 1 to (5,5,5).
	result := mustConvert(t, "glb", overflowCase{sparse: true}.glb())
	if got := glbPositions(t, result.Body); len(got) != 4 || got[1] != [3]float32{5, 5, 5} {
		t.Fatalf("sparse positions = %v", got)
	}
	// An interleaved stride that leaves the last element exactly in the view.
	b := newDoc()
	interleaved := f32(0, 0, 0, 9, 1, 0, 0, 9, 1, 1, 0, 9, 0, 1, 0)
	view := b.view(interleaved, 34962)
	b.views[view].(map[string]any)["byteStride"] = 16
	position := b.accessor(view, 5126, 4, "VEC3", nil)
	normal := b.accessor(b.view(f32(0, 0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1), 34962), 5126, 4, "VEC3", nil)
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{
		"attributes": map[string]any{"POSITION": position, "NORMAL": normal}, "indices": b.quadIndices()}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	b.doc["scene"] = 0
	result = mustConvert(t, "glb", b.glb())
	if got := glbPositions(t, result.Body); len(got) != 4 || got[3] != [3]float32{0, 1, 0} {
		t.Fatalf("strided positions = %v", got)
	}
}

// FuzzImportGLTFRangeArithmetic feeds file-controlled integers to the range
// checks. The seed corpus doubles as the boundary table when run as a test;
// `go test -fuzz FuzzImportGLTFRangeArithmetic` explores further. Whatever the
// numbers, the converter returns a result or a Refusal and never panics.
func FuzzImportGLTFRangeArithmetic(f *testing.F) {
	f.Add(int64(1<<62), int64(0), int64(0), int64(0), int64(3), int64(0), int64(0))
	f.Add(int64(0), int64(math.MaxInt64), int64(1), int64(0), int64(0), int64(0), int64(0))
	f.Add(int64(0), int64(0), int64(0), int64(math.MaxInt64-3), int64(0), int64(0), int64(0))
	f.Add(int64(0), int64(0), int64(0), int64(0), int64(0), int64(math.MaxInt64), int64(0))
	f.Add(int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(math.MaxInt64))
	f.Add(int64(16), int64(0), int64(0), int64(0), int64(4), int64(0), int64(0))
	f.Add(int64(math.MinInt64), int64(math.MinInt64), int64(math.MinInt64), int64(math.MinInt64), int64(math.MinInt64), int64(math.MinInt64), int64(math.MinInt64))
	f.Fuzz(func(t *testing.T, stride, viewOffset, viewLength, accessorOffset, count, sparseIndexOffset, sparseValueOffset int64) {
		c := overflowCase{
			stride: stride, viewOffset: viewOffset, viewLength: viewLength, accessorOffset: accessorOffset, count: count,
			sparse: sparseIndexOffset != 0 || sparseValueOffset != 0, sparseIndexOffset: sparseIndexOffset, sparseValueOffset: sparseValueOffset,
		}
		err := convertNoPanic(t, "glb", c.glb())
		if err == nil {
			return
		}
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			t.Fatalf("not a refusal: %v", err)
		}
	})
}

// #1103: the header ends at the line "end_header", not at the first occurrence of
// the text; a comment or a texture file name that contains it is header text.
func TestImportPLYHeaderEndsAtTheEndHeaderLineNotTheSubstring(t *testing.T) {
	for name, extra := range map[string]string{
		"texture file name":   "comment TextureFile end_header.png\n",
		"comment prefix":      "comment end_header\n",
		"obj_info with text":  "obj_info my_end_header_note\n",
		"text then substring": "comment see end_header below\n",
	} {
		t.Run(name, func(t *testing.T) {
			raw := []byte("ply\nformat ascii 1.0\n" + extra +
				"element vertex 3\nproperty float x\nproperty float y\nproperty float z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n0 0 0\n1 0 0\n0 1 0\n3 0 1 2\n")
			result := mustConvert(t, "ply", raw)
			if got := glbPositions(t, result.Body); len(got) != 3 || len(result.Body) == 0 {
				t.Fatalf("positions = %v", got)
			}
		})
	}
	// CRLF line ends through the converter; bare CR and a last line without a
	// break are in TestPLYHeaderEndOffsets.
	crlf := "ply\r\nformat ascii 1.0\r\ncomment TextureFile end_header.png\r\nelement vertex 3\r\nproperty float x\r\nproperty float y\r\nproperty float z\r\nelement face 1\r\nproperty list uchar int vertex_indices\r\nend_header\r\n0 0 0\r\n1 0 0\r\n0 1 0\r\n3 0 1 2\r\n"
	if result := mustConvert(t, "ply", []byte(crlf)); len(glbPositions(t, result.Body)) != 3 {
		t.Fatal("CRLF header not read")
	}
	// A header that only mentions end_header in a comment never ends.
	if _, err := convert(t, "ply", []byte("ply\nformat ascii 1.0\ncomment end_header.png\nelement vertex 0\n")); reason(t, err) != "corrupt" {
		t.Fatalf("unterminated header: %v", err)
	}
}

// plyHeaderEnd returns where the "end_header" line starts and where the data
// starts: after that line's own break (LF, CRLF or CR) and nothing more, so the
// first byte of binary data is not taken as part of the header. One case stays
// ambiguous, as before #1103: a bare-CR "end_header" line followed by a first
// data byte of LF is read as CRLF.
func TestPLYHeaderEndOffsets(t *testing.T) {
	for _, c := range []struct {
		raw        string
		line, data int
	}{
		{"ply\nend_header\n\x00\x01", 4, 15},
		{"ply\r\nend_header\r\n\n\x01", 5, 17},
		{"ply\rend_header\r\x00", 4, 15},
		{"ply\n \tend_header \t\n\x20\x01", 4, 19},
		{"ply\nend_header", 4, 14},
		{"end_header\n", 0, 11},
		{"ply\ncomment end_header\nend_header\nX", 23, 34},
		{"ply\nend_header_x\nxend_header\n", -1, -1},
		{"ply\nend_headerend_header\n", -1, -1},
		{"ply\ncomment end_header\n", -1, -1},
	} {
		if line, data := plyHeaderEnd([]byte(c.raw)); line != c.line || data != c.data {
			t.Errorf("plyHeaderEnd(%q) = (%d, %d), want (%d, %d)", c.raw, line, data, c.line, c.data)
		}
	}
}
