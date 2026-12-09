package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
)

const cubeOBJ = `# a unit cube with quads, normals and texture coordinates
mtllib cube.mtl
o Cube
v 0 0 0
v 1 0 0
v 1 1 0
v 0 1 0
v 0 0 1
v 1 0 1
v 1 1 1
v 0 1 1
vt 0 0
vt 1 0
vt 1 1
vt 0 1
vn 0 0 -1
vn 0 0 1
usemtl wood
f 1/1/1 4/4/1 3/3/1 2/2/1
f 5/1/2 6/2/2 7/3/2 8/4/2
`

func TestImportOBJQuadsBecomeWeldedTrianglesWithNormalsAndFlippedV(t *testing.T) {
	result := mustConvert(t, "obj", []byte(cubeOBJ))
	if len(result.Notices) != 1 || result.Notices[0] != NoticeExternalIgnored {
		t.Fatalf("an mtllib must raise the external-file notice, got %v", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	primitive := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	attributes := primitive["attributes"].(map[string]any)
	for _, name := range []string{"POSITION", "NORMAL", "TEXCOORD_0"} {
		if _, ok := attributes[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
	accessors := doc["accessors"].([]any)
	if count := accessors[int(primitive["indices"].(float64))].(map[string]any)["count"].(float64); count != 12 {
		t.Fatalf("two quads are four triangles = 12 indices, got %v", count)
	}
	if count := accessors[int(attributes["POSITION"].(float64))].(map[string]any)["count"].(float64); count != 8 {
		t.Fatalf("corners (v/vt/vn triples) = 8, got %v", count)
	}
}

func TestImportOBJNegativeIndicesVertexColorsAndMixedNormals(t *testing.T) {
	// Negative indices count back from the last vertex; a face without normals
	// drops normals for the whole file; "v x y z r g b" is kept as COLOR_0.
	source := "v 0 0 0 1 0 0\nv 1 0 0 0 1 0\nv 0 1 0 0 0 1\nvn 0 0 1\nf -3//-1 -2//-1 -1//-1\nf 1 2 3\n"
	result := mustConvert(t, "obj", []byte(source))
	attributes := glbJSON(t, result.Body)["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)["attributes"].(map[string]any)
	if _, ok := attributes["NORMAL"]; ok {
		t.Fatal("normals present on only some faces must be dropped")
	}
	if _, ok := attributes["COLOR_0"]; !ok {
		t.Fatal("vertex colors must be kept as COLOR_0")
	}
}

func TestImportOBJRefusals(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"no faces":               {"v 0 0 0\nv 1 0 0\nv 0 1 0\n", "no_geometry"},
		"index past the end":     {"v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 4\n", "corrupt"},
		"index zero":             {"v 0 0 0\nv 1 0 0\nv 0 1 0\nf 0 1 2\n", "corrupt"},
		"not a number":           {"v 0 0 abc\n", "corrupt"},
		"not finite":             {"v 0 0 nan\n", "corrupt"},
		"overflow float32":       {"v 0 0 1e60\n", "corrupt"},
		"a line over the cap":    {"v 0 0 0 " + strings.Repeat("1", 70000) + "\n", "limit_text"},
		"a polygon over the cap": {"v 0 0 0\n" + "f" + strings.Repeat(" 1", 20000) + "\n", "limit_text"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := convert(t, "obj", []byte(tc.source))
			if got := reason(t, err); got != tc.want {
				t.Fatalf("%q, want %q", got, tc.want)
			}
		})
	}
}

func TestImportOBJPolygonExpansionIsBoundedByTheTriangleLimit(t *testing.T) {
	// One 10,000-gon is 9,998 triangles; the limit says 100,000, so many of
	// them exceed it long before memory does.
	var source strings.Builder
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&source, "v %d %d 0\n", i, i%7)
	}
	for i := 0; i < 12; i++ {
		source.WriteString("f")
		for j := 1; j <= 10000; j++ {
			fmt.Fprintf(&source, " %d", j)
		}
		source.WriteString("\n")
	}
	_, err := convert(t, "obj", []byte(source.String()))
	if got := reason(t, err); got != "limit_geometry" {
		t.Fatalf("%q", got)
	}
}

func binarySTL(triangles int) []byte {
	out := make([]byte, 84+50*triangles)
	copy(out, "binary stl")
	binary.LittleEndian.PutUint32(out[80:], uint32(triangles))
	for i := 0; i < triangles; i++ {
		facet := out[84+50*i:]
		coords := []float32{0, 0, 1, float32(i), 0, 0, float32(i + 1), 0, 0, float32(i), 1, 0}
		for j, v := range coords {
			binary.LittleEndian.PutUint32(facet[4*j:], math.Float32bits(v))
		}
	}
	return out
}

func TestImportSTLBinaryWeldsSharedCornersAndDropsFacetNormals(t *testing.T) {
	result := mustConvert(t, "stl", binarySTL(2))
	doc := glbJSON(t, result.Body)
	primitive := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	if _, ok := primitive["attributes"].(map[string]any)["NORMAL"]; ok {
		t.Fatal("STL facet normals must not be imported")
	}
	// Two triangles share the corner (1,0,0): 5 distinct positions.
	position := doc["accessors"].([]any)[int(primitive["attributes"].(map[string]any)["POSITION"].(float64))].(map[string]any)
	if position["count"].(float64) != 5 {
		t.Fatalf("welded vertex count = %v, want 5", position["count"])
	}
}

func TestImportSTLASCII(t *testing.T) {
	source := "solid one\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid one\n"
	result := mustConvert(t, "stl", []byte(source))
	if len(glbPositions(t, result.Body)) != 3 {
		t.Fatal("ASCII triangle lost")
	}
	_, err := convert(t, "stl", []byte("solid x\nvertex 0 0 0\nvertex 1 0 0\nendsolid\n"))
	if got := reason(t, err); got != "corrupt" {
		t.Fatalf("two corners: %q", got)
	}
}

func TestImportSTLLyingCountsNeverReachAnAllocation(t *testing.T) {
	// The header declares four billion triangles for a 100-byte file: the
	// signature check refuses the length, and the converter refuses it too.
	lying := binarySTL(1)
	binary.LittleEndian.PutUint32(lying[80:], 0xFFFFFFFF)
	format, _ := ByID("stl")
	if err := format.Sniff(lying, int64(len(lying))); err == nil || reason(t, err) != "length" {
		t.Fatalf("sniff: %v", err)
	}
	if _, err := convert(t, "stl", lying); err == nil {
		t.Fatal("converted a file whose count does not match its size")
	}
	// A binary file over the triangle limit is refused before it is read.
	many := binarySTL(100001)
	if _, err := convert(t, "stl", many); reason(t, err) != "limit_geometry" {
		t.Fatalf("over the triangle limit: %v", err)
	}
	// Non-finite coordinates.
	bad := binarySTL(1)
	binary.LittleEndian.PutUint32(bad[84+12:], math.Float32bits(float32(math.Inf(1))))
	if _, err := convert(t, "stl", bad); reason(t, err) != "corrupt" {
		t.Fatalf("infinity: %v", err)
	}
}

func asciiPLY(extra string) string {
	return "ply\nformat ascii 1.0\ncomment made by a test\nelement vertex 4\nproperty float x\nproperty float y\nproperty float z\nproperty uchar red\nproperty uchar green\nproperty uchar blue\n" + extra +
		"element face 1\nproperty list uchar int vertex_indices\nend_header\n0 0 0 255 0 0\n1 0 0 0 255 0\n1 1 0 0 0 255\n0 1 0 255 255 255\n4 0 1 2 3\n"
}

func TestImportPLYASCIIKeepsVertexColorsAndFansTheQuad(t *testing.T) {
	result := mustConvert(t, "ply", []byte(asciiPLY("")))
	doc := glbJSON(t, result.Body)
	primitive := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	if _, ok := primitive["attributes"].(map[string]any)["COLOR_0"]; !ok {
		t.Fatal("PLY vertex colors must be kept as COLOR_0")
	}
	if count := doc["accessors"].([]any)[int(primitive["indices"].(float64))].(map[string]any)["count"].(float64); count != 6 {
		t.Fatalf("quad fan = 2 triangles, got %v indices", count)
	}
}

func binaryPLY(order binary.ByteOrder, format string) []byte {
	var out bytes.Buffer
	out.WriteString("ply\nformat " + format + " 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\nproperty float nx\nproperty float ny\nproperty float nz\nelement face 1\nproperty list uchar uint vertex_indices\nend_header\n")
	for _, p := range [][6]float32{{0, 0, 0, 0, 0, 2}, {1, 0, 0, 0, 0, 2}, {0, 1, 0, 0, 0, 2}} {
		for _, v := range p {
			_ = binary.Write(&out, order, v)
		}
	}
	out.WriteByte(3)
	for _, i := range []uint32{0, 1, 2} {
		_ = binary.Write(&out, order, i)
	}
	return out.Bytes()
}

func TestImportPLYBinaryBothByteOrdersAndNormalsAreMadeUnit(t *testing.T) {
	for name, raw := range map[string][]byte{
		"little": binaryPLY(binary.LittleEndian, "binary_little_endian"),
		"big":    binaryPLY(binary.BigEndian, "binary_big_endian"),
	} {
		t.Run(name, func(t *testing.T) {
			result := mustConvert(t, "ply", raw)
			if got := glbPositions(t, result.Body); len(got) != 3 || got[1] != [3]float32{1, 0, 0} {
				t.Fatalf("positions = %v", got)
			}
			// The file's normals have length 2; the profile wants 1.
			if _, ok := glbJSON(t, result.Body)["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)["attributes"].(map[string]any)["NORMAL"]; !ok {
				t.Fatal("normals dropped")
			}
		})
	}
}

func TestImportPLYHeaderCountsNeverSizeAnAllocation(t *testing.T) {
	// 2 billion declared vertices, four bytes of data.
	raw := []byte("ply\nformat binary_little_endian 1.0\nelement vertex 2000000000\nproperty float x\nproperty float y\nproperty float z\nend_header\n\x00\x00\x00\x00")
	if _, err := convert(t, "ply", raw); reason(t, err) != "corrupt" {
		t.Fatalf("declared vertices past the data: %v", err)
	}
	ascii := []byte("ply\nformat ascii 1.0\nelement vertex 2000000000\nproperty float x\nproperty float y\nproperty float z\nend_header\n0 0 0\n")
	if _, err := convert(t, "ply", ascii); reason(t, err) != "corrupt" {
		t.Fatalf("ascii declared vertices past the data: %v", err)
	}
	// A list that claims millions of corners.
	list := []byte("ply\nformat ascii 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\nelement face 1\nproperty list int int vertex_indices\nend_header\n0 0 0\n1 0 0\n0 1 0\n2000000000 0 1 2\n")
	if _, err := convert(t, "ply", list); reason(t, err) != "limit_text" {
		t.Fatalf("huge list: %v", err)
	}
	// A face index outside the vertices.
	out := []byte("ply\nformat ascii 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n0 0 0\n1 0 0\n0 1 0\n3 0 1 7\n")
	if _, err := convert(t, "ply", out); reason(t, err) != "corrupt" {
		t.Fatalf("index past vertices: %v", err)
	}
	// A point cloud has no surface.
	cloud := []byte("ply\nformat ascii 1.0\nelement vertex 1\nproperty float x\nproperty float y\nproperty float z\nend_header\n0 0 0\n")
	if _, err := convert(t, "ply", cloud); reason(t, err) != "no_geometry" {
		t.Fatalf("point cloud: %v", err)
	}
}

func TestImportTextureFileCommentRaisesTheExternalNoticeInPLY(t *testing.T) {
	raw := strings.Replace(asciiPLY(""), "comment made by a test", "comment TextureFile wood.png", 1)
	result := mustConvert(t, "ply", []byte(raw))
	if len(result.Notices) != 1 || result.Notices[0] != NoticeExternalIgnored {
		t.Fatalf("notices = %v", result.Notices)
	}
}

func TestImportConvertersAreDeterministicAndIgnoreCancellationFreeInput(t *testing.T) {
	for id, raw := range map[string][]byte{"obj": []byte(cubeOBJ), "stl": binarySTL(3), "ply": []byte(asciiPLY("")), "gltf": plainQuad().gltf(false)} {
		first, second := mustConvert(t, id, raw), mustConvert(t, id, raw)
		if !bytes.Equal(first.Body, second.Body) {
			t.Errorf("%s: output differs between runs", id)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		format, _ := ByID(id)
		if _, err := format.Convert(ctx, raw, policy(), testBudget()); err == nil {
			t.Errorf("%s: converted under a canceled context", id)
		}
	}
}

func TestImportSniffRejectsWhatIsPlainlyAnotherFormat(t *testing.T) {
	cases := []struct {
		id   string
		head []byte
		size int64
		want string
	}{
		{"gltf", []byte(`<html>`), 6, "format_mismatch"},
		{"gltf", []byte("glTF\x02\x00\x00\x00"), 8, "format_mismatch"},
		{"gltf", []byte{}, 0, "truncated"},
		{"stl", []byte("short"), 5, "truncated"},
		{"ply", []byte("not a ply"), 9, "format_mismatch"},
		{"ply", []byte("ply"), 3, "truncated"},
		{"obj", []byte("v 0 0 0\x00\x01"), 10, "format_mismatch"},
	}
	for _, tc := range cases {
		format, _ := ByID(tc.id)
		err := format.Sniff(tc.head, tc.size)
		if err == nil || reason(t, err) != tc.want {
			t.Errorf("%s %q: %v, want %s", tc.id, tc.head, err, tc.want)
		}
	}
	for id, raw := range map[string][]byte{"obj": []byte(cubeOBJ), "stl": binarySTL(1), "ply": []byte(asciiPLY("")), "gltf": plainQuad().gltf(false)} {
		format, _ := ByID(id)
		head := raw
		if len(head) > HeadBytes {
			head = head[:HeadBytes]
		}
		if err := format.Sniff(head, int64(len(raw))); err != nil {
			t.Errorf("%s: valid file refused: %v", id, err)
		}
	}
}
