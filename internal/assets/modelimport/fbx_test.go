package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/local/fbx"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
)

// #956: the FBX converter. Every fixture is generated here (fbxfixture), so no
// third-party FBX file is in the repository. The default fixture is a 100 x 100
// x 100 file-unit cube, 12 triangles, welded to 24 vertices.

func fbxFixtures() map[string][]byte {
	o := fbxfixture.SceneOpts{Skin: true, Texture: true, ZUp: true, UnitCM: 1}
	return map[string][]byte{"binary": fbxfixture.Binary(o), "ascii": fbxfixture.ASCII(o)}
}

func extent(positions [][3]float32) (size [3]float64) {
	lo := [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	for _, p := range positions {
		for axis := 0; axis < 3; axis++ {
			lo[axis], hi[axis] = min(lo[axis], p[axis]), max(hi[axis], p[axis])
		}
	}
	for axis := range size {
		size[axis] = float64(hi[axis] - lo[axis])
	}
	return size
}

func TestImportFBXIsRegisteredAndItsSniffTellsTheEncodings(t *testing.T) {
	format, ok := ByExtension(".FBX")
	if !ok || format.ID != "fbx" || format.Label != "FBX" || format.MediaType != "model/fbx" || format.Convert == nil {
		t.Fatalf("fbx format = %+v registered=%v", format, ok)
	}
	for name, raw := range fbxFixtures() {
		head := raw[:min(len(raw), HeadBytes)]
		if err := format.Sniff(head, int64(len(raw))); err != nil {
			t.Errorf("%s: a real file was refused: %v", name, err)
		}
	}
	// An ASCII FBX that omits the comment banner still opens with its header node.
	banner := []byte("\n\n; a banner\nFBXHeaderExtension:  {\n\tFBXHeaderVersion: 1003\n}\n")
	if err := format.Sniff(banner, int64(len(banner))); err != nil {
		t.Errorf("ASCII FBX without the project comment: %v", err)
	}
	for name, tc := range map[string]struct {
		head []byte
		size int64
		want string
	}{
		"empty":            {nil, 0, "truncated"},
		"short binary":     {[]byte("Kaydara FBX Binary  \x00\x1a\x00"), 23, "truncated"},
		"obj text":         {[]byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"), 33, "format_mismatch"},
		"glb":              {[]byte("glTF\x02\x00\x00\x00\x14\x00\x00\x00"), 12, "format_mismatch"},
		"binary with NULs": {[]byte("; FBX 7.4.0 project file\x00\x00"), 26, "format_mismatch"},
		"png":              {[]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), 16, "format_mismatch"},
	} {
		err := format.Sniff(tc.head, tc.size)
		if err == nil || reason(t, err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
}

// The acceptance of #956: a file with a skeleton and an animation, as an
// exporter writes it, imports as a static model in the pose stored in the file
// (centimetres become metres, Z-up becomes Y-up), says what it ignored, keeps
// its embedded texture and passes static-glb-v1.
func TestImportFBXWithSkeletonAndAnimationBecomesAStaticModel(t *testing.T) {
	for name, raw := range fbxFixtures() {
		t.Run(name, func(t *testing.T) {
			result := mustConvert(t, "fbx", raw)
			if len(result.Notices) != 1 || result.Notices[0] != NoticeIgnoredMotion {
				t.Fatalf("notices = %v, want only the ignored-motion notice", result.Notices)
			}
			doc := glbJSON(t, result.Body)
			for _, key := range []string{"skins", "animations", "cameras", "extensionsUsed", "extensionsRequired"} {
				if _, present := doc[key]; present {
					t.Errorf("result still has %q", key)
				}
			}
			if nodes := doc["nodes"].([]any); len(nodes) != 1 {
				t.Fatalf("only the static mesh may remain, %d nodes: %v", len(nodes), nodes)
			}
			for _, mesh := range doc["meshes"].([]any) {
				for _, primitive := range mesh.(map[string]any)["primitives"].([]any) {
					attributes := primitive.(map[string]any)["attributes"].(map[string]any)
					for attribute := range attributes {
						if strings.HasPrefix(attribute, "JOINTS_") || strings.HasPrefix(attribute, "WEIGHTS_") {
							t.Errorf("skin attribute %s survived", attribute)
						}
					}
				}
			}
			// The cube is 100 file units wide and the file says one unit is a
			// centimetre: 1 m a side, welded to 24 vertices.
			positions := glbPositions(t, result.Body)
			if len(positions) != 24 {
				t.Fatalf("%d vertices, want 24", len(positions))
			}
			for axis, size := range extent(positions) {
				if math.Abs(size-1) > 1e-4 {
					t.Errorf("axis %d is %.5f m wide, want 1", axis, size)
				}
			}
			// The embedded texture is kept and drives the base color.
			if images, _ := doc["images"].([]any); len(images) != 1 || images[0].(map[string]any)["mimeType"] != "image/png" {
				t.Fatalf("images = %v", doc["images"])
			}
			pbr := doc["materials"].([]any)[0].(map[string]any)["pbrMetallicRoughness"].(map[string]any)
			if _, textured := pbr["baseColorTexture"]; !textured {
				t.Error("the material lost its texture")
			}
			if factor, flat := pbr["baseColorFactor"].([]any); flat && (factor[0] != 1.0 || factor[1] != 1.0 || factor[2] != 1.0) {
				t.Errorf("a textured material keeps the flat diffuse color %v, which glTF would multiply into the texture", factor)
			}
		})
	}
}

// The stored pose, not an animated one: the fixture's animation lifts the top
// of the cube by 450 units, which the result must not show.
func TestImportFBXKeepsTheStoredPoseAndNeverSamplesTheAnimation(t *testing.T) {
	skinned := mustConvert(t, "fbx", fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, ZUp: true, UnitCM: 1}))
	plain := mustConvert(t, "fbx", fbxfixture.Binary(fbxfixture.SceneOpts{ZUp: true, UnitCM: 1}))
	if got, want := extent(glbPositions(t, skinned.Body)), extent(glbPositions(t, plain.Body)); got != want {
		t.Fatalf("animated file extent %v differs from the same mesh without animation %v", got, want)
	}
}

func TestImportFBXWithoutMotionImportsWithoutANotice(t *testing.T) {
	for name, raw := range map[string][]byte{
		"binary": fbxfixture.Binary(fbxfixture.SceneOpts{}),
		"ascii":  fbxfixture.ASCII(fbxfixture.SceneOpts{}),
	} {
		result := mustConvert(t, "fbx", raw)
		if len(result.Notices) != 0 {
			t.Errorf("%s: a static file raised %v", name, result.Notices)
		}
		doc := glbJSON(t, result.Body)
		if _, textured := doc["images"]; textured {
			t.Errorf("%s: images appeared from nowhere", name)
		}
		// The material's flat color (a texture-free FBX) is the base color.
		pbr := doc["materials"].([]any)[0].(map[string]any)["pbrMetallicRoughness"].(map[string]any)
		factor, _ := pbr["baseColorFactor"].([]any)
		if len(factor) != 4 || math.Abs(factor[0].(float64)-0.2) > 1e-5 || math.Abs(factor[2].(float64)-0.8) > 1e-5 {
			t.Errorf("%s: base color %v, want the DiffuseColor 0.2 0.4 0.8", name, pbr["baseColorFactor"])
		}
	}
}

// The file's own unit decides the size and no step is asked of the person: one
// file unit is UnitScaleFactor centimetres, and the default is 1 (centimetre).
func TestImportFBXUnitsFollowTheUnitTheFileDeclares(t *testing.T) {
	for _, tc := range []struct {
		centimetres float64
		want        float64
	}{{1, 1}, {100, 100}, {2.54, 2.54}} {
		result := mustConvert(t, "fbx", fbxfixture.Binary(fbxfixture.SceneOpts{UnitCM: tc.centimetres}))
		for axis, size := range extent(glbPositions(t, result.Body)) {
			if math.Abs(size-tc.want)/tc.want > 1e-4 {
				t.Errorf("UnitScaleFactor %v: axis %d is %v m, want %v", tc.centimetres, axis, size, tc.want)
			}
		}
	}
}

// An external texture is never followed: the material keeps its flat color and
// the person is told the file pointed outside itself.
func TestImportFBXExternalTextureIsNotFollowedAndSaysSo(t *testing.T) {
	result := mustConvert(t, "fbx", fbxfixture.Binary(fbxfixture.SceneOpts{External: true}))
	if len(result.Notices) != 1 || result.Notices[0] != NoticeExternalIgnored {
		t.Fatalf("notices = %v, want the external notice", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	if _, hasImages := doc["images"]; hasImages {
		t.Error("an image appeared for an external texture")
	}
	pbr := doc["materials"].([]any)[0].(map[string]any)["pbrMetallicRoughness"].(map[string]any)
	if _, textured := pbr["baseColorTexture"]; textured {
		t.Error("the material points at a texture that was never read")
	}
	if factor, _ := pbr["baseColorFactor"].([]any); len(factor) != 4 || math.Abs(factor[2].(float64)-0.8) > 1e-5 {
		t.Errorf("base color %v, want the flat DiffuseColor kept", pbr["baseColorFactor"])
	}
}

// A texture on a mesh that has no UV cannot be shown: the model imports with
// the material's flat color instead of a texture glTF cannot place.
func TestImportFBXTextureOnAMeshWithoutUVsFallsBackToTheFlatColor(t *testing.T) {
	result := mustConvert(t, "fbx", fbxfixture.Binary(fbxfixture.SceneOpts{Texture: true, NoUV: true}))
	if len(result.Notices) != 1 || result.Notices[0] != NoticeSimplifiedAppearance {
		t.Fatalf("notices = %v, want the simplified-appearance notice", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	for _, material := range doc["materials"].([]any) {
		if pbr, _ := material.(map[string]any)["pbrMetallicRoughness"].(map[string]any); pbr["baseColorTexture"] != nil {
			t.Errorf("a UV-less primitive was left with a texture: %v", pbr)
		}
	}
}

func TestImportFBXTwoMaterialsKeepTheirOwnPrimitives(t *testing.T) {
	result := mustConvert(t, "fbx", fbxfixture.Binary(fbxfixture.SceneOpts{TwoMaterials: true}))
	doc := glbJSON(t, result.Body)
	primitives := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)
	if len(primitives) != 2 || len(doc["materials"].([]any)) < 2 {
		t.Fatalf("%d primitives, %d materials, want one primitive per material", len(primitives), len(doc["materials"].([]any)))
	}
}

func TestImportFBXConversionIsDeterministic(t *testing.T) {
	raw := fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, Texture: true, ZUp: true})
	first, second := mustConvert(t, "fbx", raw), mustConvert(t, "fbx", raw)
	if !bytes.Equal(first.Body, second.Body) {
		t.Fatal("the same FBX gave different GLB bytes")
	}
}

func TestImportFBXRefusalsNameTheirReason(t *testing.T) {
	good := fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true})
	version := func(v uint32) []byte {
		return fbxfixture.WriteBinary(fbxfixture.BuildScene(fbxfixture.SceneOpts{Binary: true}), v)
	}
	garbage := append([]byte("Kaydara FBX Binary  \x00\x1a\x00\xe8\x1c\x00\x00"), bytes.Repeat([]byte{0xA5}, 400)...)
	for name, tc := range map[string]struct {
		raw  []byte
		want string
	}{
		"nothing after the header":         {garbage, "corrupt"},
		"cut in half":                      {good[:len(good)/2], "corrupt"},
		"a version from the future":        {version(9000), "fbx_version"},
		"an ASCII file that is not an FBX": {[]byte("; FBX 7.4.0 project file\nthis is just a comment and some text\n"), "corrupt"},
	} {
		_, err := convert(t, "fbx", tc.raw)
		if err == nil || reason(t, err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
	// A file with nothing to show is not a model.
	for name, raw := range map[string][]byte{
		"no geometry": fbxfixture.WriteBinary([]*fbxfixture.Node{
			fbxfixture.N("FBXHeaderExtension").Add(fbxfixture.N("FBXHeaderVersion", int32(1003)), fbxfixture.N("FBXVersion", int32(7400))),
			fbxfixture.N("Objects"), fbxfixture.N("Connections")}, 7400),
	} {
		_, err := convert(t, "fbx", raw)
		if err == nil || reason(t, err) != "no_geometry" {
			t.Errorf("%s: %v, want no_geometry", name, err)
		}
	}
}

// Budgets: the triangle and byte limits are the static model profile's, the
// memory ceiling is the Schema's, and each says which kind of limit it was.
func TestImportFBXBudgetsAreRefusedAsLimits(t *testing.T) {
	raw := fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, Texture: true})
	format, _ := ByID("fbx")
	tooManyTriangles := policy()
	tooManyTriangles.Limits.MaxTriangles = 11 // the cube has 12
	tooManyBytes := policy()
	tooManyBytes.Limits.MaxBytes, tooManyBytes.Limits.MaxJSONBytes = 1000, 1000
	for name, tc := range map[string]struct {
		policy modelinput.Policy
		budget func(*Budget)
		want   string
	}{
		"triangles over the profile": {tooManyTriangles, func(*Budget) {}, "limit_geometry"},
		"output over the profile":    {tooManyBytes, func(*Budget) {}, "limit_geometry"},
		"no memory declared":         {policy(), func(b *Budget) { b.MaxFBXMemoryPages = 0 }, "limit_work"},
		"no work declared":           {policy(), func(b *Budget) { b.MaxWork = 0 }, "limit_work"},
	} {
		budget := testBudget()
		tc.budget(&budget)
		_, err := format.Convert(context.Background(), raw, tc.policy, budget)
		if err == nil || reason(t, err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
		if err != nil && RefusalOf(err).Class() != ClassLimit {
			t.Errorf("%s: class %v, want a limit", name, RefusalOf(err).Class())
		}
	}
}

// A few KiB of zlib inflate to far more than the memory the Schema allows: the
// import fails inside the declared ceiling and names it a limit, it does not
// grow the process.
func TestImportFBXInflateBombStaysInsideTheDeclaredMemory(t *testing.T) {
	zeros := make([]float64, 1<<25) // 256 MiB when inflated
	vertices := fbxfixture.N("Vertices", zeros)
	vertices.Deflate = true
	geometry := fbxfixture.N("Geometry", int64(1001), "G\x00\x01Geometry", "Mesh").Add(vertices, fbxfixture.N("PolygonVertexIndex", []int32{0, 1, -3}))
	raw := fbxfixture.WriteBinary([]*fbxfixture.Node{
		fbxfixture.N("Objects").Add(geometry, fbxfixture.N("Model", int64(2), "M\x00\x01Model", "Mesh")),
		fbxfixture.N("Connections").Add(fbxfixture.N("C", "OO", int64(1001), int64(2)), fbxfixture.N("C", "OO", int64(2), int64(0)))}, 7400)
	if len(raw) > 4<<20 {
		t.Fatalf("the bomb is %d bytes, it should be small", len(raw))
	}
	budget := testBudget()
	budget.MaxFBXMemoryPages = 2048 // 128 MiB
	format, _ := ByID("fbx")
	_, err := format.Convert(context.Background(), raw, policy(), budget)
	if err == nil || reason(t, err) != "limit_work" {
		t.Fatalf("inflate bomb: %v, want limit_work", err)
	}
}

func TestImportFBXCanceledContextIsACancellationNotARefusal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	format, _ := ByID("fbx")
	_, err := format.Convert(ctx, fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true}), policy(), testBudget())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled import: %v", err)
	}
	var refusal *Refusal
	if errors.As(err, &refusal) {
		t.Fatalf("a cancellation was reported as the refusal %q", refusal.Reason)
	}
}

// The module's statuses and messages are the only wire this converter knows:
// each maps to one Schema reason, whatever the file said.
func TestImportFBXModuleFailuresMapToSchemaReasons(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"invalid file":      {&fbx.Error{Status: fbx.StatusInvalid, Message: "Bad magic"}, "corrupt"},
		"unsupported":       {&fbx.Error{Status: fbx.StatusUnsupported, Message: "Unsupported FBX version"}, "fbx_version"},
		"too many triangle": {&fbx.Error{Status: fbx.StatusBudget, Message: "triangle count exceeds budget"}, "limit_geometry"},
		"output budget":     {&fbx.Error{Status: fbx.StatusBudget, Message: "output exceeds budget"}, "limit_geometry"},
		"input budget":      {&fbx.Error{Status: fbx.StatusBudget, Message: "input exceeds budget"}, "limit_size"},
		"memory":            {&fbx.Error{Status: fbx.StatusBudget, Message: "Memory limit exceeded"}, "limit_work"},
		"allocation":        {&fbx.Error{Status: fbx.StatusBudget, Message: "out of memory"}, "limit_work"},
		"depth":             {&fbx.Error{Status: fbx.StatusBudget, Message: "Node depth limit exceeded"}, "limit_nodes"},
		"invariant":         {&fbx.Error{Status: fbx.StatusInternal, Message: "internal conversion error"}, "output_invalid"},
		"our own request":   {&fbx.Error{Status: fbx.StatusBadRequest, Message: "bad request header"}, "unavailable"},
		"module fault":      {fmt.Errorf("%w: trap", fbx.ErrFault), "corrupt"},
		"engine failure":    {errors.New("compile failed"), "unavailable"},
	} {
		if got := RefusalOf(fbxFailure(tc.err)).Reason; got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	for _, canceled := range []error{context.Canceled, context.DeadlineExceeded} {
		if got := fbxFailure(canceled); !errors.Is(got, canceled) {
			t.Errorf("%v was turned into %v", canceled, got)
		}
	}
	// A refusal never carries the module's own text to a person.
	if cause := fbxFailure(&fbx.Error{Status: fbx.StatusInvalid, Message: "Bad magic"}).(*Refusal); cause.Arg != "" {
		t.Errorf("refusal argument %q", cause.Arg)
	}
}

// The Schema may declare any memory ceiling up to what the module itself can
// grow to; the Go constant and the Schema's range are one number.
func TestImportFBXMemoryRangeEndsAtTheModulesOwnMaximum(t *testing.T) {
	if high := schema.ImportLimitRangeOf("max_fbx_memory_pages").Max; high != int64(fbx.MaxMemoryPages) {
		t.Fatalf("Schema allows up to %d pages, extract.wasm can only grow to %d", high, fbx.MaxMemoryPages)
	}
}

func TestImportFBXRegistryWorksThroughEveryExtensionCase(t *testing.T) {
	for _, extension := range []string{".fbx", ".FBX", ".Fbx"} {
		if format, ok := ByExtension(extension); !ok || format.ID != "fbx" {
			t.Errorf("%q not resolved", extension)
		}
	}
	// The head cut of a binary file that is exactly the header is still short.
	header := make([]byte, 27)
	copy(header, "Kaydara FBX Binary  \x00\x1a\x00")
	binary.LittleEndian.PutUint32(header[23:], 7400)
	format, _ := ByID("fbx")
	if err := format.Sniff(header, 27); err != nil {
		t.Errorf("a complete binary header was refused: %v", err)
	}
}

// Blend shapes are morph targets: like the GLB route they raise the
// ignored-features notice, not "skeletons and animations ignored"; notices come
// in the Schema's order whatever order the converter found them in.
func TestImportFBXNoticesFollowTheGLBRouteAndTheSchemaOrder(t *testing.T) {
	result := func(flags uint32, uv bool) *fbx.Result {
		p := fbx.Primitive{Positions: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}, Normals: []float32{0, 0, 1, 0, 0, 1, 0, 0, 1}, Indices: []uint32{0, 1, 2}}
		if uv {
			p.UVs = []float32{0, 0, 1, 0, 0, 1}
		}
		return &fbx.Result{Flags: flags, Materials: []fbx.Material{{BaseColor: [4]float32{1, 1, 1, 1}, Texture: 0}}, Textures: []fbx.Texture{{MIME: "image/png", Data: pngBytes()}}, Primitives: []fbx.Primitive{p}}
	}
	// An embedded image with a PNG signature but an unreadable header drops the
	// texture with a notice, as on the GLB route, instead of failing the import.
	broken := result(0, true)
	broken.Textures[0].Data = []byte("\x89PNG\r\n\x1a\n")
	model, notices, err := fbxModel(broken, newMeter(context.Background(), testBudget()), testPolicy().Limits)
	if err != nil {
		t.Fatalf("an unreadable embedded texture failed the import: %v", err)
	}
	if fmt.Sprint(notices) != fmt.Sprint([]string{NoticeSimplifiedAppearance}) || len(model.images) != 0 || model.materials[0].baseTex != nil {
		t.Errorf("unreadable texture: notices = %v, images = %d, base texture = %v", notices, len(model.images), model.materials[0].baseTex)
	}
	// The model without the texture passes the product check, so the import
	// as a whole succeeds rather than ending as corrupt_texture.
	if _, err := finishModel(context.Background(), model, testPolicy(), Result{Notices: notices}); err != nil {
		t.Fatalf("the model without the unreadable texture was refused: %v", err)
	}
	for name, tc := range map[string]struct {
		flags uint32
		uv    bool
		want  []string
	}{
		"blend shapes only":         {fbx.FlagHasBlendShapes, true, []string{NoticeIgnoredFeatures}},
		"skin and blend shapes":     {fbx.FlagHasSkin | fbx.FlagHasBlendShapes, true, []string{NoticeIgnoredMotion, NoticeIgnoredFeatures}},
		"dropped texture and no UV": {fbx.FlagDroppedTexture, false, []string{NoticeSimplifiedAppearance, NoticeExternalIgnored}},
	} {
		_, notices, err := fbxModel(result(tc.flags, tc.uv), newMeter(context.Background(), testBudget()), testPolicy().Limits)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if fmt.Sprint(notices) != fmt.Sprint(tc.want) {
			t.Errorf("%s: notices = %v, want %v", name, notices, tc.want)
		}
	}
}

// Each embedded image is judged by its header and its MIME: a readable PNG or
// JPEG is written once however many materials use it; anything else leaves
// those materials flat in their own diffuse colour (not the white a textured
// factor gets), with one notice, and the import passes the product check.
func TestImportFBXEmbeddedTextureIsKeptOnlyWhenItsHeaderReads(t *testing.T) {
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	scene := func(texture fbx.Texture) *fbx.Result {
		p := fbx.Primitive{Positions: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}, Normals: []float32{0, 0, 1, 0, 0, 1, 0, 0, 1}, UVs: []float32{0, 0, 1, 0, 0, 1}, Indices: []uint32{0, 1, 2}}
		second := p
		second.Material = 1
		return &fbx.Result{
			Materials:  []fbx.Material{{BaseColor: [4]float32{0.5, 0.25, 0.125, 1}, Texture: 0}, {BaseColor: [4]float32{0.75, 0.5, 0.25, 1}, Texture: 0}},
			Textures:   []fbx.Texture{texture},
			Primitives: []fbx.Primitive{p, second},
		}
	}
	for name, tc := range map[string]struct {
		texture fbx.Texture
		keep    bool
	}{
		"png":                    {fbx.Texture{MIME: "image/png", Data: pngBytes()}, true},
		"jpeg":                   {fbx.Texture{MIME: "image/jpeg", Data: jpegData.Bytes()}, true},
		"png labelled jpeg":      {fbx.Texture{MIME: "image/jpeg", Data: pngBytes()}, false},
		"jpeg labelled png":      {fbx.Texture{MIME: "image/png", Data: jpegData.Bytes()}, false},
		"signature only":         {fbx.Texture{MIME: "image/png", Data: []byte("\x89PNG\r\n\x1a\n")}, false},
		"truncated png header":   {fbx.Texture{MIME: "image/png", Data: pngBytes()[:20]}, false},
		"jpeg with no frame":     {fbx.Texture{MIME: "image/jpeg", Data: []byte{0xff, 0xd8, 0xff, 0xd9}}, false},
		"png header, zero width": {fbx.Texture{MIME: "image/png", Data: pngHeader(0, 2)}, false},
	} {
		model, notices, err := fbxModel(scene(tc.texture), newMeter(context.Background(), testBudget()), testPolicy().Limits)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		images, base := 0, [2][4]float64{{0.5, 0.25, 0.125, 1}, {0.75, 0.5, 0.25, 1}}
		want := []string{NoticeSimplifiedAppearance}
		if tc.keep {
			images, base, want = 1, [2][4]float64{{1, 1, 1, 1}, {1, 1, 1, 1}}, nil
		}
		if len(model.images) != images || len(model.textures) != images || len(model.materials) != 2 || fmt.Sprint(notices) != fmt.Sprint(want) {
			t.Fatalf("%s: images = %d, textures = %d, materials = %d, notices = %v", name, len(model.images), len(model.textures), len(model.materials), notices)
		}
		for i, material := range model.materials {
			if material.base != base[i] || (material.baseTex != nil) != tc.keep {
				t.Errorf("%s: material %d base = %v, texture = %v", name, i, material.base, material.baseTex)
			}
		}
		if _, err := finishModel(context.Background(), model, testPolicy(), Result{Notices: notices}); err != nil {
			t.Errorf("%s: the model was refused: %v", name, err)
		}
	}
	// A header that declares more pixels than the profile holds is not dropped
	// here: the product check refuses it as a texture limit before any pixel is
	// decoded, as on the GLB route.
	model, notices, err := fbxModel(scene(fbx.Texture{MIME: "image/png", Data: pngHeader(100000, 100000)}), newMeter(context.Background(), testBudget()), testPolicy().Limits)
	if err != nil || len(model.images) != 1 {
		t.Fatalf("huge header: err = %v, images = %d", err, len(model.images))
	}
	var refusal *Refusal
	if _, err := finishModel(context.Background(), model, testPolicy(), Result{Notices: notices}); !errors.As(err, &refusal) || refusal.Reason != "limit_texture" {
		t.Errorf("huge header: err = %v, want limit_texture", err)
	}
}

// pngHeader is a PNG signature and IHDR chunk (with a valid CRC) declaring the
// given size, and nothing after it.
func pngHeader(width, height uint32) []byte {
	ihdr := make([]byte, 17)
	copy(ihdr, "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:], width)
	binary.BigEndian.PutUint32(ihdr[8:], height)
	ihdr[12], ihdr[13] = 8, 6 // 8-bit RGBA
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}
