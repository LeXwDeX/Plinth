package modelimport

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/local/fbx"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// #1070: an embedded texture whose header reads but whose pixel data is damaged
// (a PNG cut inside its IDAT, a JPEG cut inside its scan) drops that texture
// with the simplified-appearance notice instead of failing the whole import as
// corrupt_texture, on the GLB/glTF route and on the FBX route alike.

// noisyImage is big enough that cutting its encoding leaves the header intact
// and the pixel data short.
func noisyImage() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x*7 + y*13), G: uint8(x * y), B: uint8(255 - x*5), A: 255})
		}
	}
	return img
}

func damagedPNG(t testing.TB) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, noisyImage()); err != nil {
		t.Fatal(err)
	}
	return damaged(t, out.Bytes(), "png")
}

func damagedJPEG(t testing.TB) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, noisyImage(), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return damaged(t, out.Bytes(), "jpeg")
}

// damaged cuts the tail off an encoding and proves the premise of the test: the
// header still reads, the pixels do not.
func damaged(t testing.TB, whole []byte, format string) []byte {
	t.Helper()
	cut := whole[:len(whole)-len(whole)/3]
	config, got, err := image.DecodeConfig(bytes.NewReader(cut))
	if err != nil || got != format || config.Width != 32 || config.Height != 32 {
		t.Fatalf("premise: header of the damaged %s does not read: %v %q %+v", format, err, got, config)
	}
	if _, _, err := image.Decode(bytes.NewReader(cut)); err == nil {
		t.Fatalf("premise: the damaged %s decodes", format)
	}
	return cut
}

func TestImportGLBDamagedTexturePixelsDropTheTextureNotTheImport(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		mime string
	}{
		"png":  {damagedPNG(t), "image/png"},
		"jpeg": {damagedJPEG(t), "image/jpeg"},
	} {
		raw := texturedQuadImage(tc.data, tc.mime, nil).glb()
		// Before the fix this ended as corrupt_texture: the product check decodes the pixels.
		if _, err := modelinput.ValidateGLBBytes(context.Background(), raw, policy()); err == nil {
			t.Fatalf("%s: the damaged source passes static-glb-v1 as it is", name)
		}
		result := mustConvert(t, "glb", raw)
		if fmt.Sprint(result.Notices) != fmt.Sprint([]string{NoticeSimplifiedAppearance}) {
			t.Fatalf("%s: notices = %v", name, result.Notices)
		}
		doc := glbJSON(t, result.Body)
		for _, key := range []string{"images", "textures"} {
			if _, kept := doc[key]; kept {
				t.Errorf("%s: %s kept for a texture that does not decode: %v", name, key, doc[key])
			}
		}
		material := doc["materials"].([]any)[0].(map[string]any)
		if pbr, _ := material["pbrMetallicRoughness"].(map[string]any); pbr["baseColorTexture"] != nil {
			t.Errorf("%s: the material still points at the dropped texture: %v", name, material)
		}
	}
	// A self-contained glTF carries the image as a data URI: same verdict.
	b := texturedQuadImage(damagedPNG(t), "image/png", nil)
	b.doc["images"] = []any{map[string]any{"uri": "data:image/png;base64," + base64.StdEncoding.EncodeToString(damagedPNG(t))}}
	result := mustConvert(t, "gltf", b.gltf(false))
	if fmt.Sprint(result.Notices) != fmt.Sprint([]string{NoticeSimplifiedAppearance}) {
		t.Fatalf("gltf data URI: notices = %v", result.Notices)
	}
}

// A texture that does decode is untouched: the whole-file passthrough and the
// rewritten route both keep it and raise no notice.
func TestImportGLBReadableTextureStillKept(t *testing.T) {
	for name, build := range map[string]func() *docBuilder{
		"through": func() *docBuilder { return texturedQuad(nil) },
		"rewritten": func() *docBuilder {
			b := texturedQuad(nil)
			b.doc["extensionsUsed"] = []string{"KHR_lights_punctual"}
			return b
		},
	} {
		result := mustConvert(t, "glb", build().glb())
		if len(result.Notices) != 0 {
			t.Errorf("%s: notices = %v", name, result.Notices)
		}
		if images, _ := glbJSON(t, result.Body)["images"].([]any); len(images) != 1 {
			t.Errorf("%s: images = %v", name, images)
		}
	}
}

func TestImportFBXDamagedTexturePixelsDropTheTextureNotTheImport(t *testing.T) {
	for name, texture := range map[string]fbx.Texture{
		"png":  {MIME: "image/png", Data: damagedPNG(t)},
		"jpeg": {MIME: "image/jpeg", Data: damagedJPEG(t)},
	} {
		p := fbx.Primitive{Positions: []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}, Normals: []float32{0, 0, 1, 0, 0, 1, 0, 0, 1}, UVs: []float32{0, 0, 1, 0, 0, 1}, Indices: []uint32{0, 1, 2}}
		scene := &fbx.Result{Materials: []fbx.Material{{BaseColor: [4]float32{0.5, 0.25, 0.125, 1}, Texture: 0}}, Textures: []fbx.Texture{texture}, Primitives: []fbx.Primitive{p}}
		model, notices, err := fbxModel(scene, newMeter(context.Background(), testBudget()), testPolicy().Limits)
		if err != nil {
			t.Fatalf("%s: damaged pixels failed the import: %v", name, err)
		}
		if fmt.Sprint(notices) != fmt.Sprint([]string{NoticeSimplifiedAppearance}) || len(model.images) != 0 || model.materials[0].baseTex != nil {
			t.Fatalf("%s: notices = %v, images = %d, base texture = %v", name, notices, len(model.images), model.materials[0].baseTex)
		}
		// Flat in its own diffuse colour, as for a header that cannot be read.
		if model.materials[0].base != [4]float64{0.5, 0.25, 0.125, 1} {
			t.Errorf("%s: base colour = %v", name, model.materials[0].base)
		}
		if _, err := finishModel(context.Background(), model, testPolicy(), Result{Notices: notices}); err != nil {
			t.Errorf("%s: the model without the texture was refused: %v", name, err)
		}
	}
}

// The decode is bounded and metered, and it never adds a refusal of its own: an
// image over a pixel ceiling or past the decode allowance is left to the product
// check, which refuses it with its own reason as before; only a canceled
// context is an error.
func TestTextureDecodeIsBoundedAndNeverRefuses(t *testing.T) {
	data := damagedPNG(t)
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	limits := testPolicy().Limits
	fresh := func() *meter { return newMeter(context.Background(), testBudget()) }

	m := fresh()
	if ok, err := m.textureDecodes(data, config, format, limits); err != nil || ok {
		t.Fatalf("damaged pixels within the bounds: ok = %v, err = %v", ok, err)
	}
	if want := testBudget().MaxWork - 2*32*32; m.imageLeft != want || m.imagePixels != 32*32 || m.left != testBudget().MaxWork {
		t.Errorf("work: imageLeft = %d (want %d), imagePixels = %d, geometry allowance = %d", m.imageLeft, want, m.imagePixels, m.left)
	}
	// Over the per-image pixel ceiling: not decoded, not judged, not charged.
	tight := limits
	tight.MaxImagePixels = 32*32 - 1
	m = fresh()
	if ok, err := m.textureDecodes(data, config, format, tight); err != nil || !ok || m.imageLeft != testBudget().MaxWork {
		t.Errorf("over the image ceiling: ok = %v, err = %v, imageLeft = %d", ok, err, m.imageLeft)
	}
	// Over what is left of the total pixel ceiling.
	tight = limits
	tight.MaxTotalImagePixels = 32 * 32
	m = fresh()
	m.imagePixels = 1
	if ok, err := m.textureDecodes(data, config, format, tight); err != nil || !ok {
		t.Errorf("over the total ceiling: ok = %v, err = %v", ok, err)
	}
	// Past the decode allowance of max_work.
	m = fresh()
	m.imageLeft = 2*32*32 - 1
	if ok, err := m.textureDecodes(data, config, format, limits); err != nil || !ok || m.imageLeft != 2*32*32-1 {
		t.Errorf("over the work allowance: ok = %v, err = %v", ok, err)
	}
	// The allowance is the texture's own: it never takes work from the geometry.
	if m = fresh(); m.imageLeft != m.left {
		t.Errorf("allowance %d is not max_work %d", m.imageLeft, m.left)
	}
	// A canceled import is a cancellation, not a verdict on the texture.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newMeter(ctx, testBudget()).textureDecodes(data, config, format, limits); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: err = %v", err)
	}
}
