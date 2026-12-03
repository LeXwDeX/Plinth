package meshy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #801: a Meshy image-to-image reference over the declared alpha_flatten pixel
// bound is refused by ValidateInput, before any Task exists, with the same
// non-retryable invalid_input Start returns for a frozen input; Start keeps the
// classified refusal and its UserFacing Schema text instead of rewrapping it.
func TestMeshyImageToImageValidateInputRefusesAnOversizedReference(t *testing.T) {
	picture := image.NewPaletted(image.Rect(0, 0, 40, 30), color.Palette{color.NRGBA{}, color.NRGBA{R: 255, A: 255}})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	adapter := newMeshyAdapter(t, meshy.Config{BaseURL: "http://upstream.invalid", APIKey: "meshy-key", InputAssets: memoryInputAssets{content: encoded.Bytes()}})
	offering := generation.Offering{
		ProviderID: "meshy",
		ModelID:    "nano-test",
		Capability: generation.ImageToImage,
		Parameters: []generation.Parameter{{Name: "prompt", Type: "text"}, {
			Name: "reference_assets", Label: "参考图", Type: "asset-array", WireName: "reference_image_urls", MaxBytes: 20 << 20,
			AlphaFlatten: &schema.AlphaFlatten{BackgroundColor: "#ffffff", MaxPixels: 1000},
		}},
		ProviderOptions:   json.RawMessage(`{"endpoint":"image-to-image","api_version":"v1","model_parameter":"ai_model","request_template":{"ai_model":"$model"}}`),
		ExecutionMessages: generation.ExecutionMessages{InputImagePixels: "「{label}」为 {width}×{height}，超过 {max_pixels} 像素；请缩小到 {suggested_width}×{suggested_height}"},
	}
	input := json.RawMessage(`{"prompt":"restyle","reference_assets":["asset-input"]}`)
	inputAssets := map[string][]generation.InputAsset{"reference_assets": {{ID: "asset-input", MediaType: "image/png"}}}
	const want = "「参考图」为 40×30，超过 1000 像素；请缩小到 36×27"
	err := adapter.ValidateInput(context.Background(), generation.InputValidationRequest{
		OwnerID:     "owner",
		Offering:    offering,
		Input:       input,
		InputAssets: inputAssets,
	})
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable {
		t.Fatalf("ValidateInput = %v, want a non-retryable invalid_input", err)
	}
	if got := generation.UserFacingDetail(err); got != want {
		t.Fatalf("ValidateInput UserFacingDetail = %q, want %q", got, want)
	}
	_, err = adapter.Start(context.Background(), generation.StartRequest{
		OwnerID:       "owner",
		SubmissionKey: "submission-801",
		Offering:      offering,
		Input:         input,
		InputAssets:   inputAssets,
	})
	provider = nil
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable {
		t.Fatalf("Start = %v, want a non-retryable invalid_input", err)
	}
	if got := generation.UserFacingDetail(err); got != want {
		t.Fatalf("Start UserFacingDetail = %q, want %q (the classified refusal must not be rewrapped)", got, want)
	}
}
