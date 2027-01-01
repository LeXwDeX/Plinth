package imagewire_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"io"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// noisyPNG is a palette picture of random colours, which PNG packs into a byte
// or less a pixel until flattening writes three: a transparent corner and noise.
// JPEG gets it small where the colours are close (spread), and does not where a
// few are far apart.
func noisyPNG(t *testing.T, colours, spread int) []byte {
	t.Helper()
	random := rand.New(rand.NewPCG(1, 2))
	palette := color.Palette{color.NRGBA{}}
	for len(palette) < colours {
		palette = append(palette, color.NRGBA{R: uint8(random.IntN(spread)), G: uint8(random.IntN(spread)), B: uint8(random.IntN(spread)), A: 255})
	}
	picture := image.NewPaletted(image.Rect(0, 0, 200, 200), palette)
	for index := range picture.Pix {
		if index%200 >= 16 || index/200 >= 16 {
			picture.Pix[index] = uint8(1 + random.IntN(colours-1))
		}
	}
	return pngOf(t, picture)
}

// noisyReference builds an Offering whose limit is below the flattened PNG.
func noisyReference(limit int64, mediaTypes ...string) generation.StartRequest {
	offering := jsonImageOffering(&schema.AlphaFlatten{BackgroundColor: "#ffffff", MaxPixels: 1 << 20})
	parameter := &offering.Parameters[1]
	parameter.Label, parameter.MaxBytes, parameter.MediaTypes = "参考图", limit, mediaTypes
	return generation.StartRequest{
		Offering: offering, Input: json.RawMessage(`{"prompt":"p","reference_assets":["plain","a"]}`),
		InputAssets: map[string][]generation.InputAsset{"reference_assets": {
			{ID: "plain", MediaType: "image/png", OriginalFilename: "plain.png"},
			{ID: "a", MediaType: "image/webp", OriginalFilename: "board.webp"}}},
	}
}

func sentURIs(t *testing.T, request generation.StartRequest, assets compositeAssets) ([]any, error) {
	t.Helper()
	body, err := imagewire.Build(context.Background(), request, assets)
	if err != nil {
		return nil, err
	}
	return body["image"].([]any), nil
}

// #1485: a transparent source within the limit whose flattened PNG is over it
// is sent as JPEG, laid on the same colour, where the parameter takes JPEG. The
// pictures that fit keep the PNG they had.
func TestFlattenedPNGOverTheLimitIsSentAsJPEG1485(t *testing.T) {
	assets := compositeAssets{"plain": boardPNG(t, false), "a": noisyPNG(t, 256, 24)}
	roomy, err := sentURIs(t, noisyReference(1<<20, "image/png", "image/jpeg"), assets)
	if err != nil {
		t.Fatal(err)
	}
	flattened := int64(len(decodeURI(t, roomy[1], "image/png")))
	limit := flattened - 1

	sent, err := sentURIs(t, noisyReference(limit, "image/png", "image/jpeg"), assets)
	if err != nil {
		t.Fatalf("a picture that fits as JPEG was refused: %v", err)
	}
	if sent[0] != roomy[0] {
		t.Error("the picture that fits as PNG changed")
	}
	data := decodeURI(t, sent[1], "image/jpeg")
	picture, format, err := image.Decode(bytes.NewReader(data))
	if err != nil || format != "jpeg" || int64(len(data)) > limit || picture.Bounds().Dx() != 200 || picture.Bounds().Dy() != 200 {
		t.Fatalf("sent %s, %d bytes of at most %d, %v", format, len(data), limit, err)
	}
	if red, green, blue, _ := picture.At(4, 4).RGBA(); red>>8 < 245 || green>>8 < 245 || blue>>8 < 245 {
		t.Errorf("the transparent corner = %d,%d,%d, want the declared white", red>>8, green>>8, blue>>8)
	}
}

func decodeURI(t *testing.T, uri any, mediaType string) []byte {
	t.Helper()
	encoded, ok := strings.CutPrefix(uri.(string), "data:"+mediaType+";base64,")
	if !ok {
		t.Fatalf("sent %.40s, want %s", uri, mediaType)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The multipart file is named after what it carries.
func TestFlattenedJPEGPartIsNamedAfterItsFormat1485(t *testing.T) {
	source := noisyPNG(t, 256, 24)
	offering := multipartOffering()
	var limit int64 = 1 << 20
	encode := func() (string, string, []byte) {
		for index := range offering.Parameters {
			if offering.Parameters[index].Name == "reference_assets" {
				offering.Parameters[index].MaxBytes = limit
				offering.Parameters[index].MediaTypes = []string{"image/png", "image/jpeg", "image/webp"}
				offering.Parameters[index].Extensions = []string{"png", "jpg", "jpeg", "webp"}
				offering.Parameters[index].AlphaFlatten = &schema.AlphaFlatten{BackgroundColor: "#ffffff", MaxPixels: 1 << 20}
			}
		}
		reader, contentType, err := imagewire.EncodeMultipart(context.Background(), generation.StartRequest{
			Offering: offering, Input: json.RawMessage(`{"prompt":"p","reference_assets":["a"]}`),
			InputAssets: map[string][]generation.InputAsset{"reference_assets": {{ID: "a", MediaType: "image/webp", OriginalFilename: "board.webp"}}},
		}, compositeAssets{"a": source})
		if err != nil {
			t.Fatal(err)
		}
		_, params, _ := mime.ParseMediaType(contentType)
		form := multipart.NewReader(reader, params["boundary"])
		for {
			part, err := form.NextPart()
			if err != nil {
				t.Fatal(err)
			}
			if part.FormName() == "image[]" {
				data, err := io.ReadAll(part)
				if err != nil {
					t.Fatal(err)
				}
				return part.FileName(), part.Header.Get("Content-Type"), data
			}
		}
	}
	name, mediaType, data := encode()
	if name != "board.png" || mediaType != "image/png" {
		t.Fatalf("part = %q %q", name, mediaType)
	}
	limit = int64(len(data)) - 1
	if name, mediaType, data = encode(); name != "board.jpg" || mediaType != "image/jpeg" || int64(len(data)) > limit {
		t.Fatalf("part = %q %q, %d bytes of at most %d", name, mediaType, len(data), limit)
	}
}

// A picture that fits in no accepted format is refused in the Schema's words,
// naming which picture it is and never the internal parameter; JPEG is not used
// for a parameter that does not take it.
func TestFlattenedPictureThatDoesNotFitIsRefusedInPlainWords1485(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	english := application.Localization.Bundles["en"].Fields["runtime.generation_messages.input_image_flattened_too_large"]
	for name, c := range map[string]struct {
		colours, spread int
		types           []string
	}{
		"JPEG not taken":         {256, 24, []string{"image/png", "image/webp"}},
		"JPEG too large as well": {4, 256, []string{"image/png", "image/jpeg"}},
	} {
		t.Run(name, func(t *testing.T) {
			assets := compositeAssets{"plain": boardPNG(t, false), "a": noisyPNG(t, c.colours, c.spread)}
			request := noisyReference(int64(len(assets["a"])), c.types...)
			request.Offering.ExecutionMessages = application.Runtime.GenerationMessages
			_, err := sentURIs(t, request, assets)
			var provider *generation.ProviderError
			var refusal *schema.Error
			if !errors.As(err, &provider) || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable || !errors.As(err, &refusal) || !refusal.UserFacing {
				t.Fatalf("want a non-retryable refusal for the person, got %v", err)
			}
			text := provider.Failure.SafeDetail
			if !strings.Contains(text, "「参考图」的第 2 张图片") || strings.ContainsAny(text, "{}") || strings.Contains(text, "reference_assets") {
				t.Errorf("text = %q", text)
			}
			translated := refusal.LocalizedDetail(func(source string) string {
				if source == application.Runtime.GenerationMessages.InputImageFlattenedTooLarge {
					return english
				}
				return source
			})
			if !strings.HasPrefix(translated, "Image 2 of ") || strings.ContainsAny(translated, "{}") {
				t.Errorf("English text = %q", translated)
			}
			// A Catalog written before the text existed still names no parameter.
			request.Offering.ExecutionMessages = generation.ExecutionMessages{}
			_, err = sentURIs(t, request, assets)
			if !errors.As(err, &provider) || !strings.Contains(provider.Failure.SafeDetail, "「参考图」的第 2 张图片") || strings.Contains(provider.Failure.SafeDetail, "reference_assets") {
				t.Errorf("without the text: %v", err)
			}
		})
	}
}
