package modelimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

func convert(t *testing.T, id string, raw []byte) (Result, error) {
	t.Helper()
	format, ok := ByID(id)
	if !ok {
		t.Fatalf("format %s", id)
	}
	return format.Convert(context.Background(), raw, policy(), testBudget())
}

func mustConvert(t *testing.T, id string, raw []byte) Result {
	t.Helper()
	result, err := convert(t, id, raw)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	// The contract: whatever comes out passes static-glb-v1.
	if _, err := modelinput.ValidateGLBBytes(context.Background(), result.Body, policy()); err != nil {
		t.Fatalf("%s result fails static-glb-v1: %v", id, err)
	}
	return result
}

func reason(t *testing.T, err error) string {
	t.Helper()
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("not a refusal: %v", err)
	}
	return refusal.Reason
}

func TestImportSkinAndAnimationAreStrippedAndTheRestPoseIsBaked(t *testing.T) {
	raw := skinnedFigure().glb()
	// The fixture is refused by the strict profile, which is why the strip exists.
	if _, err := modelinput.ValidateGLBBytes(context.Background(), raw, policy()); err == nil {
		t.Fatal("fixture must carry skins and animations")
	}
	result := mustConvert(t, "glb", raw)
	if len(result.Notices) != 1 || result.Notices[0] != NoticeIgnoredMotion {
		t.Fatalf("notices = %v, want the ignored-motion notice", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	for _, key := range []string{"skins", "animations", "cameras", "extensionsUsed"} {
		if _, present := doc[key]; present {
			t.Errorf("result still has %q", key)
		}
	}
	nodes := doc["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("bones must be pruned, %d nodes remain: %v", len(nodes), nodes)
	}
	// 170 units stored in centimeters, skeleton scaled 0.01: 1.7 high, 1 wide.
	top, side := float32(0), float32(0)
	for _, p := range glbPositions(t, result.Body) {
		top, side = max(top, p[1]), max(side, p[0])
	}
	if math.Abs(float64(top)-1.7) > 1e-5 || math.Abs(float64(side)-0.5) > 1e-5 {
		t.Fatalf("baked size = %v x %v, want 1.7 x 0.5 (a naive strip would give 170 x 50)", top, side)
	}
}

func TestImportSkinnedBakeFollowsTheJointsOfASkeletonThatIsNotAtRest(t *testing.T) {
	b := skinnedFigure()
	// The head joint is stored 20 units above its bind position (y=120 world),
	// so vertices weighted to it move with it.
	b.doc["nodes"].([]any)[2].(map[string]any)["translation"] = []float64{0, 120, 0}
	result := mustConvert(t, "glb", b.glb())
	top := float32(0)
	for _, p := range glbPositions(t, result.Body) {
		top = max(top, p[1])
	}
	if math.Abs(float64(top)-1.9) > 1e-5 {
		t.Fatalf("top = %v, want 1.9 (170 + 20, scaled 0.01)", top)
	}
}

func TestImportPassThroughIsDecidedByTheStrictProfileNotByAbsentSkeletons(t *testing.T) {
	raw := plainQuad().glb()
	result := mustConvert(t, "glb", raw)
	if !bytes.Equal(result.Body, raw) || len(result.Notices) != 0 {
		t.Fatal("a GLB the strict profile accepts must come out byte-identical")
	}
	// Empty skins and animations arrays are refused by the profile ("key
	// present"), so they are rewritten, not passed through; nothing is said
	// about motion because there was none.
	b := plainQuad()
	b.doc["skins"], b.doc["animations"] = []any{}, []any{}
	rewritten := mustConvert(t, "glb", b.glb())
	if bytes.Equal(rewritten.Body, b.glb()) || len(rewritten.Notices) != 0 {
		t.Fatalf("empty arrays: rewritten=%v notices=%v", !bytes.Equal(rewritten.Body, b.glb()), rewritten.Notices)
	}
}

func TestImportConversionIsDeterministic(t *testing.T) {
	raw := skinnedFigure().glb()
	first, second := mustConvert(t, "glb", raw), mustConvert(t, "glb", raw)
	if !bytes.Equal(first.Body, second.Body) {
		t.Fatal("the same input produced different bytes")
	}
}

func TestImportMorphTargetsAndCamerasAreIgnoredWithAFeaturesNotice(t *testing.T) {
	b := plainQuad()
	targets := b.accessor(b.view(f32(0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0), 34962), 5126, 4, "VEC3", nil)
	primitive := b.doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	primitive["targets"] = []any{map[string]any{"POSITION": targets}}
	b.doc["meshes"].([]any)[0].(map[string]any)["weights"] = []float64{0.5}
	b.doc["cameras"] = []any{map[string]any{"type": "perspective", "perspective": map[string]any{"yfov": 1, "znear": 0.1}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0, "weights": []float64{0.5}}, map[string]any{"camera": 0}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0, 1}}}
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 1 || result.Notices[0] != NoticeIgnoredFeatures {
		t.Fatalf("notices = %v", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	if len(doc["nodes"].([]any)) != 1 {
		t.Fatalf("the camera node must be pruned: %v", doc["nodes"])
	}
}

func TestImportDracoAndMeshoptAreRefusedWithTheirOwnReason(t *testing.T) {
	b := plainQuad()
	b.doc["extensionsUsed"] = []string{"KHR_draco_mesh_compression"}
	b.doc["extensionsRequired"] = []string{"KHR_draco_mesh_compression"}
	_, err := convert(t, "glb", b.glb())
	if got := reason(t, err); got != "draco" {
		t.Fatalf("required Draco: %q", got)
	}
	// Not required, and the accessor has no bufferView: no fallback to read.
	b = plainQuad()
	b.doc["extensionsUsed"] = []string{"KHR_draco_mesh_compression"}
	primitive := b.doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	primitive["extensions"] = map[string]any{"KHR_draco_mesh_compression": map[string]any{"bufferView": 0, "attributes": map[string]any{"POSITION": 0}}}
	b.accessors[0].(map[string]any)["bufferView"] = nil
	delete(b.accessors[0].(map[string]any), "bufferView")
	_, err = convert(t, "glb", b.glb())
	if got := reason(t, err); got != "draco" {
		t.Fatalf("Draco without fallback: %q", got)
	}
	b = plainQuad()
	b.doc["extensionsUsed"] = []string{"EXT_meshopt_compression"}
	b.views[0].(map[string]any)["extensions"] = map[string]any{"EXT_meshopt_compression": map[string]any{"buffer": 0, "byteLength": 1, "count": 1, "byteStride": 4, "mode": "ATTRIBUTES"}}
	_, err = convert(t, "glb", b.glb())
	if got := reason(t, err); got != "meshopt" {
		t.Fatalf("meshopt view: %q", got)
	}
	// The layout gltfpack writes: a second, byte-less fallback buffer marked
	// with the extension, required or optional. Neither is "corrupt".
	for _, required := range []bool{true, false} {
		b = plainQuad()
		b.doc["extensionsUsed"] = []string{"EXT_meshopt_compression"}
		if required {
			b.doc["extensionsRequired"] = []string{"EXT_meshopt_compression"}
		}
		b.finish()
		b.doc["buffers"] = []any{
			map[string]any{"byteLength": b.bin.Len()},
			map[string]any{"byteLength": 64, "extensions": map[string]any{"EXT_meshopt_compression": map[string]any{"fallback": true}}},
		}
		encoded, marshalErr := json.Marshal(b.doc)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		_, err = convert(t, "glb", frameGLB(encoded, b.bin.Bytes()))
		if got := reason(t, err); got != "meshopt" {
			t.Fatalf("meshopt fallback buffer (required=%v): %q", required, got)
		}
	}
}

func TestImportUnknownRequiredExtensionIsRefusedByNameAndUnknownOptionalIsStripped(t *testing.T) {
	b := plainQuad()
	b.doc["extensionsUsed"] = []string{"VENDOR_unknown_effect"}
	b.doc["extensionsRequired"] = []string{"VENDOR_unknown_effect"}
	_, err := convert(t, "glb", b.glb())
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Reason != "required_extension" || refusal.Arg != "VENDOR_unknown_effect" {
		t.Fatalf("got %v", err)
	}
	// The extension name travels as the message's one argument: the Schema
	// words the sentence, Go only supplies the safe name.
	if domain := refusal.DomainError("test"); domain.DetailKey != "failure.reason.import_required_extension" ||
		len(domain.DetailValues) != 2 || domain.DetailValues[0] != "{detail}" || domain.DetailValues[1] != "VENDOR_unknown_effect" {
		t.Fatalf("the refusal must carry its key and the extension name: %+v", domain)
	}
	b = plainQuad()
	b.doc["extensionsUsed"] = []string{"VENDOR_unknown_effect"}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0, "extensions": map[string]any{"VENDOR_unknown_effect": map[string]any{}}}}
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 1 || result.Notices[0] != NoticeIgnoredFeatures {
		t.Fatalf("optional unknown extension on a node: notices %v", result.Notices)
	}
	// A hostile name cannot smuggle text into the message.
	hostile := plainQuad()
	name := "evil<script>_" + strings.Repeat("x", 200)
	hostile.doc["extensionsRequired"] = []string{name}
	_, err = convert(t, "glb", hostile.glb())
	errors.As(err, &refusal)
	if strings.ContainsAny(refusal.Arg, "<>") || len(refusal.Arg) > 48 {
		t.Fatalf("unsafe argument %q", refusal.Arg)
	}
}

func TestImportQuantizedGeometryIsReadAsFloats(t *testing.T) {
	b := newDoc()
	// KHR_mesh_quantization: int16 positions (scaled by the node) and
	// normalized uint16 texture coordinates.
	positions := b.accessor(b.view(i16(0, 0, 0, 0, 100, 0, 0, 0, 100, 0, 0, 0, 100, 100, 0, 0), 34962), 5122, 4, "VEC3", nil)
	// int16 VEC3 has a 6-byte element: use a stride of 8 so every element is 4-aligned.
	b.views[len(b.views)-1].(map[string]any)["byteStride"] = 8
	uvs := b.accessor(b.view(u16(0, 0, 65535, 0, 0, 65535, 65535, 65535), 34962), 5123, 4, "VEC2", map[string]any{"normalized": true})
	indices := b.accessor(b.view(u16(0, 1, 2, 2, 1, 3), 34963), 5123, 6, "SCALAR", nil)
	b.doc["extensionsUsed"] = []string{"KHR_mesh_quantization"}
	b.doc["extensionsRequired"] = []string{"KHR_mesh_quantization"}
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]any{"POSITION": positions, "TEXCOORD_0": uvs}, "indices": indices}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0, "scale": []float64{0.01, 0.01, 0.01}}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 0 {
		t.Fatalf("quantization is converted silently, notices %v", result.Notices)
	}
	got := glbPositions(t, result.Body)
	if len(got) != 4 || got[3] != [3]float32{100, 100, 0} {
		t.Fatalf("positions = %v", got)
	}
	nodes := glbJSON(t, result.Body)["nodes"].([]any)
	if scale := nodes[0].(map[string]any)["scale"].([]any)[0].(float64); math.Abs(scale-0.01) > 1e-12 {
		t.Fatalf("node scale kept as %v", scale)
	}
}

func TestImportSparseAccessorIsMadeDense(t *testing.T) {
	b := newDoc()
	// Four vertices, none stored; the sparse part sets vertices 1..3.
	sparseIndices := b.view(u16(1, 2, 3, 0), 0)
	sparseValues := b.view(f32(1, 0, 0, 1, 1, 0, 0, 1, 0), 0)
	b.accessors = append(b.accessors, map[string]any{
		"componentType": 5126, "count": 4, "type": "VEC3",
		"sparse": map[string]any{"count": 3, "indices": map[string]any{"bufferView": sparseIndices, "componentType": 5123}, "values": map[string]any{"bufferView": sparseValues}},
	})
	indices := b.accessor(b.view(u16(0, 1, 2, 0, 2, 3), 34963), 5123, 6, "SCALAR", nil)
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]any{"POSITION": 0}, "indices": indices}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	result := mustConvert(t, "glb", b.glb())
	got := glbPositions(t, result.Body)
	want := [][3]float32{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("positions = %v, want %v", got, want)
		}
	}
}

// texturedQuad adds a 2x2 PNG texture and TEXCOORD_0 to a plain quad.
func texturedQuad(extra func(material, texture map[string]any, b *docBuilder)) *docBuilder {
	return texturedQuadImage(pngBytes(), "image/png", extra)
}

// texturedQuadImage is texturedQuad with the embedded image's bytes and declared type given.
func texturedQuadImage(data []byte, mime string, extra func(material, texture map[string]any, b *docBuilder)) *docBuilder {
	b := newDoc()
	attributes := b.quad(unitQuad)
	attributes["TEXCOORD_0"] = b.accessor(b.view(f32(0, 0, 1, 0, 1, 1, 0, 1), 34962), 5126, 4, "VEC2", nil)
	image := b.view(data, 0)
	texture := map[string]any{"source": 0}
	material := map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}
	if extra != nil {
		extra(material, texture, b)
	}
	b.doc["images"] = []any{map[string]any{"bufferView": image, "mimeType": mime}}
	b.doc["textures"] = []any{texture}
	b.doc["materials"] = []any{material}
	b.doc["meshes"] = []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": b.quadIndices(), "material": 0}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0}}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	return b
}

func TestImportTextureTransformIsBakedIntoTheTextureCoordinates(t *testing.T) {
	b := texturedQuad(func(material, _ map[string]any, b *docBuilder) {
		b.doc["extensionsUsed"] = []string{"KHR_texture_transform"}
		material["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"] = map[string]any{"index": 0, "extensions": map[string]any{
			"KHR_texture_transform": map[string]any{"offset": []float64{0.25, 0.5}, "scale": []float64{0.5, 0.5}},
		}}
	})
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 0 {
		t.Fatalf("a bakeable transform is silent, notices %v", result.Notices)
	}
	document, bin, _ := splitGLB(result.Body)
	var doc gDoc
	if err := json.Unmarshal(document, &doc); err != nil {
		t.Fatal(err)
	}
	accessor := doc.Accessors[doc.Meshes[0].Primitives[0].Attributes["TEXCOORD_0"]]
	view := doc.BufferViews[*accessor.BufferView]
	read := func(i int) [2]float32 {
		at := view.ByteOffset + 8*i
		return [2]float32{math.Float32frombits(uint32(bin[at]) | uint32(bin[at+1])<<8 | uint32(bin[at+2])<<16 | uint32(bin[at+3])<<24),
			math.Float32frombits(uint32(bin[at+4]) | uint32(bin[at+5])<<8 | uint32(bin[at+6])<<16 | uint32(bin[at+7])<<24)}
	}
	// uv (1,1) -> scale 0.5 -> (0.5,0.5) -> offset -> (0.75, 1.0)
	if got := read(2); math.Abs(float64(got[0])-0.75) > 1e-6 || math.Abs(float64(got[1])-1) > 1e-6 {
		t.Fatalf("transformed uv = %v", got)
	}
}

func TestImportSpecularGlossinessBecomesBaseColor(t *testing.T) {
	b := texturedQuad(func(material, _ map[string]any, b *docBuilder) {
		b.doc["extensionsUsed"] = []string{"KHR_materials_pbrSpecularGlossiness"}
		delete(material, "pbrMetallicRoughness")
		material["extensions"] = map[string]any{"KHR_materials_pbrSpecularGlossiness": map[string]any{
			"diffuseFactor": []float64{0.2, 0.4, 0.6, 1}, "diffuseTexture": map[string]any{"index": 0}, "glossinessFactor": 0.75,
		}}
	})
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 1 || result.Notices[0] != NoticeSimplifiedAppearance {
		t.Fatalf("notices = %v", result.Notices)
	}
	material := glbJSON(t, result.Body)["materials"].([]any)[0].(map[string]any)["pbrMetallicRoughness"].(map[string]any)
	if _, ok := material["baseColorTexture"]; !ok {
		t.Fatal("the diffuse texture must become the base color texture, not vanish into a white model")
	}
	if factor := material["baseColorFactor"].([]any); factor[2].(float64) != 0.6 {
		t.Fatalf("diffuse factor lost: %v", factor)
	}
	if material["metallicFactor"].(float64) != 0 || material["roughnessFactor"].(float64) != 0.25 {
		t.Fatalf("metallic/roughness = %v", material)
	}
}

func TestImportBasisuOnlyTextureIsDroppedNotTheModel(t *testing.T) {
	b := texturedQuad(func(_, texture map[string]any, b *docBuilder) {
		b.doc["extensionsUsed"] = []string{"KHR_texture_basisu"}
		delete(texture, "source")
		texture["extensions"] = map[string]any{"KHR_texture_basisu": map[string]any{"source": 0}}
	})
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 1 || result.Notices[0] != NoticeSimplifiedAppearance {
		t.Fatalf("notices = %v", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	if _, textured := doc["textures"]; textured {
		t.Fatal("the texture must be gone")
	}
}

func TestImportLightsInstancingAndVariantsAreStrippedAsFeatures(t *testing.T) {
	b := plainQuad()
	b.doc["extensionsUsed"] = []string{"KHR_lights_punctual", "EXT_mesh_gpu_instancing", "KHR_materials_variants"}
	b.doc["extensions"] = map[string]any{"KHR_lights_punctual": map[string]any{"lights": []any{map[string]any{"type": "point"}}}}
	b.doc["nodes"] = []any{map[string]any{"mesh": 0, "extensions": map[string]any{"EXT_mesh_gpu_instancing": map[string]any{"attributes": map[string]any{"TRANSLATION": 0}}}}}
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 1 || result.Notices[0] != NoticeIgnoredFeatures {
		t.Fatalf("notices = %v", result.Notices)
	}
}

func TestImportNodeMatricesBecomeTransformsAndSharedMeshesStayShared(t *testing.T) {
	b := plainQuad()
	b.doc["nodes"] = []any{
		map[string]any{"children": []any{1, 2}, "matrix": []float64{2, 0, 0, 0, 0, 2, 0, 0, 0, 0, 2, 0, 5, 0, 0, 1}},
		map[string]any{"mesh": 0}, map[string]any{"mesh": 0, "translation": []float64{0, 1, 0}},
	}
	b.doc["scenes"] = []any{map[string]any{"nodes": []any{0}}}
	b.doc["skins"] = []any{} // refused by the strict profile, so the file is rewritten
	result := mustConvert(t, "glb", b.glb())
	doc := glbJSON(t, result.Body)
	if len(doc["meshes"].([]any)) != 1 {
		t.Fatalf("a mesh used twice must stay one mesh, got %d", len(doc["meshes"].([]any)))
	}
	root := doc["nodes"].([]any)[0].(map[string]any)
	if root["translation"].([]any)[0].(float64) != 5 || root["scale"].([]any)[0].(float64) != 2 {
		t.Fatalf("matrix not decomposed: %v", root)
	}
	// A sheared matrix cannot be a node transform.
	b = plainQuad()
	b.doc["nodes"] = []any{map[string]any{"mesh": 0, "matrix": []float64{1, 0, 0, 0, 1, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}}}
	_, err := convert(t, "glb", b.glb())
	if got := reason(t, err); got != "unsupported_transform" {
		t.Fatalf("shear: %q", got)
	}
}

func TestImportStaticModelWithNoTriangleMeshIsRefused(t *testing.T) {
	b := plainQuad()
	b.doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)["mode"] = 1
	_, err := convert(t, "glb", b.glb())
	if got := reason(t, err); got != "no_geometry" {
		t.Fatalf("lines only: %q", got)
	}
}

func TestImportHostileDocumentsAreBoundedBeforeTheyAreDecoded(t *testing.T) {
	// A million-plus structural tokens in a small file.
	hostile := []byte(`{"asset":{"version":"2.0"},"nodes":[` + strings.Repeat(`{},`, 400000) + `{}]}`)
	small := policy()
	small.Limits.MaxElements = 100000
	small.Limits.MaxJSONBytes = 16 << 20
	small.Limits.MaxBytes = 16 << 20
	glb, _ := ByID("glb")
	_, err := glb.Convert(context.Background(), frameGLB(hostile, nil), small, testBudget())
	if got := reason(t, err); got != "limit_work" {
		t.Fatalf("token flood: %q", got)
	}
	// An accessor that claims two billion elements and stores none.
	b := plainQuad()
	b.accessors[0].(map[string]any)["count"] = 2000000000
	delete(b.accessors[0].(map[string]any), "min")
	delete(b.accessors[0].(map[string]any), "max")
	_, err = convert(t, "glb", b.glb())
	if got := reason(t, err); got != "limit_geometry" && got != "corrupt" {
		t.Fatalf("huge accessor count: %q", got)
	}
	// Work budget: a tiny budget refuses a real file.
	glbFormat, _ := ByID("glb")
	tiny := testBudget()
	tiny.MaxWork = 3
	_, err = glbFormat.Convert(context.Background(), skinnedFigure().glb(), policy(), tiny)
	if got := reason(t, err); got != "limit_work" {
		t.Fatalf("work budget: %q", got)
	}
	// A canceled context is a cancellation, never a refusal.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := glbFormat.Convert(ctx, skinnedFigure().glb(), policy(), testBudget()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestImportGLTFWithEmbeddedBufferImportsAndExternalBufferIsRefused(t *testing.T) {
	result := mustConvert(t, "gltf", plainQuad().gltf(false))
	if len(result.Body) == 0 {
		t.Fatal("no body")
	}
	_, err := convert(t, "gltf", plainQuad().gltf(true))
	if got := reason(t, err); got != "external_buffer" {
		t.Fatalf("external .bin: %q", got)
	}
	// An external image drops the texture and says so; the model stays.
	b := texturedQuad(nil)
	b.doc["images"] = []any{map[string]any{"uri": "texture.png"}}
	got := mustConvert(t, "gltf", b.gltf(false))
	if len(got.Notices) != 1 || got.Notices[0] != NoticeExternalIgnored {
		t.Fatalf("notices = %v", got.Notices)
	}
	// A skinned glTF strips like a skinned GLB.
	skinned := mustConvert(t, "gltf", skinnedFigure().gltf(false))
	if len(skinned.Notices) != 1 || skinned.Notices[0] != NoticeIgnoredMotion {
		t.Fatalf("notices = %v", skinned.Notices)
	}
}

// A node matrix with a zero-scale axis keeps the rotation of its other axes:
// recomposing the decomposed transform gives the same matrix.
func TestImportDecomposeKeepsRotationOfAFlattenedNode(t *testing.T) {
	s := math.Sqrt(0.5)
	for _, scale := range [][3]float64{{1, 0, 1}, {0, 2, 1}, {1, 1, 0}, {0, 0, 3}, {2, 0, 0}, {0, 1, 0}} {
		for _, q := range [][4]float64{{0, s, 0, s}, {s, 0, 0, s}, {0.5, 0.5, 0.5, 0.5}} {
			m := fromTRS([3]float64{1, 2, 3}, q, scale)
			translation, rotation, decomposed, ok := m.decompose()
			back := fromTRS(translation, rotation, decomposed)
			for i := range m {
				if !ok || math.Abs(m[i]-back[i]) > 1e-9 {
					t.Fatalf("scale %v rotation %v: element %d is %v, recomposed %v", scale, q, i, m[i], back[i])
				}
			}
		}
	}
}

// A texture whose coordinate set the primitive lacks is dropped with its image:
// nothing in the result references it, so its bytes and pixels stay out.
func TestImportTextureWithoutItsCoordinateSetLeavesNoImage(t *testing.T) {
	b := texturedQuad(nil)
	primitive := b.doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	delete(primitive["attributes"].(map[string]any), "TEXCOORD_0")
	result := mustConvert(t, "glb", b.glb())
	if len(result.Notices) != 1 || result.Notices[0] != NoticeSimplifiedAppearance {
		t.Fatalf("notices = %v", result.Notices)
	}
	doc := glbJSON(t, result.Body)
	for _, key := range []string{"images", "textures"} {
		if _, kept := doc[key]; kept {
			t.Fatalf("%s kept for a texture nothing can use: %v", key, doc[key])
		}
	}
}
