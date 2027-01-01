package schemaimages_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
)

// #1483: Qwen-Image 3.5 has no mask parameter (a mask field is taken and
// ignored), so the shipped edit sends the mask as its second reference picture.
// These run the real adapter against the fake, which follows only a mask that is
// right.

const qwenMaskPrompt = "图1是原图，图2是图1的蒙版：白色为重绘区域，黑色为必须保持不变的区域。只在白色区域内按下面的要求修改，没有另外要求时画风与原图一致。\n要求：%s\n输出完整的图1，不要输出蒙版。"

// paintedPicture is an opaque scene of smooth colours, with a clear strip on the
// left when asked.
func paintedPicture(width, height int, clearStrip bool) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			pixel := color.NRGBA{R: uint8(40 + x*120/width), G: uint8(60 + y*100/height), B: 150, A: 255}
			if clearStrip && x < width/8 {
				pixel = color.NRGBA{R: 9, G: 8, B: 7}
			}
			picture.SetNRGBA(x, y, pixel)
		}
	}
	return picture
}

// centreMask is the platform's mask: clear (redrawn) in the middle, with a soft
// rim of one pixel at each side of the split.
func centreMask(bounds image.Rectangle) (*image.NRGBA, image.Rectangle) {
	mask := image.NewNRGBA(bounds)
	draw.Draw(mask, bounds, image.NewUniform(color.NRGBA{A: 255}), image.Point{}, draw.Src)
	area := image.Rect(bounds.Dx()/4, bounds.Dy()/4, bounds.Dx()*3/4, bounds.Dy()*3/4)
	draw.Draw(mask, area.Inset(-1), image.NewUniform(color.NRGBA{A: 128}), image.Point{}, draw.Src)
	draw.Draw(mask, area, image.NewUniform(color.NRGBA{A: 127}), image.Point{}, draw.Src)
	draw.Draw(mask, area.Inset(1), image.Transparent, image.Point{}, draw.Src)
	return mask, area
}

func sentPictures(t *testing.T, body map[string]any) (pictures []image.Image, formats []string) {
	t.Helper()
	images, _ := body["image"].([]any)
	for index, value := range images {
		header, encoded, _ := strings.Cut(value.(string), ";base64,")
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		picture, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || header != "data:image/"+format {
			t.Fatalf("picture %d: %s holds %s, %v", index, header, format, err)
		}
		pictures, formats = append(pictures, picture), append(formats, format)
	}
	return pictures, formats
}

// wantRightMask checks what the upstream would not: opaque RGB, only black and
// white, the size of the picture before it.
func wantRightMask(t *testing.T, picture, mask image.Image, area image.Rectangle) {
	t.Helper()
	if mask.Bounds().Size() != picture.Bounds().Size() {
		t.Fatalf("mask %v beside a picture of %v", mask.Bounds(), picture.Bounds())
	}
	if model := mask.ColorModel(); model != color.RGBAModel { // the decoder's type for RGB without alpha
		t.Fatalf("the mask has an alpha channel or is no RGB picture: %T", mask)
	}
	for y := range mask.Bounds().Dy() {
		for x := range mask.Bounds().Dx() {
			want := color.RGBA{A: 255}
			if image.Pt(x, y).In(area) {
				want = color.RGBA{R: 255, G: 255, B: 255, A: 255}
			}
			if got := mask.At(x, y); got != want {
				t.Fatalf("mask pixel %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
}

// wantOnlyAreaChanged checks that what was not selected is the stored pixel,
// transparency included, and that the selection was redrawn.
func wantOnlyAreaChanged(t *testing.T, observation generation.Observation, base *image.NRGBA, area image.Rectangle) *image.NRGBA {
	t.Helper()
	if len(observation.Artifacts) != 1 {
		t.Fatalf("%d pictures", len(observation.Artifacts))
	}
	_, _, decoded := pictureOf(t, observation.Artifacts[0])
	if decoded.Bounds() != base.Rect {
		t.Fatalf("the result is %v, want %v", decoded.Bounds(), base.Rect)
	}
	out := image.NewNRGBA(base.Rect)
	changed := 0
	for y := range base.Rect.Dy() {
		for x := range base.Rect.Dx() {
			got, stored := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA), base.NRGBAAt(x, y)
			out.SetNRGBA(x, y, got)
			if image.Pt(x, y).In(area) {
				if got != stored {
					changed++
				}
			} else if got != stored && (got.A != 0 || stored.A != 0) {
				t.Fatalf("pixel %d,%d outside the selection = %v, want %v", x, y, got, stored)
			}
		}
	}
	if changed < area.Dx()*area.Dy()*9/10 {
		t.Fatalf("only %d pixels of the selection changed", changed)
	}
	return out
}

func maskInputs(picture, mask []byte, more ...generation.AssetID) map[string][]generation.InputAsset {
	references := []generation.InputAsset{{ID: "ref", MediaType: "image/png", Size: int64(len(picture))}}
	for _, id := range more {
		references = append(references, generation.InputAsset{ID: id, MediaType: "image/png"})
	}
	return map[string][]generation.InputAsset{"reference_assets": references,
		"mask": {{ID: "mask", MediaType: "image/png", Size: int64(len(mask))}}}
}

func TestQwenMaskedEditSendsTheMaskAsTheSecondPicture1483(t *testing.T) {
	stack, sent := newBailianStack(t)
	base := paintedPicture(640, 512, true)
	maskPicture, area := centreMask(base.Rect)
	picture, mask, second, third := encodedPNG(t, base), encodedPNG(t, maskPicture), solidPNG(48, 64), solidPNG(64, 48)
	store := officialAssetStore{"ref": picture, "mask": mask, "second": second, "third": third}

	observation, err := stack.startOffering(t, bailianImages, qwenImageToImage,
		`{"prompt":"画一只橘猫","reference_assets":["ref"],"mask":"mask","size":"640x512"}`, store, maskInputs(picture, mask))
	if err != nil {
		t.Fatal(err)
	}
	wantOnlyAreaChanged(t, observation, base, area)
	body := sent()[0]
	pictures, _ := sentPictures(t, body)
	if len(pictures) != 2 {
		t.Fatalf("%d pictures sent, want the original and its mask", len(pictures))
	}
	wantRightMask(t, pictures[0], pictures[1], area)
	if got := pictures[0].At(0, 0); got != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("the clear strip is sent as %v, want the declared white", got)
	}
	delete(body, "image")
	want := map[string]any{"model": "qwen-image-3.5", "n": float64(1), "prompt": fmt.Sprintf(qwenMaskPrompt, "画一只橘猫"), "size": "640x512",
		"force_rgba": false, "consistent_edit": true, "prompt_extend": false, "watermark": false, "response_format": "b64_json"}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("sent %v\nwant %v", body, want)
	}

	// Other references follow the mask, and the prompt says where its numbers went.
	observation, err = stack.startOffering(t, bailianImages, qwenImageToImage,
		`{"prompt":"换成图2的猫和 image 3 的帽子","reference_assets":["ref","second","third"],"mask":"mask","size":"640x512"}`, store, maskInputs(picture, mask, "second", "third"))
	if err != nil {
		t.Fatal(err)
	}
	wantOnlyAreaChanged(t, observation, base, area)
	body = sent()[1]
	images := body["image"].([]any)
	uri := func(data []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data) }
	if len(images) != 4 || images[2] != uri(second) || images[3] != uri(third) {
		t.Fatalf("%d pictures, or the other references are out of order", len(images))
	}
	numbered := "下面的要求按用户自己的图片编号，没有算上蒙版：要求里的“图1”或“image 1”是这里的第1张图；要求里的“图2”或“image 2”是这里的第3张图；要求里的“图3”或“image 3”是这里的第4张图；换成图2的猫和 image 3 的帽子"
	if body["prompt"] != fmt.Sprintf(qwenMaskPrompt, numbered) {
		t.Fatalf("prompt = %v", body["prompt"])
	}
}

// A board over the model's largest picture goes out scaled down with its mask,
// and the answer comes back enlarged; the rest keeps the stored pixels.
func TestQwenMaskedEditOfAPictureOverTheLargestSize1483(t *testing.T) {
	stack, sent := newBailianStack(t)
	base := paintedPicture(3072, 2304, true)
	maskPicture, area := centreMask(base.Rect)
	picture, mask := encodedPNG(t, base), encodedPNG(t, maskPicture)
	observation, err := stack.startOffering(t, bailianImages, qwenImageToImage,
		`{"prompt":"x","reference_assets":["ref"],"mask":"mask","size":"2364x1773"}`, officialAssetStore{"ref": picture, "mask": mask}, maskInputs(picture, mask))
	if err != nil {
		t.Fatal(err)
	}
	result := wantOnlyAreaChanged(t, observation, base, area)
	if got := result.NRGBAAt(1536, 1152); got.A != 255 || got.R < 200 {
		t.Errorf("the middle of the selection = %v, want the drawing", got)
	}
	pictures, _ := sentPictures(t, sent()[0])
	if size := pictures[0].Bounds().Size(); size != image.Pt(2364, 1773) || pictures[1].Bounds().Size() != size {
		t.Fatalf("sent %v and %v", pictures[0].Bounds(), pictures[1].Bounds())
	}
}

// The stored board may be over the 10 MB of one reference: what is sent is
// compressed to fit, and the result still keeps the stored pixels.
func TestQwenMaskedEditOfAPictureOverTheByteLimit1483(t *testing.T) {
	stack, sent := newBailianStack(t)
	base := image.NewNRGBA(image.Rect(0, 0, 2048, 2048))
	random := rand.New(rand.NewPCG(1, 2))
	for index := range base.Pix {
		base.Pix[index] = uint8(random.Uint32())
		if index%4 == 3 {
			base.Pix[index] = 255
		}
	}
	maskPicture, area := centreMask(base.Rect)
	picture, mask := encodedPNG(t, base), encodedPNG(t, maskPicture)
	if len(picture) <= 10_000_000 {
		t.Fatalf("the picture has only %d bytes", len(picture))
	}
	observation, err := stack.startOffering(t, bailianImages, qwenImageToImage,
		`{"prompt":"x","reference_assets":["ref"],"mask":"mask","size":"2048x2048"}`, officialAssetStore{"ref": picture, "mask": mask}, maskInputs(picture, mask))
	if err != nil {
		t.Fatal(err)
	}
	wantOnlyAreaChanged(t, observation, base, area)
	if pictures, formats := sentPictures(t, sent()[0]); !slices.Equal(formats, []string{"jpeg", "png"}) {
		t.Fatalf("sent %v", formats)
	} else {
		wantRightMask(t, pictures[0], pictures[1], area)
	}
}

// What the upstream would take and charge without following the mask is refused
// before a Task and, for a direct call of the adapter, before the request.
func TestQwenMaskedEditRefusals1483(t *testing.T) {
	stack, sent := newBailianStack(t)
	blank := func(width, height int) []byte {
		picture := image.NewPaletted(image.Rect(0, 0, width, height), color.Palette{color.Black, color.Transparent})
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, picture); err != nil {
			t.Fatal(err)
		}
		return encoded.Bytes()
	}
	for name, test := range map[string]struct {
		picture, mask []byte
		size, want    string
	}{
		"too long a shape":       {blank(900, 100), blank(900, 100), "1024x1024", "8:1"},
		"a mask of another size": {blank(640, 640), blank(640, 512), "640x640", "局部编辑蒙版"},
		"over the decode bound":  {blank(5000, 4100), blank(5000, 4100), "1024x1024", "20000000"},
		// An opaque black and white picture, as other tools use for a mask, marks nothing here.
		"a mask that selects nothing": {blank(640, 640), blank(640, 640), "640x640", "局部编辑蒙版"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := stack.startOffering(t, bailianImages, qwenImageToImage, fmt.Sprintf(`{"prompt":"x","reference_assets":["ref"],"mask":"mask","size":%q}`, test.size),
				officialAssetStore{"ref": test.picture, "mask": test.mask}, maskInputs(test.picture, test.mask))
			var refused *generation.ProviderError
			if !errors.As(err, &refused) || refused.Failure == nil || refused.Failure.Class != generation.FailureInvalidInput ||
				refused.Failure.Retryable {
				t.Fatalf("got %#v, want an input refusal", err)
			}
			if text := generation.UserFacingError(err); text == nil || !strings.Contains(text.Detail, test.want) {
				t.Fatalf("got %+v, want %q", text, test.want)
			}
		})
	}
	if got := len(sent()); got != 0 {
		t.Fatalf("%d refused edits reached the upstream", got)
	}
}

// A JPEG original has no alpha; it is sent as stored.
func TestQwenMaskedEditKeepsAnOpaquePicturesBytes1483(t *testing.T) {
	stack, sent := newBailianStack(t)
	base := paintedPicture(640, 640, false)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, base, nil); err != nil {
		t.Fatal(err)
	}
	maskPicture, _ := centreMask(base.Rect)
	mask := encodedPNG(t, maskPicture)
	inputs := maskInputs(encoded.Bytes(), mask)
	inputs["reference_assets"][0].MediaType = "image/jpeg"
	if _, err := stack.startOffering(t, bailianImages, qwenImageToImage, `{"prompt":"x","reference_assets":["ref"],"mask":"mask","size":"640x640"}`,
		officialAssetStore{"ref": encoded.Bytes(), "mask": mask}, inputs); err != nil {
		t.Fatal(err)
	}
	if got := sent()[0]["image"].([]any)[0]; got != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(encoded.Bytes()) {
		t.Fatal("an opaque picture within the limits was encoded again")
	}
}

// Encoding the picture and its mask takes a turn like the composition (#1443): a
// large board costs hundreds of MB there. Nothing is sent before its turn, and an
// edit cancelled while it waits is a retryable failure that sent nothing.
func TestQwenMaskedEditsAreEncodedInTurns1483(t *testing.T) {
	stack, sent := newBailianStack(t)
	base := paintedPicture(640, 640, false)
	maskPicture, _ := centreMask(base.Rect)
	picture, mask := encodedPNG(t, base), encodedPNG(t, maskPicture)
	offering, input := normalizedInput(t, catalogtest.LoadDefaultWithGeminiChatImages(t), qwenImageToImage,
		`{"prompt":"x","reference_assets":["ref"],"mask":"mask","size":"640x640"}`)
	adapter, err := schemaimages.New(schemaimages.Config{BaseURL: stack.base(bailianImages), APIKey: "test-key",
		HTTPClient: stack.server.Client(), InputAssets: officialAssetStore{"ref": picture, "mask": mask}})
	if err != nil {
		t.Fatal(err)
	}
	slots := schemaimages.ComposeSlots()
	for range cap(slots) {
		slots <- struct{}{}
	}
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() {
		_, err := adapter.Start(ctx, generation.StartRequest{TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
			Offering: offering, Input: input, InputAssets: maskInputs(picture, mask)})
		done <- err
	}()
	select {
	case err := <-done:
		t.Errorf("the edit did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
		cancel()
		var failed *generation.ProviderError
		if err := <-done; !errors.As(err, &failed) || failed.Failure == nil || failed.Failure.Class != generation.FailureTransport ||
			!failed.Failure.Retryable || failed.Failure.Ambiguous {
			t.Errorf("cancelled while waiting: %v", err)
		}
	}
	for range cap(slots) {
		<-slots
	}
	if got := len(sent()); got != 0 {
		t.Fatalf("%d requests were sent", got)
	}
}
