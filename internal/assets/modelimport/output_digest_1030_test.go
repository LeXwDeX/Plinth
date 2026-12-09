package modelimport

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// Reducing the converters' memory (#1030) must not change one output byte. The
// digests below were taken from the converters before the change, over inputs
// that exercise every path of the writer: 16- and 32-bit indices, every
// attribute, several primitives, images, textures and samplers, mesh formats
// with and without optional attributes, quads cut into fans. The inputs use
// only values whose arithmetic is exact (integer-length normals, divisions by
// powers of ten), so the digests hold on every CPU architecture.

type digestFixture struct {
	name, format string
	raw          []byte
}

// withMotion makes a document fail the strict static profile (an animation), so
// the GLB converter rewrites it instead of passing it through.
func withMotion(b *docBuilder) *docBuilder {
	times := b.accessor(b.view(f32(0, 1), 0), 5126, 2, "SCALAR", map[string]any{"min": []float64{0}, "max": []float64{1}})
	moves := b.accessor(b.view(f32(0, 0, 0, 1, 0, 0), 0), 5126, 2, "VEC3", nil)
	b.doc["animations"] = []any{map[string]any{
		"samplers": []any{map[string]any{"input": times, "output": moves}},
		"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 0, "path": "translation"}}},
	}}
	return b
}

// bigMeshGLB has 70,000 vertices (32-bit indices), a second primitive written
// as a triangle strip with a texture, and the attribute set of a rich export.
func bigMeshGLB() []byte {
	const vertices, triangles = 70000, 60000
	var positions, normals, tangents, uvs, colors4, colors3 []float32
	for i := 0; i < vertices; i++ {
		positions = append(positions, float32(i%1000)/1000, float32(i/1000)/100, float32(i%7))
		normals = append(normals, 0, 3, 4)
		tangents = append(tangents, 1, 0, 0, -1)
		uvs = append(uvs, float32(i%1000)/1000, float32(i/1000)/100)
		colors4 = append(colors4, float32(i%10)/10, float32(i%5)/5, 1, 0.5)
		colors3 = append(colors3, 0.25, float32(i%4)/4, 0.75)
	}
	var indices []byte
	for k := 0; k < triangles; k++ {
		indices = binary.LittleEndian.AppendUint32(indices, uint32((3*k)%vertices))
		indices = binary.LittleEndian.AppendUint32(indices, uint32((3*k+1)%vertices))
		indices = binary.LittleEndian.AppendUint32(indices, uint32((3*k+2)%vertices))
	}
	b := newDoc()
	attributes := map[string]any{
		"POSITION":   b.accessor(b.view(f32(positions...), 34962), 5126, vertices, "VEC3", nil),
		"NORMAL":     b.accessor(b.view(f32(normals...), 34962), 5126, vertices, "VEC3", nil),
		"TANGENT":    b.accessor(b.view(f32(tangents...), 34962), 5126, vertices, "VEC4", nil),
		"TEXCOORD_0": b.accessor(b.view(f32(uvs...), 34962), 5126, vertices, "VEC2", nil),
		"COLOR_0":    b.accessor(b.view(f32(colors4...), 34962), 5126, vertices, "VEC4", nil),
		"COLOR_1":    b.accessor(b.view(f32(colors3...), 34962), 5126, vertices, "VEC3", nil),
	}
	first := map[string]any{"attributes": attributes, "indices": b.accessor(b.view(indices, 34963), 5125, 3*triangles, "SCALAR", nil), "material": 0}
	quad := b.quad(unitQuad)
	quad["TEXCOORD_0"] = b.accessor(b.view(f32(0, 0, 1, 0, 1, 1, 0, 1), 34962), 5126, 4, "VEC2", nil)
	strip := map[string]any{"attributes": quad, "mode": 5, "indices": b.accessor(b.view(u16(0, 1, 3, 2), 34963), 5123, 4, "SCALAR", nil), "material": 1}
	image := b.view(pngBytes(), 0)
	b.doc["images"] = []any{map[string]any{"bufferView": image, "mimeType": "image/png"}}
	b.doc["samplers"] = []any{map[string]any{"magFilter": 9729, "minFilter": 9987, "wrapS": 33071}}
	b.doc["textures"] = []any{map[string]any{"source": 0, "sampler": 0}}
	b.doc["materials"] = []any{
		map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorFactor": []float64{0.5, 0.25, 1, 1}, "metallicFactor": 0.5}, "doubleSided": true, "alphaMode": "MASK", "alphaCutoff": 0.25},
		map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}, "emissiveFactor": []float64{0.5, 0, 0}},
	}
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{first, strip}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0, "translation": []float64{1, 2, 3}, "children": []any{1}}, map[string]any{"mesh": 0, "scale": []float64{2, 2, 2}}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	b.doc["scene"] = 0
	return withMotion(b).glb()
}

func texturedMotionGLB() []byte {
	b := texturedQuad(func(material, texture map[string]any, b *docBuilder) {
		texture["sampler"] = 0
		b.doc["samplers"] = []any{map[string]any{"magFilter": 9728, "wrapT": 33648}}
		material["emissiveFactor"] = []float64{0, 0.5, 0}
	})
	return withMotion(b).glb()
}

func bigOBJ(withUV, withColor bool) []byte {
	var out strings.Builder
	const count = 70000
	for i := 0; i < count; i++ {
		fmt.Fprintf(&out, "v %.3f %.2f %d", float64(i%1000)/1000, float64(i/1000)/100, i%7)
		if withColor {
			fmt.Fprintf(&out, " %.1f %.1f %d", float64(i%10)/10, float64(i%5)/5, 1)
		}
		out.WriteString("\n")
	}
	for i := 0; i < count && withUV; i++ {
		fmt.Fprintf(&out, "vt %.3f %.3f\n", float64(i%1000)/1000, float64(i/1000)/100)
	}
	out.WriteString("vn 0 0 5\nvn 3 4 0\n")
	for f := 0; f < 20000; f++ {
		a, b, c := (3*f)%count+1, (3*f+1)%count+1, (3*f+2)%count+1
		uv := func(i int) string {
			if withUV {
				return fmt.Sprint(i)
			}
			return ""
		}
		if f%5 == 0 {
			d := (3*f+3)%count + 1
			fmt.Fprintf(&out, "f %d/%s/1 %d/%s/2 %d/%s/1 %d/%s/2\n", a, uv(a), b, uv(b), c, uv(c), d, uv(d))
			continue
		}
		fmt.Fprintf(&out, "f %d/%s/1 %d/%s/2 %d/%s/1\n", a, uv(a), b, uv(b), c, uv(c))
	}
	return []byte(out.String())
}

func bigSTL() []byte {
	const triangles = 30000
	out := make([]byte, 84+50*triangles)
	binary.LittleEndian.PutUint32(out[80:], triangles)
	for i := 0; i < triangles; i++ {
		facet := out[84+50*i:]
		coords := []float32{0, 0, 1, float32(i % 177), float32(i / 177), 0, float32(i%177 + 1), float32(i / 177), 0, float32(i % 177), float32(i/177 + 1), 1}
		for j, v := range coords {
			binary.LittleEndian.PutUint32(facet[4*j:], math.Float32bits(v))
		}
	}
	return out
}

// bigPLY has 70,000 vertices with normals and RGBA colors, binary little
// endian, quads and triangles.
func bigPLY(order binary.AppendByteOrder, format string) []byte {
	const vertices, faces = 70000, 20000
	var out strings.Builder
	out.WriteString("ply\nformat " + format + " 1.0\nelement vertex 70000\n")
	for _, p := range []string{"float x", "float y", "float z", "float nx", "float ny", "float nz", "uchar red", "uchar green", "uchar blue", "uchar alpha"} {
		out.WriteString("property " + p + "\n")
	}
	out.WriteString("element face 20000\nproperty list uchar int vertex_index\nend_header\n")
	body := []byte(out.String())
	for i := 0; i < vertices; i++ {
		for _, v := range []float32{float32(i%1000) / 1000, float32(i/1000) / 100, float32(i % 7), 0, 3, 4} {
			body = order.AppendUint32(body, math.Float32bits(v))
		}
		body = append(body, byte(i), byte(i>>4), byte(i>>8), 200)
	}
	for f := 0; f < faces; f++ {
		if f%4 == 0 {
			body = append(body, 4)
			for k := 0; k < 4; k++ {
				body = order.AppendUint32(body, uint32((3*f+k)%vertices))
			}
			continue
		}
		body = append(body, 3)
		for k := 0; k < 3; k++ {
			body = order.AppendUint32(body, uint32((3*f+k)%vertices))
		}
	}
	return body
}

func digestFixtures() []digestFixture {
	return []digestFixture{
		{"glb-big-mesh", "glb", bigMeshGLB()},
		{"glb-textured-motion", "glb", texturedMotionGLB()},
		{"gltf-base64", "gltf", plainQuad().gltf(false)},
		{"gltf-textured", "gltf", texturedQuad(nil).gltf(false)},
		{"obj-cube", "obj", []byte(cubeOBJ)},
		{"obj-big-uv-normals", "obj", bigOBJ(true, false)},
		{"obj-big-colors-no-uv", "obj", bigOBJ(false, true)},
		// The first vertices have no color: they are white, the later ones keep theirs.
		{"obj-late-colors", "obj", []byte("v 0 0 0\nv 1 0 0\nv 0 1 0 0.5 0.25 2\nv 1 1 0 -1 0.75 0\nf 1 2 3\nf 2 4 3\n")},
		// "v", "v/t", "v//n" and "v/t/n" corners, trailing slashes, negative indices.
		{"obj-corner-forms", "obj", []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nv 1 1 0\nvt 0 0\nvt 1 0\nvt 0 1\nvn 0 0 1\n" +
			"f 1/1/1 2/2/1 3/3/1\nf 2// 4// 3//\nf 1/ 2/ 3/\nf -4/-3/-1 -3/-2/-1 -2/-1/-1\n")},
		{"stl-binary", "stl", binarySTL(3)},
		{"stl-big", "stl", bigSTL()},
		{"stl-ascii", "stl", []byte("solid one\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid one\n")},
		{"ply-ascii-colors", "ply", []byte(asciiPLY(""))},
		{"ply-binary-le", "ply", binaryPLY(binary.LittleEndian, "binary_little_endian")},
		{"ply-binary-be", "ply", binaryPLY(binary.BigEndian, "binary_big_endian")},
		{"ply-big-le", "ply", bigPLY(binary.LittleEndian, "binary_little_endian")},
		{"ply-big-be", "ply", bigPLY(binary.BigEndian, "binary_big_endian")},
	}
}

var goldenOutputDigests = map[string]string{
	"glb-big-mesh":         "1839647e248f0dfdbe878a52baa7dcfc8f93a573efaea6671b00c112ff70d2c9 len=6042728 notices=[import_ignored_motion]",
	"glb-textured-motion":  "06a8fa8ee0598a353016097df4d01fa660a784f2390d19310f1eb1dbe67088d4 len=1344 notices=[import_ignored_motion]",
	"gltf-base64":          "54b649f46a4f1632d1245f4c2e5e4d7aa9a449d9632e00eabdfd4177a5670215 len=796 notices=[]",
	"gltf-textured":        "50f16a67b127d74fb90f44b496e8db63ee0593a4381af00fd6420397fa05fefe len=1260 notices=[]",
	"obj-cube":             "b9c732b6c36546ed50f487d3fca886cdfde5106dc9a34a074da64826cd6bc34b len=1108 notices=[import_external_ignored]",
	"obj-big-uv-normals":   "856c5420e17fa8a1288e968bc3f610b249b6cc806e113818450b3402a9784e99 len=2192908 notices=[]",
	"obj-late-colors":      "58c7401704edc12a17bbeca5f5ca821dcbecaed198e7b2cf3db15cb15422a6f0 len=796 notices=[]",
	"obj-corner-forms":     "7f3489f840a5b7daa09a6c2c81f456a92b0ccd76e81b12951000bcd69ebb11fc len=664 notices=[]",
	"obj-big-colors-no-uv": "05b9dc4e9305762540260a84e4ed4872c805b9e52c26ca5b4d85a05c7eaca051 len=2448904 notices=[]",
	"stl-binary":           "7f5529dc557b6bf030af0407be61003b06b329515f529ed570d2de9afbe4666e len=656 notices=[]",
	"stl-big":              "e3b7dde6572de61fd605f607ae06f6bb1c7f5172aabad19bf51462730af78c3b len=902620 notices=[]",
	"stl-ascii":            "8bfd6fa92797180837177eebc2cedebf76bda3be267c71ef209a99035c0151d4 len=596 notices=[]",
	"ply-ascii-colors":     "844f597f600778d81cbdf61796eb9c21d10b672cf0f935781faf0bc4bf67eb4b len=796 notices=[]",
	"ply-binary-le":        "8b1551ceec072260dcbc1f222266e69b642e2a72eb22d1078e214fcbb3da0eba len=764 notices=[]",
	"ply-binary-be":        "8b1551ceec072260dcbc1f222266e69b642e2a72eb22d1078e214fcbb3da0eba len=764 notices=[]",
	"ply-big-le":           "05be36bcfccb268afe0a03e81ee4ef7477fbc44923e0d05353d8cf121d28a1eb len=2950904 notices=[]",
	"ply-big-be":           "05be36bcfccb268afe0a03e81ee4ef7477fbc44923e0d05353d8cf121d28a1eb len=2950904 notices=[]",
}

func TestImportOutputBytesAreUnchangedByMemoryWork(t *testing.T) {
	printing := os.Getenv("PLINTH_PRINT_DIGESTS") != ""
	for _, fixture := range digestFixtures() {
		t.Run(fixture.name, func(t *testing.T) {
			result := mustConvert(t, fixture.format, fixture.raw)
			if fixture.format == "glb" && string(result.Body) == string(fixture.raw) {
				t.Fatal("the fixture passed through: it does not exercise the writer")
			}
			sum := sha256.Sum256(result.Body)
			got := fmt.Sprintf("%s len=%d notices=%v", hex.EncodeToString(sum[:]), len(result.Body), result.Notices)
			if printing {
				fmt.Printf("DIGEST %q: %q,\n", fixture.name, got)
				return
			}
			if want := goldenOutputDigests[fixture.name]; got != want {
				t.Fatalf("output changed:\n got  %s\n want %s", got, want)
			}
		})
	}
}
