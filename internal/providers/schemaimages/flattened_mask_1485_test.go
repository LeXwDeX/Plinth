package schemaimages_test

import (
	"errors"
	"image"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
	openaiimagesv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/openai/images-v1"
)

// #1485: a transparent reference whose flattened PNG is over the limit goes out
// as JPEG, but not beside a mask: the edit takes a mask only of the picture's
// own format (#582), and the mask is a PNG. That edit is refused as an input the
// person can fix, not as the transport failure of a broken multipart body.
func TestFlattenedReferenceBesideAMaskIsNeverJPEG1485(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	palette := color.Palette{color.NRGBA{}}
	for len(palette) < 256 {
		palette = append(palette, color.NRGBA{R: uint8(random.IntN(24)), G: uint8(random.IntN(24)), B: uint8(random.IntN(24)), A: 255})
	}
	picture := image.NewPaletted(image.Rect(0, 0, compositeSide, compositeSide), palette)
	for index := range picture.Pix {
		picture.Pix[index] = uint8(random.IntN(256))
	}
	assets := officialAssetStore{"ref": encodedPNG(t, picture), "mask": encodedPNG(t, selectionMask())}
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	server, requests := countingFake(t)
	edit := func(raw string) error {
		offering, input := normalizedInput(t, product, "openai/gpt-image-2/image-to-image", raw)
		for index := range offering.Parameters {
			if offering.Parameters[index].Name == "reference_assets" {
				offering.Parameters[index].MaxBytes = int64(len(assets["ref"])) // the flattened PNG is larger, its JPEG is not
			}
		}
		adapter, err := schemaimages.New(schemaimages.Config{BaseURL: server.URL + openaiimagesv1.Prefix, APIKey: "test-key",
			HTTPClient: server.Client(), ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: assets})
		if err != nil {
			t.Fatal(err)
		}
		_, err = adapter.Start(t.Context(), generation.StartRequest{
			TaskID: "task-1", AttemptID: "attempt-1", OwnerID: "owner", SubmissionKey: "submission", Offering: offering, Input: input,
			InputAssets: map[string][]generation.InputAsset{
				"reference_assets": {{ID: "ref", MediaType: "image/png", OriginalFilename: "part.png"}},
				"mask":             {{ID: "mask", MediaType: "image/png", OriginalFilename: "mask.png"}},
			},
		})
		return err
	}
	if err := edit(`{"prompt":"make it blue","reference_assets":["ref"]}`); err != nil || requests.Load() != 1 {
		t.Fatalf("without a mask the JPEG is sent, got %v after %d request(s)", err, requests.Load())
	}
	err = edit(maskedEdit)
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable {
		t.Fatalf("want a non-retryable invalid_input, got %v", err)
	}
	if refusal := generation.UserFacingError(err); refusal == nil || !strings.Contains(refusal.Detail, "第 1 张图片") {
		t.Errorf("want the Schema's text, got %v", err)
	}
	if requests.Load() != 1 {
		t.Errorf("the refused edit reached the upstream")
	}
}
