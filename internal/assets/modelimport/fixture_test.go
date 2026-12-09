package modelimport

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// Programmatic fixtures: no real exporter output is checked in, so each shape
// the importer must handle is built here. The skinned and quantized ones follow
// the structure Mixamo and gltfpack produce; real samples are still wanted
// (see the Issue), these only pin the arithmetic and the rules.

func testPolicy() modelinput.Policy {
	return modelinput.Policy{ProfileID: modelinput.ProfileID, Revision: modelinput.ProfileRevision, Limits: modelinput.Limits{
		MaxBytes: 8 << 20, MaxJSONBytes: 1 << 20, MaxDepth: 64, MaxElements: 100000, MaxVertices: 100000, MaxTriangles: 100000,
		MaxNodes: 10000, MaxWork: 64 << 20, MaxImagePixels: 1000000, MaxTotalImagePixels: 2000000}}
}

// testBudget carries the values the default Schema declares for the import
// Offering (a catalog test keeps the two equal), so the converters meet the same
// limits here as in production.
func testBudget() Budget {
	return Budget{MaxWork: 64 << 20, MaxTextLine: 64 << 10, MaxFaceVertices: 1 << 14, MaxPLYHeaderItems: 64, MaxSkinSets: 8, MaxFBXMemoryPages: 24576}
}

type docBuilder struct {
	bin       bytes.Buffer
	views     []any
	accessors []any
	doc       map[string]any
}

func newDoc() *docBuilder {
	return &docBuilder{doc: map[string]any{"asset": map[string]any{"version": "2.0"}}}
}

func (b *docBuilder) view(data []byte, target int) int {
	for b.bin.Len()%4 != 0 {
		b.bin.WriteByte(0)
	}
	entry := map[string]any{"buffer": 0, "byteOffset": b.bin.Len(), "byteLength": len(data)}
	if target != 0 {
		entry["target"] = target
	}
	b.bin.Write(data)
	b.views = append(b.views, entry)
	return len(b.views) - 1
}

func (b *docBuilder) accessor(view, component, count int, kind string, extra map[string]any) int {
	entry := map[string]any{"bufferView": view, "componentType": component, "count": count, "type": kind}
	for k, v := range extra {
		entry[k] = v
	}
	b.accessors = append(b.accessors, entry)
	return len(b.accessors) - 1
}

func f32(values ...float32) []byte {
	out := make([]byte, 4*len(values))
	for i, v := range values {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(v))
	}
	return out
}

func u16(values ...uint16) []byte {
	out := make([]byte, 2*len(values))
	for i, v := range values {
		binary.LittleEndian.PutUint16(out[2*i:], v)
	}
	return out
}

func i16(values ...int16) []byte {
	out := make([]byte, 2*len(values))
	for i, v := range values {
		binary.LittleEndian.PutUint16(out[2*i:], uint16(v))
	}
	return out
}

func (b *docBuilder) finish() *docBuilder {
	for b.bin.Len()%4 != 0 {
		b.bin.WriteByte(0)
	}
	b.doc["bufferViews"] = b.views
	b.doc["accessors"] = b.accessors
	b.doc["buffers"] = []any{map[string]any{"byteLength": b.bin.Len()}}
	return b
}

func (b *docBuilder) glb() []byte {
	b.finish()
	encoded, err := json.Marshal(b.doc)
	if err != nil {
		panic(err)
	}
	return frameGLB(encoded, b.bin.Bytes())
}

// gltf writes the same document with the buffer as a data URI.
func (b *docBuilder) gltf(external bool) []byte {
	b.finish()
	buffer := map[string]any{"byteLength": b.bin.Len()}
	if external {
		buffer["uri"] = "model.bin"
	} else {
		buffer["uri"] = "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(b.bin.Bytes())
	}
	b.doc["buffers"] = []any{buffer}
	encoded, err := json.Marshal(b.doc)
	if err != nil {
		panic(err)
	}
	return encoded
}

func pngBytes() []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// quad adds a two-triangle quad (4 vertices) of the given positions with
// normals +Z and returns the primitive attribute map.
func (b *docBuilder) quad(positions [4][3]float32) map[string]any {
	var flat []float32
	minimum := []float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	maximum := []float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range positions {
		flat = append(flat, p[0], p[1], p[2])
		for i := 0; i < 3; i++ {
			minimum[i] = math.Min(minimum[i], float64(p[i]))
			maximum[i] = math.Max(maximum[i], float64(p[i]))
		}
	}
	position := b.accessor(b.view(f32(flat...), 34962), 5126, 4, "VEC3", map[string]any{"min": minimum, "max": maximum})
	normal := b.accessor(b.view(f32(0, 0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1), 34962), 5126, 4, "VEC3", nil)
	return map[string]any{"POSITION": position, "NORMAL": normal}
}

func (b *docBuilder) quadIndices() int {
	return b.accessor(b.view(u16(0, 1, 2, 0, 2, 3), 34963), 5123, 6, "SCALAR", nil)
}

var unitQuad = [4][3]float32{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0}}

// plainQuad is the smallest valid static model: it must pass through.
func plainQuad() *docBuilder {
	b := newDoc()
	attributes := b.quad(unitQuad)
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": b.quadIndices()}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	b.doc["scene"] = 0
	return b
}

// skinnedFigure is a Mixamo-shaped file: an Armature node scaled 0.01 holding
// two joints, a skinned quad 170 units tall (stored in centimeters, bound with
// an unscaled skeleton), and an animation. Read naively it is 100 times too
// large; baked at the rest pose it is 1.7 units tall.
func skinnedFigure() *docBuilder {
	b := newDoc()
	attributes := b.quad([4][3]float32{{-50, 0, 0}, {50, 0, 0}, {50, 170, 0}, {-50, 170, 0}})
	// vertices 0,1 follow joint 0 (hips at the origin); 2,3 follow joint 1 (head at y=100).
	joints := []byte{0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0}
	attributes["JOINTS_0"] = b.accessor(b.view(joints, 34962), 5121, 4, "VEC4", nil)
	attributes["WEIGHTS_0"] = b.accessor(b.view(f32(1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0), 34962), 5126, 4, "VEC4", nil)
	// bind pose in centimeters: joint 0 at the origin, joint 1 at y=100.
	identity := []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	second := append([]float32(nil), identity...)
	second[13] = -100
	bind := b.accessor(b.view(f32(append(append([]float32(nil), identity...), second...)...), 0), 5126, 2, "MAT4", nil)
	times := b.accessor(b.view(f32(0, 1), 0), 5126, 2, "SCALAR", map[string]any{"min": []float64{0}, "max": []float64{1}})
	rotations := b.accessor(b.view(f32(0, 0, 0, 1, 0, 0, 0.7071068, 0.7071068), 0), 5126, 2, "VEC4", nil)
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": b.quadIndices()}}}}
	b.doc["nodes"] = []any{
		map[string]any{"name": "Armature", "scale": []float64{0.01, 0.01, 0.01}, "children": []any{1}},
		map[string]any{"name": "Hips", "children": []any{2}},
		map[string]any{"name": "Head", "translation": []float64{0, 100, 0}},
		map[string]any{"name": "Body", "mesh": 0, "skin": 0},
	}
	b.doc["skins"] = []any{map[string]any{"joints": []any{1, 2}, "inverseBindMatrices": bind, "skeleton": 1}}
	b.doc["animations"] = []any{map[string]any{
		"samplers": []any{map[string]any{"input": times, "output": rotations}},
		"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 2, "path": "rotation"}}},
	}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0, 3}}}
	b.doc["scene"] = 0
	return b
}

// glbPositions reads POSITION of every primitive of a GLB the importer wrote.
func glbPositions(t *testing.T, raw []byte) [][3]float32 {
	t.Helper()
	document, bin, err := splitGLB(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc gDoc
	if err := json.Unmarshal(document, &doc); err != nil {
		t.Fatal(err)
	}
	var out [][3]float32
	for _, mesh := range doc.Meshes {
		for _, p := range mesh.Primitives {
			accessor := doc.Accessors[p.Attributes["POSITION"]]
			view := doc.BufferViews[*accessor.BufferView]
			for i := 0; i < accessor.Count; i++ {
				at := view.ByteOffset + accessor.ByteOffset + 12*i
				out = append(out, [3]float32{
					math.Float32frombits(binary.LittleEndian.Uint32(bin[at:])),
					math.Float32frombits(binary.LittleEndian.Uint32(bin[at+4:])),
					math.Float32frombits(binary.LittleEndian.Uint32(bin[at+8:])),
				})
			}
		}
	}
	_ = doc
	return out
}

func glbJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	document, _, err := splitGLB(raw)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(document, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// frameGLB frames a JSON document and a BIN chunk as a GLB, for fixtures that
// are built by hand (the importer's own writer lays its chunks out in place).
func frameGLB(document, bin []byte) []byte {
	document = append([]byte(nil), document...)
	for len(document)%4 != 0 {
		document = append(document, ' ')
	}
	bin = append([]byte(nil), bin...)
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	out := make([]byte, 12, 28+len(document)+len(bin))
	copy(out, "glTF")
	binary.LittleEndian.PutUint32(out[4:], 2)
	binary.LittleEndian.PutUint32(out[8:], uint32(28+len(document)+len(bin)))
	chunk := func(kind string, body []byte) {
		var header [8]byte
		binary.LittleEndian.PutUint32(header[:], uint32(len(body)))
		copy(header[4:], kind)
		out = append(out, header[:]...)
		out = append(out, body...)
	}
	chunk("JSON", document)
	chunk("BIN\x00", bin)
	return out
}
