package modelimport

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"runtime"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/modelinspect"
)

// skinnedTetra is a closed, outward-wound tetrahedron skinned to two joints of
// an armature. The vertex at index 3 is weighted to joint 1, the rest to joint
// 0. Every knob a real exporter turns is a parameter so the bake can be
// compared with what the platform inspector (modelinspect/pose.go) shows.
type tetraCase struct {
	armature map[string]any // Armature node TRS
	body     []float64      // translation of the skinned node (ignored by glTF skinning)
	head     []float64      // translation of joint 1 (its rest pose may differ from bind)
	weights  []float32      // 4 VEC4 weights; nil = joint 0 for 0..2, joint 1 for 3
	bind     []float32      // 2 MAT4 inverse bind matrices; nil = identity, -1y for joint 1
	tangents bool           // add NORMAL (+z) and TANGENT (+x, w = 1) to every vertex
}

func skinnedTetra(c tetraCase) []byte {
	b := newDoc()
	positions := b.accessor(b.view(f32(0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1), 34962), 5126, 4, "VEC3",
		map[string]any{"min": []float64{0, 0, 0}, "max": []float64{1, 1, 1}})
	// Outward winding seen from outside: (0,2,1) z=0 face, (0,1,3) y=0, (0,3,2) x=0, (1,2,3) slanted.
	indices := b.accessor(b.view(u16(0, 2, 1, 0, 1, 3, 0, 3, 2, 1, 2, 3), 34963), 5123, 12, "SCALAR", nil)
	joints := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0}
	weights := c.weights
	if weights == nil {
		weights = []float32{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0}
	}
	bind := c.bind
	if bind == nil {
		bind = []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, -1, 0, 1}
	}
	attributes := map[string]any{
		"POSITION":  positions,
		"JOINTS_0":  b.accessor(b.view(joints, 34962), 5121, 4, "VEC4", nil),
		"WEIGHTS_0": b.accessor(b.view(f32(weights...), 34962), 5126, 4, "VEC4", nil),
	}
	if c.tangents {
		attributes["NORMAL"] = b.accessor(b.view(f32(0, 0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1), 34962), 5126, 4, "VEC3", nil)
		attributes["TANGENT"] = b.accessor(b.view(f32(1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1), 34962), 5126, 4, "VEC4", nil)
	}
	ibm := b.accessor(b.view(f32(bind...), 0), 5126, 2, "MAT4", nil)
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": indices}}}}
	armature := map[string]any{"name": "Armature", "children": []any{1}}
	for k, v := range c.armature {
		armature[k] = v
	}
	head := c.head
	if head == nil {
		head = []float64{0, 1, 0}
	}
	body := map[string]any{"name": "Body", "mesh": 0, "skin": 0}
	if c.body != nil {
		body["translation"] = c.body
	}
	b.doc["nodes"] = []any{armature, map[string]any{"name": "Hips", "children": []any{2}}, map[string]any{"name": "Head", "translation": head}, body}
	b.doc["skins"] = []any{map[string]any{"joints": []any{1, 2}, "inverseBindMatrices": ibm}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0, 3}}}
	b.doc["scene"] = 0
	return b.finish().glb()
}

// TestImportAccessorCountsAreBackedBeforeAllocation: a few hundred bytes of
// JSON must not size a large slice. An accessor without a bufferView (all
// zeros) is bounded by what a static model can hold, and one with a bufferView
// is checked against the bytes of that view, both before decoding.
func TestImportAccessorCountsAreBackedBeforeAllocation(t *testing.T) {
	elements := int(max(policy().Limits.MaxVertices, 3*policy().Limits.MaxTriangles))
	bufferless := skinnedFigure()
	ibm := bufferless.accessors[bufferless.doc["skins"].([]any)[0].(map[string]any)["inverseBindMatrices"].(int)].(map[string]any)
	delete(ibm, "bufferView")
	ibm["count"] = elements
	short := plainQuad()
	position := short.accessors[0].(map[string]any)
	position["count"] = elements
	delete(position, "min")
	delete(position, "max")
	for name, raw := range map[string][]byte{"bufferless MAT4": bufferless.glb(), "short view": short.glb()} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			_, err := convert(t, "glb", raw)
			runtime.ReadMemStats(&after)
			if got := reason(t, err); got != "limit_geometry" && got != "corrupt" {
				t.Fatalf("reason = %q", got)
			}
			if grown := after.TotalAlloc - before.TotalAlloc; grown > 2<<20 {
				t.Fatalf("refusal allocated %d bytes; the count must be bounded before the slice is made", grown)
			}
		})
	}
}

// TestImportTextFormatEdgeCases: a binary PLY NaN is a broken file (not an
// "output invalid" from the final check), and the one-component "vt u" form
// OBJ allows imports with v = 0.
func TestImportTextFormatEdgeCases(t *testing.T) {
	var ply bytes.Buffer
	ply.WriteString("ply\nformat binary_little_endian 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n")
	for _, v := range []float32{float32(math.NaN()), 0, 0, 1, 0, 0, 0, 1, 0} {
		_ = binaryWrite(&ply, math.Float32bits(v))
	}
	ply.WriteByte(3)
	for _, i := range []uint32{0, 1, 2} {
		_ = binaryWrite(&ply, i)
	}
	if _, err := convert(t, "ply", ply.Bytes()); reason(t, err) != "corrupt" {
		t.Fatalf("binary NaN: %q, want corrupt", reason(t, err))
	}
	result := mustConvert(t, "obj", []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nvt 0.25\nvt 0.5\nvt 0.75\nf 1/1 2/2 3/3\n"))
	if _, ok := glbJSON(t, result.Body)["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)["attributes"].(map[string]any)["TEXCOORD_0"]; !ok {
		t.Fatal(`"vt u" texture coordinates dropped`)
	}
}

func binaryWrite(b *bytes.Buffer, v uint32) error {
	return binary.Write(b, binary.LittleEndian, v)
}

func inspectGLB(t *testing.T, raw []byte) modelinspect.Report {
	t.Helper()
	model, err := modelinspect.Parse(bytes.NewReader(raw), int64(len(raw)), modelinspect.DefaultLimits())
	if err != nil {
		t.Fatalf("modelinspect.Parse: %v", err)
	}
	return modelinspect.Inspect(model, modelinspect.InspectOptions{})
}

// TestImportSkinBakeMatchesThePlatformInspector pins the bake to pose.go: the
// imported static model has the same world bounding box and the same winding
// (inside-out or not) as the inspector computes for the skinned source.
func TestImportSkinBakeMatchesThePlatformInspector(t *testing.T) {
	zeros := make([]float32, 32)
	cases := map[string]tetraCase{
		"rest":                {},
		"centimeter skeleton": {armature: map[string]any{"scale": []float64{0.01, 0.01, 0.01}}},
		"rotated skeleton":    {armature: map[string]any{"rotation": []float64{-0.7071068, 0, 0, 0.7071068}}},
		"not at rest":         {head: []float64{0.3, 1.5, -0.2}, armature: map[string]any{"scale": []float64{0.01, 0.01, 0.01}}},
		"mirrored skeleton":   {armature: map[string]any{"scale": []float64{-1, 1, 1}}},
		"moved skinned node":  {body: []float64{0, 5, 0}, head: []float64{0, 2, 0}},
		"zero-weight vertex": {body: []float64{0, 5, 0}, head: []float64{0, 2, 0},
			weights: []float32{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0}},
		"singular inverse bind": {body: []float64{0, 5, 0}, bind: zeros},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			raw := skinnedTetra(c)
			want := inspectGLB(t, raw)
			result := mustConvert(t, "glb", raw)
			got := inspectGLB(t, result.Body)
			if len(got.Skins) != 0 || len(got.Animations) != 0 {
				t.Fatalf("result still skinned: %+v", got.Skins)
			}
			for axis := 0; axis < 3; axis++ {
				scale := math.Max(1e-3, math.Abs(want.BBox.Size[axis]))
				if math.Abs(got.BBox.Min[axis]-want.BBox.Min[axis]) > 1e-5*math.Max(1, scale) ||
					math.Abs(got.BBox.Max[axis]-want.BBox.Max[axis]) > 1e-5*math.Max(1, scale) {
					t.Fatalf("bbox = %v..%v, inspector shows %v..%v", got.BBox.Min, got.BBox.Max, want.BBox.Min, want.BBox.Max)
				}
			}
			if got.Topology.InsideOut != want.Topology.InsideOut {
				t.Fatalf("inside_out = %v, inspector shows %v (winding not flipped with the mirror)", got.Topology.InsideOut, want.Topology.InsideOut)
			}
		})
	}
}

// TestImportMirroredBakeFlipsTangentHandedness: a mirroring pose turns the
// tangent frame inside out as well as the winding, so the baked tangent's w
// (bitangent sign) is negated; an unmirrored bake keeps it.
func TestImportMirroredBakeFlipsTangentHandedness(t *testing.T) {
	for name, want := range map[string]float32{"rest": 1, "mirrored": -1} {
		c := tetraCase{tangents: true}
		if want < 0 {
			c.armature = map[string]any{"scale": []float64{-1, 1, 1}}
		}
		result := mustConvert(t, "glb", skinnedTetra(c))
		document, bin, err := splitGLB(result.Body)
		if err != nil {
			t.Fatal(err)
		}
		var doc gDoc
		if err := json.Unmarshal(document, &doc); err != nil {
			t.Fatal(err)
		}
		index, ok := doc.Meshes[0].Primitives[0].Attributes["TANGENT"]
		if !ok {
			t.Fatalf("%s: TANGENT dropped", name)
		}
		accessor := doc.Accessors[index]
		view := doc.BufferViews[*accessor.BufferView]
		for i := 0; i < accessor.Count; i++ {
			w := math.Float32frombits(binary.LittleEndian.Uint32(bin[view.ByteOffset+accessor.ByteOffset+16*i+12:]))
			if w != want {
				t.Fatalf("%s: tangent %d w = %v, want %v", name, i, w, want)
			}
		}
	}
}

// TestImportStripExpansionIsBoundedBeforeTheListIsBuilt: a strip (or fan) of
// one-byte indices expands to three indices per triangle. Its triangle count is
// checked against the limit before the expanded list is allocated, so a small
// file cannot make the expansion allocate past what the limit allows.
func TestImportStripExpansionIsBoundedBeforeTheListIsBuilt(t *testing.T) {
	count := int(3 * policy().Limits.MaxTriangles)
	expanded := uint64(3 * (count - 2) * 4)
	for _, mode := range []int{5, 6} {
		b := newDoc()
		attributes := b.quad(unitQuad)
		strip := make([]byte, count)
		for i := range strip {
			strip[i] = byte(i % 4)
		}
		indices := b.accessor(b.view(strip, 34963), 5121, count, "SCALAR", nil)
		b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": indices, "mode": mode}}}}
		b.doc["nodes"] = []any{map[string]any{"mesh": 0}}
		b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
		raw := b.glb()
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err := convert(t, "glb", raw)
		runtime.ReadMemStats(&after)
		if got := reason(t, err); got != "limit_geometry" {
			t.Fatalf("mode %d: reason = %q", mode, got)
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown >= expanded {
			t.Fatalf("mode %d: refusal allocated %d bytes, as much as the expansion (%d)", mode, grown, expanded)
		}
	}
}
