package modelimport

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
)

// Peak-memory measurement of the import converters (#1030). It is a manual
// harness, not a regression: the cases are programmatic worst cases at the
// default profile limits, generated to a file by one process and converted by
// another, so the figure is the converter's own peak (the whole source read in
// included) and not the generator's garbage:
//
//	go test -c -o /tmp/modelimport.test ./internal/assets/modelimport
//	PLINTH_IMPORT_PEAK_DIR=/tmp/peak PLINTH_IMPORT_PEAK_CASE=glb PLINTH_IMPORT_PEAK_MODE=gen /tmp/modelimport.test -test.run TestMeasureImportPeak1030
//	PLINTH_IMPORT_PEAK_DIR=/tmp/peak PLINTH_IMPORT_PEAK_CASE=glb /usr/bin/time -l /tmp/modelimport.test -test.run TestMeasureImportPeak1030
//
// The cases are glb, obj, stl, ply-over (output over the profile's byte limit,
// refused) and ply-ok, then two hostile GLBs: hostile-color (30 COLOR_n sets of
// one million vertices sharing one accessor) and hostile-skin (8 JOINTS_n and
// WEIGHTS_n sets of one million vertices sharing their accessors).
var peakCases = map[string]struct{ format, file string }{
	"glb": {"glb", "glb.glb"}, "obj": {"obj", "obj.obj"}, "stl": {"stl", "stl.stl"},
	"ply-over": {"ply", "ply-over.ply"}, "ply-ok": {"ply", "ply-ok.ply"},
	"hostile-color": {"glb", "hostile-color.glb"}, "hostile-skin": {"glb", "hostile-skin.glb"},
	"fbx": {"fbx", "fbx.fbx"}, "fbx-animated": {"fbx", "fbx-animated.fbx"}, "fbx-deflate": {"fbx", "fbx-deflate.fbx"}, "fbx-ascii": {"fbx", "fbx-ascii.fbx"},
}

// importPolicy and importBudget are the values the default Schema declares for
// the import Offering (static-glb-v1 upload profile, provider_options).
func importPolicy() modelinput.Policy {
	return modelinput.Policy{ProfileID: modelinput.ProfileID, Revision: modelinput.ProfileRevision, Limits: modelinput.Limits{
		MaxBytes: 104857600, MaxJSONBytes: 8388608, MaxDepth: 64, MaxElements: 1000000,
		MaxVertices: 3000000, MaxTriangles: 4000000, MaxNodes: 10000, MaxWork: 1073741824,
		MaxImagePixels: 33554432, MaxTotalImagePixels: 134217728}}
}

func importBudget() Budget {
	budget := Budget{MaxWork: 134217728, MaxTextLine: 65536, MaxFaceVertices: 16384, MaxPLYHeaderItems: 64, MaxSkinSets: 8, MaxFBXMemoryPages: 24576}
	if pages, err := strconv.Atoi(os.Getenv("PLINTH_IMPORT_PEAK_PAGES")); err == nil {
		budget.MaxFBXMemoryPages = int64(pages)
	}
	return budget
}

func TestMeasureImportPeak1030(t *testing.T) {
	dir, name := os.Getenv("PLINTH_IMPORT_PEAK_DIR"), os.Getenv("PLINTH_IMPORT_PEAK_CASE")
	if dir == "" || name == "" {
		t.Skip("manual measurement: set PLINTH_IMPORT_PEAK_DIR and PLINTH_IMPORT_PEAK_CASE")
	}
	c, ok := peakCases[name]
	if !ok {
		t.Fatalf("unknown case %q", name)
	}
	path := filepath.Join(dir, c.file)
	if os.Getenv("PLINTH_IMPORT_PEAK_MODE") == "gen" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		w := bufio.NewWriterSize(file, 1<<20)
		switch name {
		case "glb":
			writePeakGLB(w)
		case "obj":
			writePeakOBJ(w)
		case "stl":
			writePeakSTL(w)
		case "ply-over":
			writePeakPLY(w, 3000000, 1000000)
		case "ply-ok":
			writePeakPLY(w, 2000000, 1500000)
		case "hostile-color":
			w.Write(hostileColorGLB())
		case "hostile-skin":
			w.Write(hostileSkinGLB())
		case "fbx-animated":
			// A skinned cube whose animation curve has 8 million keys: the motion the
			// importer ignores is most of the file.
			w.Write(fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, ZUp: true, AnimKeys: 8_000_000}))
		case "fbx", "fbx-deflate", "fbx-ascii":
			mode := map[string]string{"fbx": "binary", "fbx-deflate": "deflate", "fbx-ascii": "ascii"}[name]
			raw, _ := fbxfixture.BigGrid(100<<20, mode)
			w.Write(raw)
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}
	// PLINTH_IMPORT_PEAK_PAR conversions run at once in this one process, the way
	// an Offering's max_concurrent slots do.
	slots := 1
	if v, err := strconv.Atoi(os.Getenv("PLINTH_IMPORT_PEAK_PAR")); err == nil && v > 1 {
		slots = v
	}
	format, _ := ByID(c.format)
	results := make([]Result, slots)
	errs := make([]error, slots)
	readErrs := make([]error, slots)
	var size int64
	var wg sync.WaitGroup
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, err := os.ReadFile(path)
			if err != nil {
				readErrs[i] = err
				return
			}
			atomic.StoreInt64(&size, int64(len(raw)))
			results[i], errs[i] = format.Convert(context.Background(), raw, importPolicy(), importBudget())
		}()
	}
	wg.Wait()
	// A sample that cannot be read (not generated yet) is a harness error, not
	// a refusal to print next to a peak.
	for _, err := range readErrs {
		if err != nil {
			t.Fatal(err)
		}
	}
	result, err := results[0], errs[0]
	digest := sha256.Sum256(result.Body)
	var usage syscall.Rusage
	if e := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); e != nil {
		t.Fatal(e)
	}
	peak := float64(usage.Maxrss)
	if runtime.GOOS != "darwin" {
		peak *= 1024
	}
	reasonText := "none"
	if err != nil {
		reasonText = RefusalOf(err).Reason
	}
	fmt.Printf("PEAK case=%s slots=%d source=%.1fMiB output=%.1fMiB sha256=%s refusal=%s maxrss=%.0fMiB\n",
		name, slots, float64(size)/(1<<20), float64(len(result.Body))/(1<<20), hex.EncodeToString(digest[:]), reasonText, peak/(1<<20))
}

func putF32(w *bufio.Writer, v float32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], math.Float32bits(v))
	w.Write(b[:])
}

func putU32(w *bufio.Writer, v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	w.Write(b[:])
}

// writePeakGLB writes a 92 MiB GLB (1.9 million vertices with normals and
// texture coordinates, 3 million triangles) with an animation, so it does not
// pass static-glb-v1 as it is and goes through the stripping converter.
func writePeakGLB(w *bufio.Writer) {
	const vertices, triangles = 1900000, 3000000
	positions, normals, uvs, indices := vertices*12, vertices*12, vertices*8, triangles*12
	animation := 8 + 24
	bin := positions + normals + uvs + indices + animation
	document := fmt.Sprintf(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":0}],`+
		`"meshes":[{"primitives":[{"attributes":{"POSITION":0,"NORMAL":1,"TEXCOORD_0":2},"indices":3}]}],`+
		`"accessors":[{"bufferView":0,"componentType":5126,"count":%d,"type":"VEC3"},{"bufferView":1,"componentType":5126,"count":%d,"type":"VEC3"},`+
		`{"bufferView":2,"componentType":5126,"count":%d,"type":"VEC2"},{"bufferView":3,"componentType":5125,"count":%d,"type":"SCALAR"},`+
		`{"bufferView":4,"componentType":5126,"count":2,"type":"SCALAR"},{"bufferView":5,"componentType":5126,"count":2,"type":"VEC3"}],`+
		`"bufferViews":[{"buffer":0,"byteOffset":0,"byteLength":%d},{"buffer":0,"byteOffset":%d,"byteLength":%d},{"buffer":0,"byteOffset":%d,"byteLength":%d},`+
		`{"buffer":0,"byteOffset":%d,"byteLength":%d},{"buffer":0,"byteOffset":%d,"byteLength":8},{"buffer":0,"byteOffset":%d,"byteLength":24}],`+
		`"animations":[{"samplers":[{"input":4,"output":5}],"channels":[{"sampler":0,"target":{"node":0,"path":"translation"}}]}],`+
		`"buffers":[{"byteLength":%d}]}`,
		vertices, vertices, vertices, triangles*3,
		positions, positions, normals, positions+normals, uvs, positions+normals+uvs, indices,
		positions+normals+uvs+indices, positions+normals+uvs+indices+8, bin)
	for len(document)%4 != 0 {
		document += " "
	}
	putU32(w, 0x46546C67)
	putU32(w, 2)
	putU32(w, uint32(28+len(document)+bin))
	putU32(w, uint32(len(document)))
	putU32(w, 0x4E4F534A)
	w.WriteString(document)
	putU32(w, uint32(bin))
	putU32(w, 0x004E4942)
	for i := 0; i < vertices; i++ {
		putF32(w, float32(i%1378)/1378)
		putF32(w, float32(i/1378)/1378)
		putF32(w, float32(i%97)/97)
	}
	for i := 0; i < vertices; i++ {
		putF32(w, 0)
		putF32(w, 0)
		putF32(w, 1)
	}
	for i := 0; i < vertices; i++ {
		putF32(w, float32(i%1378)/1378)
		putF32(w, float32(i/1378)/1378)
	}
	for i := 0; i < triangles*3; i++ {
		putU32(w, uint32(i%vertices))
	}
	putF32(w, 0)
	putF32(w, 1)
	for i := 0; i < 6; i++ {
		putF32(w, 0)
	}
}

// writePeakOBJ writes a text OBJ of about 100 MiB: one million positions,
// texture coordinates and normals each, and triangles that use them.
func writePeakOBJ(w *bufio.Writer) {
	const count = 1000000
	for i := 0; i < count; i++ {
		fmt.Fprintf(w, "v %.4f %.4f %.4f\n", float64(i%1000)/1000, float64(i/1000)/1000, float64(i%97)/97)
	}
	for i := 0; i < count; i++ {
		fmt.Fprintf(w, "vt %.3f %.3f\n", float64(i%1000)/1000, float64(i/1000)/1000)
	}
	for i := 0; i < count; i++ {
		fmt.Fprintf(w, "vn %.4f %.4f %.4f\n", 0.5774, 0.5774, 0.5774)
	}
	for f := 0; f < 620000; f++ {
		a, b, c := (3*f)%count+1, (3*f+1)%count+1, (3*f+2)%count+1
		fmt.Fprintf(w, "f %d/%d/%d %d/%d/%d %d/%d/%d\n", a, a, a, b, b, b, c, c, c)
	}
}

// writePeakSTL writes a 100 MiB binary STL: 2,097,150 triangles of a grid, so
// the vertices are shared.
func writePeakSTL(w *bufio.Writer) {
	const side, triangles = 1025, 2097150
	putU32(w, 0)
	w.Write(make([]byte, 76))
	putU32(w, triangles)
	vertex := func(x, y int) { putF32(w, float32(x)); putF32(w, float32(y)); putF32(w, 0) }
	written := 0
	for y := 0; y < side-1 && written < triangles; y++ {
		for x := 0; x < side-1 && written < triangles; x++ {
			for _, tri := range [2][3][2]int{{{x, y}, {x + 1, y}, {x, y + 1}}, {{x + 1, y}, {x + 1, y + 1}, {x, y + 1}}} {
				if written == triangles {
					break
				}
				putF32(w, 0)
				putF32(w, 0)
				putF32(w, 1)
				for _, v := range tri {
					vertex(v[0], v[1])
				}
				w.Write([]byte{0, 0})
				written++
			}
		}
	}
}

// writePeakPLY writes a binary little-endian PLY with normals, RGBA colors and
// one triangle per face.
func writePeakPLY(w *bufio.Writer, vertices, faces int) {
	fmt.Fprintf(w, "ply\nformat binary_little_endian 1.0\nelement vertex %d\n", vertices)
	for _, name := range []string{"x", "y", "z", "nx", "ny", "nz"} {
		fmt.Fprintf(w, "property float %s\n", name)
	}
	for _, name := range []string{"red", "green", "blue", "alpha"} {
		fmt.Fprintf(w, "property uchar %s\n", name)
	}
	fmt.Fprintf(w, "element face %d\nproperty list uchar int vertex_indices\nend_header\n", faces)
	for i := 0; i < vertices; i++ {
		putF32(w, float32(i%1000)/1000)
		putF32(w, float32(i/1000%1000)/1000)
		putF32(w, float32(i%97)/97)
		putF32(w, 0)
		putF32(w, 0)
		putF32(w, 1)
		w.Write([]byte{byte(i), byte(i >> 8), byte(i >> 16), 255})
	}
	for f := 0; f < faces; f++ {
		w.WriteByte(3)
		putU32(w, uint32((3*f)%vertices))
		putU32(w, uint32((3*f+1)%vertices))
		putU32(w, uint32((3*f+2)%vertices))
	}
}

const hostileVertices = 1000000

func hostilePositions(b *docBuilder) int {
	positions := make([]float32, 0, 3*hostileVertices)
	for i := 0; i < hostileVertices; i++ {
		positions = append(positions, float32(i%1000)/1000, float32(i/1000)/1000, 0)
	}
	return b.accessor(b.view(f32(positions...), 34962), 5126, hostileVertices, "VEC3", nil)
}

// hostileColorGLB: thirty color sets that all read one accessor, so the file is
// 28 MB while the decoded colors are 30 arrays of one million RGBA vertices.
func hostileColorGLB() []byte {
	b := newDoc()
	attributes := map[string]any{"POSITION": hostilePositions(b)}
	color := b.accessor(b.view(make([]byte, 16*hostileVertices), 34962), 5126, hostileVertices, "VEC4", nil)
	for set := 0; set < 30; set++ {
		attributes[fmt.Sprintf("COLOR_%d", set)] = color
	}
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": b.accessor(b.view(u16(0, 1, 2), 34963), 5123, 3, "SCALAR", nil)}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	return b.glb()
}

// hostileSkinGLB: eight influence sets that read one JOINTS and one WEIGHTS accessor.
func hostileSkinGLB() []byte {
	b := newDoc()
	attributes := map[string]any{"POSITION": hostilePositions(b)}
	joints := b.accessor(b.view(make([]byte, 4*hostileVertices), 34962), 5121, hostileVertices, "VEC4", nil)
	weights := make([]float32, 4*hostileVertices)
	for i := 0; i < hostileVertices; i++ {
		weights[4*i] = 1
	}
	weight := b.accessor(b.view(f32(weights...), 34962), 5126, hostileVertices, "VEC4", nil)
	for set := 0; set < 8; set++ {
		attributes[fmt.Sprintf("JOINTS_%d", set)] = joints
		attributes[fmt.Sprintf("WEIGHTS_%d", set)] = weight
	}
	bind := b.accessor(b.view(f32(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1), 0), 5126, 1, "MAT4", nil)
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": b.accessor(b.view(u16(0, 1, 2), 34963), 5123, 3, "SCALAR", nil)}}}}
	b.doc["nodes"] = []any{map[string]any{"name": "Joint"}, map[string]any{"mesh": 0, "skin": 0}}
	b.doc["skins"] = []any{map[string]any{"joints": []any{0}, "inverseBindMatrices": bind}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0, 1}}}
	return b.glb()
}
