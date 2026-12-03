package imagewire_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #801: a source over the alpha_flatten pixel bound is refused before any
// request body exists, as a non-retryable invalid_input carrying the Schema
// text, instead of failing inside the multipart pipe where the HTTP client
// read it as a transport failure.

const pixelTemplate = "「{label}」{width}×{height} > {max_pixels}，缩小到 {suggested_width}×{suggested_height}"

func pixelLimitedMultipart(maxPixels int64) generation.Offering {
	offering := multipartOffering()
	offering.ExecutionMessages.InputImagePixels = pixelTemplate
	for index := range offering.Parameters {
		if offering.Parameters[index].Name == "reference_assets" {
			offering.Parameters[index].Label = "参考图"
			offering.Parameters[index].MaxBytes = 1 << 20
			offering.Parameters[index].AlphaFlatten = &schema.AlphaFlatten{
				BackgroundColor: "#ffffff", MaxPixels: maxPixels,
				KeepWhen: []schema.ParameterCondition{{Parameter: "background", Operator: "equals", Value: json.RawMessage(`"transparent"`)}},
			}
		}
	}
	offering.Parameters = append(offering.Parameters, generation.Parameter{Name: "background", Type: "select"})
	return offering
}

func pixelRequest(offering generation.Offering, input string) generation.StartRequest {
	return generation.StartRequest{
		Offering:    offering,
		Input:       json.RawMessage(input),
		InputAssets: map[string][]generation.InputAsset{"reference_assets": {{ID: "a", MediaType: "image/png", OriginalFilename: "board.png"}}},
	}
}

func requirePixelRefusal(t *testing.T, err error, want string) {
	t.Helper()
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		t.Fatalf("want a classified provider refusal, got %T %v", err, err)
	}
	if provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable || generation.UserRetryable(provider.Failure) {
		t.Fatalf("want a non-retryable invalid_input, got %+v", provider.Failure)
	}
	refusal := generation.UserFacingError(err)
	if refusal == nil || refusal.Detail != want {
		t.Fatalf("refusal = %v, want %q", refusal, want)
	}
	if provider.Failure.SafeDetail != want {
		t.Fatalf("SafeDetail = %q, want the Schema text %q", provider.Failure.SafeDetail, want)
	}
	if strings.Contains(provider.Failure.SafeDetail, "reference_assets") {
		t.Fatalf("SafeDetail must not name the internal parameter: %q", provider.Failure.SafeDetail)
	}
}

func TestEncodeMultipartRefusesAnOversizedSourceBeforeTheBody(t *testing.T) {
	// boardPNG is 4×2 = 8 pixels; a limit of 7 refuses it.
	assets := &fixtureAssets{data: boardPNG(t, false)}
	reader, _, err := imagewire.EncodeMultipart(context.Background(),
		pixelRequest(pixelLimitedMultipart(7), `{"prompt":"p","reference_assets":["a"]}`), assets)
	if reader != nil {
		t.Fatalf("no request body may be produced for a refused source")
	}
	requirePixelRefusal(t, err, "「参考图」4×2 > 7，缩小到 3×1")
}

func TestBuildRefusesAnOversizedSourceWithTheSameRefusal(t *testing.T) {
	_, err := imagewire.Build(context.Background(),
		pixelRequest(pixelLimitedMultipart(7), `{"prompt":"p","reference_assets":["a"]}`), &fixtureAssets{data: boardPNG(t, false)})
	requirePixelRefusal(t, err, "「参考图」4×2 > 7，缩小到 3×1")
}

func TestCheckInputLimitsFollowsTheRuleThatApplies(t *testing.T) {
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 4, 2)), nil); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		limit int64
		input string
		data  []byte
	}{
		{"within the limit", 8, `{"prompt":"p","reference_assets":["a"]}`, boardPNG(t, false)},
		{"kept transparent", 7, `{"prompt":"p","reference_assets":["a"],"background":"transparent"}`, boardPNG(t, false)},
		{"a JPEG is sent unflattened", 7, `{"prompt":"p","reference_assets":["a"]}`, jpegBytes.Bytes()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			request := pixelRequest(pixelLimitedMultipart(c.limit), c.input)
			assets := &fixtureAssets{data: c.data}
			if err := imagewire.CheckInputLimits(context.Background(), request.Offering, request.Input, request.InputAssets, assets); err != nil {
				t.Fatalf("the source must pass: %v", err)
			}
			if _, _, err := imagewire.EncodeMultipart(context.Background(), request, assets); err != nil {
				t.Fatalf("the source must still be encoded: %v", err)
			}
		})
	}
	t.Run("pre-admission refuses the same source", func(t *testing.T) {
		request := pixelRequest(pixelLimitedMultipart(7), `{"prompt":"p","reference_assets":["a"]}`)
		err := imagewire.CheckInputLimits(context.Background(), request.Offering, request.Input, request.InputAssets, &fixtureAssets{data: boardPNG(t, false)})
		requirePixelRefusal(t, err, "「参考图」4×2 > 7，缩小到 3×1")
	})
}

func TestPixelRefusalWithoutSchemaTextKeepsAPublicDiagnostic(t *testing.T) {
	offering := pixelLimitedMultipart(7)
	offering.ExecutionMessages.InputImagePixels = ""
	_, _, err := imagewire.EncodeMultipart(context.Background(),
		pixelRequest(offering, `{"prompt":"p","reference_assets":["a"]}`), &fixtureAssets{data: boardPNG(t, false)})
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable {
		t.Fatalf("want a non-retryable invalid_input, got %v", err)
	}
	if generation.UserFacingError(err) != nil {
		t.Fatalf("no Schema text means no UserFacing refusal")
	}
	if got := provider.Failure.SafeDetail; !strings.Contains(got, "参考图") || strings.Contains(got, "reference_assets") {
		t.Fatalf("diagnostic %q must name only the public label", got)
	}
}

// A stored file over max_bytes is refused the same way: every asset is read
// under that bound, so the encoder would otherwise fail inside the pipe.
func TestEncodeMultipartRefusesAnOversizedFileBeforeTheBody(t *testing.T) {
	offering := pixelLimitedMultipart(64)
	offering.ExecutionMessages.InputImageTooLarge = "「{label}」{size} > {limit}，请压缩或缩图"
	for index := range offering.Parameters {
		if offering.Parameters[index].Name == "reference_assets" {
			offering.Parameters[index].MaxBytes = 1 << 20
		}
	}
	request := pixelRequest(offering, `{"prompt":"p","reference_assets":["a"]}`)
	request.InputAssets["reference_assets"][0].Size = 3 << 20
	request.InputAssets["reference_assets"][0].MediaType = "image/jpeg"
	request.InputAssets["reference_assets"][0].OriginalFilename = "photo.jpg"
	reader, _, err := imagewire.EncodeMultipart(context.Background(), request, &fixtureAssets{data: bytes.Repeat([]byte{0xff}, 3<<20)})
	if reader != nil {
		t.Fatalf("no request body may be produced for a refused source")
	}
	want := "「参考图」" + schema.SizeText(3<<20, true) + " > " + schema.SizeText(1<<20, false) + "，请压缩或缩图"
	requirePixelRefusal(t, err, want)
	_, err = imagewire.Build(context.Background(), request, &fixtureAssets{data: bytes.Repeat([]byte{0xff}, 3<<20)})
	requirePixelRefusal(t, err, want)
}

// A parameter without a public label never puts its internal name in the
// refusal: it becomes the neutral input_parameters_invalid text, or a
// diagnostic naming no parameter when the Catalog has none.
func TestInputLimitRefusalWithoutALabelNamesNoParameter(t *testing.T) {
	offering := pixelLimitedMultipart(7)
	for index := range offering.Parameters {
		if offering.Parameters[index].Name == "reference_assets" {
			offering.Parameters[index].Label = ""
		}
	}
	request := pixelRequest(offering, `{"prompt":"p","reference_assets":["a"]}`)
	_, _, err := imagewire.EncodeMultipart(context.Background(), request, &fixtureAssets{data: boardPNG(t, false)})
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable {
		t.Fatalf("want a non-retryable invalid_input, got %v", err)
	}
	if got := provider.Failure.SafeDetail; got == "" || strings.Contains(got, "reference_assets") {
		t.Fatalf("diagnostic %q must not name the internal parameter", got)
	}

	offering.ExecutionMessages.InputParametersInvalid = "参数无效"
	request = pixelRequest(offering, `{"prompt":"p","reference_assets":["a"]}`)
	_, err = imagewire.Build(context.Background(), request, &fixtureAssets{data: boardPNG(t, false)})
	requirePixelRefusal(t, err, "参数无效")
}

// A file that is not a picture (a Hyper3D source model sent through the same
// multipart encoding) over max_bytes gets the source size text, never the
// image text telling the person to shrink a picture.
func TestOversizedNonImageFileGetsTheSourceSizeText(t *testing.T) {
	offering := pixelLimitedMultipart(64)
	offering.ExecutionMessages.InputImageTooLarge = "「{label}」{size} > {limit}，请压缩或缩图"
	offering.ExecutionMessages.InputSourceTooLarge = "来源 {size} > {limit}"
	for index := range offering.Parameters {
		if offering.Parameters[index].Name == "reference_assets" {
			offering.Parameters[index].AlphaFlatten = nil
			offering.Parameters[index].MediaTypes = []string{"model/gltf-binary"}
		}
	}
	request := pixelRequest(offering, `{"prompt":"p","reference_assets":["a"]}`)
	request.InputAssets["reference_assets"][0].Size = 3 << 20
	err := imagewire.CheckInputLimits(context.Background(), request.Offering, request.Input, request.InputAssets, &fixtureAssets{})
	requirePixelRefusal(t, err, "来源 "+schema.SizeText(3<<20, true)+" > "+schema.SizeText(1<<20, false))
}

// A picture whose header declares a zero width or height is not "over the
// pixel limit": it is refused as an unreadable source, never with a 0×0 size.
func TestZeroSizedPictureIsRefusedAsInvalidNotOverThePixelLimit(t *testing.T) {
	offering := pixelLimitedMultipart(7)
	offering.ExecutionMessages.InputSourceInvalid = "来源无效"
	// GIF89a with a 0×0 logical screen and no colour table.
	zero := []byte("GIF89a\x00\x00\x00\x00\x00\x00\x00;")
	if config, _, err := image.DecodeConfig(bytes.NewReader(zero)); err != nil || config.Width != 0 || config.Height != 0 {
		t.Fatalf("fixture header = %+v, %v; want a readable 0×0 header", config, err)
	}
	request := pixelRequest(offering, `{"prompt":"p","reference_assets":["a"]}`)
	err := imagewire.CheckInputLimits(context.Background(), request.Offering, request.Input, request.InputAssets, &fixtureAssets{data: zero})
	requirePixelRefusal(t, err, "来源无效")
}
