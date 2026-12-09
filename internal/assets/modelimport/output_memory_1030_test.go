package modelimport

import (
	"context"
	"encoding/binary"
	"errors"
	"runtime"
	"strconv"
	"testing"
)

// What a conversion allocates is asserted against the size of its own input and
// output, never against an absolute number, so the bounds hold on any machine.
// runtime.MemStats.TotalAlloc counts bytes handed out, not what the collector
// kept, which is what makes it repeatable.

func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// writeModel is the writer under a byte limit.
func writeModel(model *outModel, maxBytes int64) ([]byte, error) { return model.glb(maxBytes) }

func convertWithin(t *testing.T, format string, raw []byte, maxBytes int64) (Result, error) {
	t.Helper()
	p := policy()
	p.Limits.MaxBytes = maxBytes
	p.Limits.MaxJSONBytes = min(p.Limits.MaxJSONBytes, maxBytes)
	f, _ := ByID(format)
	return f.Convert(context.Background(), raw, p, testBudget())
}

// bigPrimitiveModel is a one-primitive model with every float attribute and
// 32-bit indices: what the writer lays out for a large model.
func bigPrimitiveModel() *outModel {
	const vertices, triangles = 70000, 60000
	p := primitive{material: -1}
	for i := 0; i < vertices; i++ {
		p.positions = append(p.positions, [3]float32{float32(i), 1, 2})
		p.normals = append(p.normals, [3]float32{0, 0, 1})
		p.tangents = append(p.tangents, [4]float32{1, 0, 0, 1})
	}
	p.uvs = [][][2]float32{make([][2]float32, vertices)}
	p.colors, p.colorAlpha = [][][4]float32{make([][4]float32, vertices)}, []bool{true}
	for i := 0; i < 3*triangles; i++ {
		p.indices = append(p.indices, uint32(i%vertices))
	}
	return singleMeshModel(p)
}

func TestImportWriterAllocatesTheFileOnceAndNothingBesides(t *testing.T) {
	model := bigPrimitiveModel()
	var body []byte
	bytesAllocated := allocated(func() {
		var err error
		if body, err = writeModel(model, 8<<20); err != nil {
			t.Fatal(err)
		}
	})
	// The finished GLB, plus the small JSON chunk and its layout records. A
	// writer that stages the BIN chunk in a growing buffer, copies each
	// attribute to bytes, and copies the chunks again to frame them, needs
	// several times the file.
	if limit := uint64(len(body)) + 256<<10; bytesAllocated > limit {
		t.Fatalf("writing a %d byte model allocated %d bytes, want at most %d (the file once)", len(body), bytesAllocated, limit)
	}
}

// TestImportWriterRefusesAModelOverTheByteLimitWithoutBuildingTheFile: the
// profile's byte limit is decided from the layout, so a model that cannot fit is
// refused before the file (the largest allocation of a conversion) is made.
func TestImportWriterRefusesAModelOverTheByteLimitWithoutBuildingTheFile(t *testing.T) {
	model := bigPrimitiveModel()
	body, err := writeModel(model, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	if exact, err := writeModel(model, int64(len(body))); err != nil || len(exact) != len(body) {
		t.Fatalf("a file exactly at the limit must be written: %v", err)
	}
	var refusal error
	spent := allocated(func() { _, refusal = writeModel(model, int64(len(body))-1) })
	if refusal == nil {
		t.Fatal("a model one byte over the limit was written")
	}
	// Only the JSON chunk is made to know the size; a file the size of the model is not.
	if limit := uint64(len(body)) / 4; spent > limit {
		t.Fatalf("refusing a %d byte model allocated %d bytes, want at most %d: the over-limit file was built before it was refused", len(body), spent, limit)
	}
}

// TestImportOutputOverTheByteLimitKeepsItsReasonAndThreshold: the converters
// still refuse exactly the files they refused before, with the same reason.
func TestImportOutputOverTheByteLimitKeepsItsReasonAndThreshold(t *testing.T) {
	for name, fixture := range map[string]struct {
		format string
		raw    []byte
	}{
		"ply": {"ply", bigPLY(binary.LittleEndian, "binary_little_endian")},
		"obj": {"obj", bigOBJ(true, false)},
		"stl": {"stl", bigSTL()},
	} {
		t.Run(name, func(t *testing.T) {
			whole, err := convertWithin(t, fixture.format, fixture.raw, 8<<20)
			if err != nil {
				t.Fatal(err)
			}
			size := int64(len(whole.Body))
			// The converted file at the limit passes, one byte under it is refused as
			// geometry that grew too large.
			if exact, err := convertWithin(t, fixture.format, fixture.raw, size); err != nil || len(exact.Body) != len(whole.Body) {
				t.Fatalf("a file exactly at the byte limit must pass: %v", err)
			}
			_, err = convertWithin(t, fixture.format, fixture.raw, size-1)
			if got := reason(t, err); got != "limit_geometry" {
				t.Fatalf("one byte over the limit: reason %q, want limit_geometry", got)
			}
		})
	}
}

// TestImportWriterRefusesAttributeSetsOfAnotherLength: the writer fills count
// elements of every TEXCOORD/COLOR set in place, so a set of another length (or
// a color set without its alpha flag) is refused as output_invalid instead of
// being read or written past its end; sets of the right length, however many,
// are written.
func TestImportWriterRefusesAttributeSetsOfAnotherLength(t *testing.T) {
	const vertices = 4
	valid := func() primitive {
		p := primitive{material: -1, indices: []uint32{0, 1, 2, 0, 2, 3}}
		for i := 0; i < vertices; i++ {
			p.positions = append(p.positions, [3]float32{float32(i), float32(i % 2), 0})
		}
		p.uvs = [][][2]float32{make([][2]float32, vertices), make([][2]float32, vertices)}
		p.colors = [][][4]float32{make([][4]float32, vertices), make([][4]float32, vertices)}
		p.colorAlpha = []bool{false, true}
		return p
	}
	if _, err := writeModel(singleMeshModel(valid()), 1<<20); err != nil {
		t.Fatalf("two UV and two color sets of the vertex count: %v", err)
	}
	for name, broken := range map[string]func(model *outModel){
		"short first uv":     func(m *outModel) { p := &m.meshes[0].primitives[0]; p.uvs[0] = p.uvs[0][:vertices-1] },
		"long second uv":     func(m *outModel) { p := &m.meshes[0].primitives[0]; p.uvs[1] = append(p.uvs[1], [2]float32{}) },
		"empty uv set":       func(m *outModel) { m.meshes[0].primitives[0].uvs[0] = nil },
		"short second color": func(m *outModel) { p := &m.meshes[0].primitives[0]; p.colors[1] = p.colors[1][:1] },
		"long first color":   func(m *outModel) { p := &m.meshes[0].primitives[0]; p.colors[0] = append(p.colors[0], [4]float32{}) },
		"missing alpha flag": func(m *outModel) { p := &m.meshes[0].primitives[0]; p.colorAlpha = p.colorAlpha[:1] },
		"later primitive": func(m *outModel) {
			// The check runs for every primitive, not only the first.
			second := valid()
			second.uvs[1] = second.uvs[1][:2]
			m.meshes[0].primitives = append(m.meshes[0].primitives, second)
		},
	} {
		t.Run(name, func(t *testing.T) {
			model := singleMeshModel(valid())
			broken(model)
			if _, err := writeModel(model, 1<<20); !errors.Is(err, errAttributeLength) {
				t.Fatalf("writer: %v, want errAttributeLength", err)
			}
			_, err := finishModel(context.Background(), model, policy(), Result{})
			if got := reason(t, err); got != "output_invalid" {
				t.Fatalf("finishModel: reason %q, want output_invalid", got)
			}
		})
	}
}

// TestImportPLYEmptyFaceRowsDoNotReserveTriangles: a binary face row can be one
// byte (an empty index list), but a row that adds a triangle holds three
// indices, so a file of empty rows does not reserve a triangle per byte.
func TestImportPLYEmptyFaceRowsDoNotReserveTriangles(t *testing.T) {
	const rows = 100000
	raw := []byte("ply\nformat binary_little_endian 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\n" +
		"element face " + strconv.Itoa(rows) + "\nproperty list uchar int vertex_indices\nend_header\n")
	raw = append(raw, make([]byte, 36)...)
	raw = append(raw, make([]byte, rows)...)
	format, _ := ByID("ply")
	var err error
	spent := allocated(func() { _, err = format.Convert(context.Background(), raw, policy(), testBudget()) })
	if got := reason(t, err); got != "no_geometry" {
		t.Fatalf("empty faces: reason %q, want no_geometry", got)
	}
	if limit := 4*uint64(len(raw)) + 64<<10; spent > limit {
		t.Fatalf("a %d byte file of empty faces allocated %d bytes, want at most %d: one-byte rows reserved a triangle each", len(raw), spent, limit)
	}
}

// TestImportPLYHeaderCountsReserveOnlyWhatTheFileBacks: a header that declares
// as many rows as the profile allows, over a few bytes of data, reserves no
// more than those bytes can hold.
func TestImportPLYHeaderCountsReserveOnlyWhatTheFileBacks(t *testing.T) {
	policy := policy()
	header := func(format string) []byte {
		return []byte("ply\nformat " + format + " 1.0\nelement vertex 100000\nproperty float x\nproperty float y\nproperty float z\nproperty float nx\nproperty float ny\nproperty float nz\n" +
			"property uchar red\nproperty uchar green\nproperty uchar blue\nproperty uchar alpha\nelement face 400000\nproperty list uchar int vertex_indices\nend_header\n")
	}
	for name, raw := range map[string][]byte{
		"binary": append(header("binary_little_endian"), make([]byte, 100)...),
		"ascii":  append(header("ascii"), []byte("0 0 0 0 0 1 1 2 3 4\n")...),
	} {
		t.Run(name, func(t *testing.T) {
			format, _ := ByID("ply")
			var err error
			spent := allocated(func() { _, err = format.Convert(context.Background(), raw, policy, testBudget()) })
			if got := reason(t, err); got != "corrupt" {
				t.Fatalf("truncated body: reason %q, want corrupt", got)
			}
			if limit := 16*uint64(len(raw)) + 64<<10; spent > limit {
				t.Fatalf("a %d byte file allocated %d bytes, want at most %d: the header counts sized an allocation", len(raw), spent, limit)
			}
		})
	}
}
