package fbx_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/local/fbx"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
)

// packGLB is feasibility-only glue: it shows the extractor output can become a
// GLB that passes static-glb-v1. The production packer belongs to the asset
// layer's model conversion package.
func packGLB(t testing.TB, r *fbx.Result) []byte {
	t.Helper()
	var bin []byte
	var views, accessors, primitives, materials, images, textures []any
	align := func() {
		for len(bin)%4 != 0 {
			bin = append(bin, 0)
		}
	}
	addView := func(raw []byte, target int) int {
		align()
		v := map[string]any{"buffer": 0, "byteOffset": len(bin), "byteLength": len(raw)}
		if target != 0 {
			v["target"] = target
		}
		bin = append(bin, raw...)
		views = append(views, v)
		return len(views) - 1
	}
	f32 := func(vals []float32) []byte {
		raw := make([]byte, 4*len(vals))
		for i, v := range vals {
			binary.LittleEndian.PutUint32(raw[4*i:], math.Float32bits(v))
		}
		return raw
	}
	for i, tex := range r.Textures {
		images = append(images, map[string]any{"bufferView": addView(tex.Data, 0), "mimeType": tex.MIME})
		textures = append(textures, map[string]any{"source": i})
	}
	for _, m := range r.Materials {
		pbr := map[string]any{"baseColorFactor": []float64{float64(m.BaseColor[0]), float64(m.BaseColor[1]), float64(m.BaseColor[2]), float64(m.BaseColor[3])}, "metallicFactor": 0.0, "roughnessFactor": 1.0}
		if m.Texture >= 0 {
			pbr["baseColorTexture"] = map[string]any{"index": m.Texture}
		}
		materials = append(materials, map[string]any{"pbrMetallicRoughness": pbr})
	}
	for _, p := range r.Primitives {
		nv := len(p.Positions) / 3
		lo := []float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		hi := []float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for i := 0; i < nv; i++ {
			for k := 0; k < 3; k++ {
				v := float64(p.Positions[3*i+k])
				lo[k], hi[k] = math.Min(lo[k], v), math.Max(hi[k], v)
			}
		}
		attrs := map[string]any{}
		add := func(name string, view int, typ string, count int, extra map[string]any) {
			a := map[string]any{"bufferView": view, "componentType": 5126, "count": count, "type": typ}
			for k, v := range extra {
				a[k] = v
			}
			attrs[name] = len(accessors)
			accessors = append(accessors, a)
		}
		add("POSITION", addView(f32(p.Positions), 34962), "VEC3", nv, map[string]any{"min": lo, "max": hi})
		add("NORMAL", addView(f32(p.Normals), 34962), "VEC3", nv, nil)
		if len(p.UVs) > 0 {
			add("TEXCOORD_0", addView(f32(p.UVs), 34962), "VEC2", nv, nil)
		}
		idx := make([]byte, 4*len(p.Indices))
		for i, v := range p.Indices {
			binary.LittleEndian.PutUint32(idx[4*i:], v)
		}
		prim := map[string]any{"attributes": attrs, "mode": 4, "material": p.Material, "indices": len(accessors)}
		accessors = append(accessors, map[string]any{"bufferView": addView(idx, 34963), "componentType": 5125, "count": len(p.Indices), "type": "SCALAR"})
		primitives = append(primitives, prim)
	}
	align()
	doc := map[string]any{
		"asset": map[string]any{"version": "2.0"}, "scene": 0,
		"scenes": []any{map[string]any{"nodes": []any{0}}}, "nodes": []any{map[string]any{"mesh": 0}},
		"meshes": []any{map[string]any{"primitives": primitives}}, "materials": materials,
		"bufferViews": views, "accessors": accessors, "buffers": []any{map[string]any{"byteLength": len(bin)}},
	}
	if len(images) > 0 {
		doc["images"], doc["textures"] = images, textures
	}
	return modelinputtest.GLB(doc, bin)
}

func bounds(r *fbx.Result) (lo, hi [3]float64) {
	lo = [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi = [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range r.Primitives {
		for i := 0; i+2 < len(p.Positions); i += 3 {
			for k := 0; k < 3; k++ {
				v := float64(p.Positions[i+k])
				lo[k], hi[k] = math.Min(lo[k], v), math.Max(hi[k], v)
			}
		}
	}
	return
}

// windingMatchesNormals checks every triangle's counter-clockwise face normal
// points the same way as its vertex normals, i.e. handedness conversion kept
// winding and normals consistent.
func windingMatchesNormals(r *fbx.Result) (bad, total int) {
	for _, p := range r.Primitives {
		for i := 0; i+2 < len(p.Indices); i += 3 {
			a, b, c := int(p.Indices[i])*3, int(p.Indices[i+1])*3, int(p.Indices[i+2])*3
			var e1, e2, n [3]float64
			for k := 0; k < 3; k++ {
				e1[k] = float64(p.Positions[b+k] - p.Positions[a+k])
				e2[k] = float64(p.Positions[c+k] - p.Positions[a+k])
			}
			n = [3]float64{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
			dot := 0.0
			for k := 0; k < 3; k++ {
				dot += n[k] * float64(p.Normals[a+k])
			}
			total++
			if dot <= 0 {
				bad++
			}
		}
	}
	return
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func counts(r *fbx.Result) (verts, indices int) {
	for _, p := range r.Primitives {
		verts += len(p.Positions) / 3
		indices += len(p.Indices)
	}
	return
}

func extract(t testing.TB, raw []byte) *fbx.Result {
	t.Helper()
	r, err := fbx.Extract(context.Background(), raw, fbx.DefaultLimits())
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	return r
}

// A skinned, animated, textured cube authored in Z-up centimetres comes out as a
// static Y-up metre mesh at the stored pose, in both FBX encodings.
func TestExtractSkinnedAnimatedFixtures(t *testing.T) {
	opts := sceneOpts{skin: true, texture: true, zUp: true, unitCM: 1}
	for name, raw := range map[string][]byte{"binary": binaryFixture(opts), "ascii": asciiFixture(opts)} {
		t.Run(name, func(t *testing.T) {
			r := extract(t, raw)
			if r.Flags&fbx.FlagHasSkin == 0 || r.Flags&fbx.FlagHasAnimation == 0 || r.Bones != 2 || r.AnimStacks != 1 {
				t.Fatalf("ignored-content report wrong: flags=%b bones=%d stacks=%d", r.Flags, r.Bones, r.AnimStacks)
			}
			verts, indices := counts(r)
			if verts != 24 || indices != 36 {
				t.Fatalf("welded cube should have 24 vertices and 36 indices, got %d and %d", verts, indices)
			}
			// File: centre (100,0,0) cm, half size 50, Z up. glTF: (x, z, -y) * 0.01 metres.
			lo, hi := bounds(r)
			want := [2][3]float64{{0.5, -0.5, -0.5}, {1.5, 0.5, 0.5}}
			for k := 0; k < 3; k++ {
				if !near(lo[k], want[0][k]) || !near(hi[k], want[1][k]) {
					t.Fatalf("bounds %v %v, want %v (animation baked or units/axes wrong)", lo, hi, want)
				}
			}
			if bad, _ := windingMatchesNormals(r); bad != 0 {
				t.Fatalf("%d triangles wound against their normals", bad)
			}
			if len(r.Textures) != 1 || r.Textures[0].MIME != "image/png" {
				t.Fatalf("embedded texture lost: %+v", r.Textures)
			}
			m := r.Materials[r.Primitives[0].Material]
			if m.Texture != 0 || !near(float64(m.BaseColor[2]), 0.8) {
				t.Fatalf("material %+v", m)
			}
			if r.OriginalUnitM != 0.01 {
				t.Fatalf("original unit %v", r.OriginalUnitM)
			}
			if _, err := modelinput.ValidateGLBBytes(context.Background(), packGLB(t, r), modelinput.GeneratedPolicy()); err != nil {
				t.Fatalf("static-glb validation: %v", err)
			}
		})
	}
}

func TestExtractHandednessAndWinding(t *testing.T) {
	for name, o := range map[string]sceneOpts{
		"right-handed Y-up": {},
		"right-handed Z-up": {zUp: true},
		"left-handed Y-up":  {leftHanded: true},
		"left-handed Z-up":  {zUp: true, leftHanded: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := extract(t, binaryFixture(o))
			bad, total := windingMatchesNormals(r)
			lo, hi := bounds(r)
			t.Logf("bounds %v %v, triangles with winding against normals: %d/%d", lo, hi, bad, total)
			if bad != 0 || total != 12 {
				t.Fatalf("winding disagrees with normals on %d of %d triangles", bad, total)
			}
		})
	}
}

// A node with a negative-determinant transform (mirror scale) mirrors the baked
// positions, so the triangle winding must be swapped back to stay consistent with
// the (inverse-transpose) normals; otherwise the mesh renders inside out.
func TestExtractMirroredNodeKeepsWindingAndNormals(t *testing.T) {
	for name, o := range map[string]sceneOpts{
		"mirror":                  {mirrorX: true},
		"mirror z-up":             {mirrorX: true, zUp: true},
		"mirror in left-handed":   {mirrorX: true, leftHanded: true},
		"mirror in left-handed z": {mirrorX: true, leftHanded: true, zUp: true},
		"mirror skinned":          {mirrorX: true, skin: true},
		"mirror ascii":            {mirrorX: true, binary: false},
	} {
		t.Run(name, func(t *testing.T) {
			raw := binaryFixture(o)
			if name == "mirror ascii" {
				raw = asciiFixture(o)
			}
			r := extract(t, raw)
			bad, total := windingMatchesNormals(r)
			if bad != 0 || total != 12 {
				t.Fatalf("mirrored node: winding disagrees with normals on %d of %d triangles", bad, total)
			}
			// Normals themselves must still point away from the cube centre.
			lo, hi := bounds(r)
			var c [3]float64
			for k := range c {
				c[k] = (lo[k] + hi[k]) / 2
			}
			for _, p := range r.Primitives {
				for i := 0; i+2 < len(p.Positions); i += 3 {
					d := 0.0
					for k := 0; k < 3; k++ {
						d += (float64(p.Positions[i+k]) - c[k]) * float64(p.Normals[i+k])
					}
					if d <= 0 {
						t.Fatalf("vertex %d normal points into the cube", i/3)
					}
				}
			}
		})
	}
}

// Embedded images without any file name get no ufbx file index; each material
// must still receive its own image rather than the first one seen.
func TestExtractAnonymousEmbeddedTexturesStaySeparate(t *testing.T) {
	r := extract(t, binaryFixture(sceneOpts{twoMaterials: true, anonTextures: true}))
	if len(r.Primitives) != 2 || len(r.Textures) != 2 {
		t.Fatalf("want 2 primitives and 2 textures, got %d and %d", len(r.Primitives), len(r.Textures))
	}
	for i, wantColor := range []color.NRGBA{{255, 0, 0, 255}, {0, 255, 0, 255}} {
		m := r.Materials[r.Primitives[i].Material]
		if m.Texture < 0 || int(m.Texture) >= len(r.Textures) {
			t.Fatalf("primitive %d has no texture: %+v", i, m)
		}
		if !bytes.Equal(r.Textures[m.Texture].Data, anonPNG(i, wantColor)) {
			t.Fatalf("primitive %d got the wrong image (texture %d)", i, m.Texture)
		}
	}
}

// FBX DiffuseFactor scales the diffuse colour (glTF baseColorFactor is the product).
func TestExtractBaseColorAppliesDiffuseFactor(t *testing.T) {
	r := extract(t, binaryFixture(sceneOpts{diffuseFact: 0.5}))
	m := r.Materials[r.Primitives[0].Material]
	want := [3]float64{0.1, 0.2, 0.4}
	for k := 0; k < 3; k++ {
		if !near(float64(m.BaseColor[k]), want[k]) {
			t.Fatalf("base colour %v, want %v (DiffuseColor * DiffuseFactor)", m.BaseColor, want)
		}
	}
	if m.BaseColor[3] != 1 {
		t.Fatalf("alpha %v", m.BaseColor[3])
	}
}

func TestExtractTwoMaterialsMakeTwoPrimitives(t *testing.T) {
	r := extract(t, binaryFixture(sceneOpts{twoMaterials: true, skin: true}))
	if len(r.Primitives) != 2 {
		t.Fatalf("want one primitive per material, got %d", len(r.Primitives))
	}
	for i, p := range r.Primitives {
		if len(p.Indices) != 18 || len(p.Positions)/3 != 12 {
			t.Fatalf("primitive %d: %d indices, %d vertices", i, len(p.Indices), len(p.Positions)/3)
		}
	}
	blue, red := r.Materials[r.Primitives[0].Material], r.Materials[r.Primitives[1].Material]
	if !near(float64(blue.BaseColor[2]), 0.8) || !near(float64(red.BaseColor[0]), 1) || !near(float64(red.BaseColor[2]), 0) {
		t.Fatalf("materials %+v %+v", blue, red)
	}
	if _, err := modelinput.ValidateGLBBytes(context.Background(), packGLB(t, r), modelinput.GeneratedPolicy()); err != nil {
		t.Fatalf("static-glb validation: %v", err)
	}
}

func TestExtractStaticYUpMetreFile(t *testing.T) {
	// UnitScaleFactor 100: one file unit is one metre, so no scaling; Y-up needs no rotation.
	r := extract(t, binaryFixture(sceneOpts{unitCM: 100}))
	if r.Flags&(fbx.FlagHasSkin|fbx.FlagHasAnimation) != 0 || r.Bones != 0 {
		t.Fatalf("unexpected ignored content: %b", r.Flags)
	}
	lo, hi := bounds(r)
	if !near(lo[0], 50) || !near(hi[0], 150) || !near(lo[1], -50) || !near(hi[1], 50) {
		t.Fatalf("bounds %v %v", lo, hi)
	}
	if len(r.Textures) != 0 {
		t.Fatal("texture without embedded content")
	}
}

func TestExtractRejectsBadInput(t *testing.T) {
	good := binaryFixture(sceneOpts{skin: true})
	cases := map[string][]byte{
		"empty":       nil,
		"garbage":     []byte("this is not an fbx file at all, just text"),
		"obj":         []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"),
		"truncated":   good[:len(good)/2],
		"header only": good[:27],
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := fbx.Extract(context.Background(), raw, fbx.DefaultLimits())
			var fe *fbx.Error
			if !errors.As(err, &fe) {
				t.Fatalf("want fbx.Error, got %v (result %+v)", err, r)
			}
			t.Logf("%s -> status %d %q", name, fe.Status, fe.Message)
		})
	}
}

func TestExtractBudgets(t *testing.T) {
	raw := binaryFixture(sceneOpts{skin: true})
	lim := fbx.DefaultLimits()
	isBudget := func(err error) bool {
		var fe *fbx.Error
		return errors.As(err, &fe) && fe.Status == fbx.StatusBudget
	}
	lim.MaxTriangles = 5
	if _, err := fbx.Extract(context.Background(), raw, lim); !isBudget(err) {
		t.Fatalf("triangle budget: %v", err)
	}
	lim = fbx.DefaultLimits()
	lim.MaxOutputBytes = 1000
	if _, err := fbx.Extract(context.Background(), raw, lim); err == nil {
		t.Fatal("output budget not enforced")
	} else {
		t.Logf("output budget -> %v", err)
	}
	lim = fbx.DefaultLimits()
	lim.MaxInputBytes = uint64(len(raw) - 1)
	if _, err := fbx.Extract(context.Background(), raw, lim); !isBudget(err) {
		t.Fatalf("input budget: %v", err)
	}
	// Limits at or above 4 GiB must not wrap in the wasm32 guest (4 GiB would
	// become 0, i.e. an unlimited ufbx allocator or a zero output budget).
	lim = fbx.DefaultLimits()
	lim.MaxUfbxBytes, lim.MaxOutputBytes = 4<<30, 4<<30
	if _, err := fbx.Extract(context.Background(), raw, lim); err != nil {
		t.Fatalf("4 GiB limits should clamp, got %v", err)
	}
	lim = fbx.DefaultLimits()
	lim.MaxUfbxBytes = 0
	if _, err := fbx.Extract(context.Background(), raw, lim); err == nil {
		t.Fatal("zero ufbx budget (unlimited in ufbx) must be rejected")
	}
}

// A couple of MiB of zlib that inflates to hundreds of MiB must fail inside the
// budget, not exhaust the host.
func TestExtractInflateBomb(t *testing.T) {
	zeros := make([]float64, 1<<25) // 256 MiB when inflated
	verts := n("Vertices", zeros)
	verts.deflate = true
	geom := n("Geometry", int64(1001), "G\x00\x01Geometry", "Mesh").add(verts, n("PolygonVertexIndex", []int32{0, 1, -3}))
	raw := writeBinary([]*fnode{n("Objects").add(geom, n("Model", int64(2), "M\x00\x01Model", "Mesh")),
		n("Connections").add(n("C", "OO", int64(1001), int64(2)), n("C", "OO", int64(2), int64(0)))}, 7400)
	t.Logf("bomb file is %d bytes", len(raw))
	lim := fbx.DefaultLimits()
	lim.MaxUfbxBytes = 64 << 20
	lim.MemoryPages = 2048 // 128 MiB
	if len(raw) > 8<<20 {
		t.Fatalf("bomb should be tiny, is %d bytes", len(raw))
	}
	start := time.Now()
	_, err := fbx.Extract(context.Background(), raw, lim)
	var fe *fbx.Error
	if !errors.As(err, &fe) || fe.Status != fbx.StatusBudget {
		t.Fatalf("bomb not stopped by budget: %v", err)
	}
	t.Logf("bomb stopped in %v: %v", time.Since(start), err)
}

func TestExtractContextCancel(t *testing.T) {
	raw, _ := bigGridFBX(60<<20, "binary")
	full := time.Now()
	extract(t, raw)
	t.Logf("uncancelled 60 MiB run: %v", time.Since(full))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	lim := fbx.DefaultLimits()
	lim.Timeout = 0
	start := time.Now()
	_, err := fbx.Extract(ctx, raw, lim)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	d := time.Since(start)
	t.Logf("cancelled after %v (deadline 20ms)", d)
	if d > 5*time.Second {
		t.Fatalf("cancellation took %v", d)
	}
	// The shared engine stays usable after a cancelled run.
	extract(t, binaryFixture(sceneOpts{}))
}

func TestModuleImportsOnlyWASI(t *testing.T) {
	imports, err := fbx.ImportedFunctions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(imports)
	t.Logf("imports: %v", imports)
	for _, name := range imports {
		if len(name) < 22 || name[:22] != "wasi_snapshot_preview1" {
			t.Fatalf("non-WASI import %s", name)
		}
	}
}

func TestColdCompileTime(t *testing.T) {
	d, err := fbx.CompileTime(context.Background(), 32768)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cold runtime + wazero compile: %v (GOARCH=%s)", d, runtime.GOARCH)
}

// PLINTH_FBX_BIG=1 runs the ~100 MiB measurements and logs the numbers cited in #956.
// PLINTH_FBX_FILE=<path> measures one existing file instead (use a fresh process
// per file so Getrusage max RSS is meaningful).
func TestHundredMiBRun(t *testing.T) {
	if os.Getenv("PLINTH_FBX_BIG") == "" && os.Getenv("PLINTH_FBX_FILE") == "" {
		t.Skip("set PLINTH_FBX_BIG=1 or PLINTH_FBX_FILE=<path> for the 100 MiB measurement")
	}
	var raw []byte
	if path := os.Getenv("PLINTH_FBX_FILE"); path != "" {
		var err error
		if raw, err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	} else {
		raw, _ = bigGridFBX(100<<20, "binary")
	}
	pages := uint32(49152)
	if v, err := strconv.Atoi(os.Getenv("PLINTH_FBX_PAGES")); err == nil {
		pages = uint32(v)
	}
	lim := fbx.DefaultLimits()
	lim.MaxInputBytes = 128 << 20
	lim.MaxTriangles = 8_000_000
	if v, err := strconv.Atoi(os.Getenv("PLINTH_FBX_TRIS")); err == nil {
		lim.MaxTriangles = uint64(v)
	}
	lim.MaxOutputBytes = 1024 << 20
	lim.MaxUfbxBytes = uint64(pages) * 65536 / 2
	lim.MemoryPages = pages
	lim.Timeout = 5 * time.Minute
	t.Logf("input %.1f MiB, wasm ceiling %d pages (%d MiB), ufbx limit %d MiB each", float64(len(raw))/(1<<20), pages, pages/16, lim.MaxUfbxBytes>>20)
	var ru0 syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru0)
	start := time.Now()
	r, err := fbx.Extract(context.Background(), raw, lim)
	elapsed := time.Since(start)
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	t.Logf("cold-engine run: %v, max RSS before %.0f MiB, after %.0f MiB", elapsed, float64(ru0.Maxrss)/(1<<20), float64(ru.Maxrss)/(1<<20))
	if err != nil {
		t.Logf("result: error %v", err)
		return
	}
	verts, indices := counts(r)
	t.Logf("wasm memory at exit %.0f MiB (%d pages); %d vertices, %d indices, response ~%.0f MiB", float64(r.MemoryPages)/16, r.MemoryPages, verts, indices, float64(verts*32+indices*4)/(1<<20))
	if os.Getenv("PLINTH_FBX_ONCE") != "" {
		return
	}
	start = time.Now()
	if _, err := fbx.Extract(context.Background(), raw, lim); err != nil {
		t.Fatal(err)
	}
	t.Logf("second run on the warm engine: %v", time.Since(start))
}

// BenchmarkSmallExtract is the per-request overhead for a tiny file: instance
// creation, memory allocation and the conversion itself.
func BenchmarkSmallExtract(b *testing.B) {
	raw := binaryFixture(sceneOpts{skin: true, texture: true, zUp: true})
	extract(b, raw) // warm the engine
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		extract(b, raw)
	}
}

// A deterministic mutation pass: corrupt fixtures must always end as a result or
// a typed error inside the time limit, never a host panic or a hang. Traps inside
// the sandbox are counted, not hidden.
func TestExtractMutatedFixtures(t *testing.T) {
	seeds := [][]byte{binaryFixture(sceneOpts{skin: true, texture: true, zUp: true}), asciiFixture(sceneOpts{skin: true, texture: true})}
	lim := fbx.DefaultLimits()
	lim.Timeout = 10 * time.Second
	x := uint64(0x9E3779B97F4A7C15)
	next := func() uint64 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return x
	}
	var ok, typed, trapped int
	for i := 0; i < 600; i++ {
		raw := append([]byte(nil), seeds[i%2]...)
		for k := 0; k < 1+int(next()%8); k++ {
			raw[int(next()%uint64(len(raw)))] = byte(next())
		}
		if i%5 == 0 {
			raw = raw[:int(next()%uint64(len(raw)))]
		}
		_, err := fbx.Extract(context.Background(), raw, lim)
		var fe *fbx.Error
		switch {
		case err == nil:
			ok++
		case errors.As(err, &fe):
			typed++
		case errors.Is(err, context.DeadlineExceeded):
			t.Fatalf("mutation %d hung past the limit", i)
		default:
			trapped++
			t.Logf("mutation %d: %v", i, err)
		}
	}
	t.Logf("600 mutations: %d converted, %d typed errors, %d sandbox traps", ok, typed, trapped)
}

func TestExtractFileVersions(t *testing.T) {
	for _, v := range []uint32{7100, 7400, 7500, 7700} {
		raw := writeBinary(buildScene(sceneOpts{binary: true, skin: true}), v)
		r, err := fbx.Extract(context.Background(), raw, fbx.DefaultLimits())
		if err != nil {
			t.Fatalf("version %d: %v", v, err)
		}
		if r.FileVersion != v || len(r.Primitives) != 1 {
			t.Fatalf("version %d: file_version %d, %d primitives", v, r.FileVersion, len(r.Primitives))
		}
	}
	for _, v := range []uint32{2000, 3000, 5000, 6100, 9000} { // pre-7 files use another object layout the 7.x fixtures do not model
		raw := writeBinary(buildScene(sceneOpts{binary: true}), v)
		r, err := fbx.Extract(context.Background(), raw, fbx.DefaultLimits())
		t.Logf("version %d -> err=%v", v, err)
		if v == 9000 {
			var fe *fbx.Error
			if !errors.As(err, &fe) || fe.Status != fbx.StatusUnsupported {
				t.Fatalf("future version must be unsupported, got %v", err)
			}
		} else if err == nil {
			t.Logf("version %d converted with %d warnings", v, r.Warnings)
		}
	}
}

// PLINTH_FBX_CORPUS=<dir> surveys every .fbx under dir (for example a local
// checkout of third-party sample files that must not be committed): outcome
// counts, slowest file, and any sandbox trap.
func TestCorpusSurvey(t *testing.T) {
	dir := os.Getenv("PLINTH_FBX_CORPUS")
	if dir == "" {
		t.Skip("set PLINTH_FBX_CORPUS=<dir> to survey a local FBX corpus")
	}
	entries, err := filepath.Glob(filepath.Join(dir, "*.fbx"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("no fbx files in %s", dir)
	}
	lim := fbx.DefaultLimits()
	lim.Timeout = 30 * time.Second
	outcome := map[string]int{}
	var slowest time.Duration
	var slowName string
	var skinned, animated, empty int
	for _, path := range entries {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		r, err := fbx.Extract(context.Background(), raw, lim)
		if d := time.Since(start); d > slowest {
			slowest, slowName = d, filepath.Base(path)
		}
		var fe *fbx.Error
		switch {
		case err == nil:
			outcome["converted"]++
			if r.Flags&fbx.FlagHasSkin != 0 {
				skinned++
			}
			if r.Flags&fbx.FlagHasAnimation != 0 {
				animated++
			}
			degenerate := false
			if why := nonFinite(r); why != "" {
				outcome["converted but non-finite "+why]++
				t.Logf("%s: non-finite %s", filepath.Base(path), why)
				continue
			}
			for _, p := range r.Primitives {
				if len(p.Positions) == 0 || len(p.Indices) == 0 {
					degenerate = true
					t.Logf("%s: primitive with %d vertices, %d indices", filepath.Base(path), len(p.Positions)/3, len(p.Indices))
				}
			}
			if degenerate {
				outcome["converted but degenerate primitive"]++
			} else if len(r.Primitives) == 0 {
				empty++
			} else if _, verr := modelinput.ValidateGLBBytes(context.Background(), packGLB(t, r), modelinput.GeneratedPolicy()); verr != nil {
				outcome["converted but GLB rejected: "+verr.Error()]++
			}
		case errors.As(err, &fe):
			outcome["error: "+fe.Message]++
		default:
			outcome["TRAP/other: "+err.Error()]++
			t.Errorf("%s: %v", filepath.Base(path), err)
		}
	}
	t.Logf("%d files; converted %d (with skin %d, animation %d, no geometry %d); slowest %s %v", len(entries), outcome["converted"], skinned, animated, empty, slowName, slowest)
	keys := make([]string, 0, len(outcome))
	for k := range outcome {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("  %4d  %s", outcome[k], k)
	}
}

func nonFinite(r *fbx.Result) string {
	bad := func(v []float32) bool {
		for _, x := range v {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				return true
			}
		}
		return false
	}
	for _, m := range r.Materials {
		if bad(m.BaseColor[:]) {
			return "material color"
		}
	}
	for _, p := range r.Primitives {
		switch {
		case bad(p.Positions):
			return "position"
		case bad(p.Normals):
			return "normal"
		case bad(p.UVs):
			return "uv"
		}
	}
	return ""
}
