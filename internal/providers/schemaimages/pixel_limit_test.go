package schemaimages_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	openaiimagesv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/openai/images-v1"
)

// #801: a GPT Image 2 reference over the Offering's declared alpha_flatten
// pixel limit was refused while the multipart body was spooled, after the
// adapter had handed it to the HTTP client, so it surfaced as a retryable
// transport failure ("无法连接上游服务"). It is an input the person can fix by
// shrinking the picture: the adapter must refuse it as a non-retryable
// invalid_input with the Schema text, before any request reaches the fake.

// transparentPNG is a board-style PNG of the given size whose one palette
// entry is fully transparent (a paletted image keeps the 25-megapixel
// fixture cheap to build).
func transparentPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	picture := image.NewPaletted(image.Rect(0, 0, width, height), color.Palette{color.NRGBA{}, color.NRGBA{R: 255, A: 255}})
	picture.SetColorIndex(0, 0, 1)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

// countingFake is the OpenAI images fake behind a counter of the requests it
// received.
func countingFake(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, openaiimagesv1.Version())
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func startGPTImageEdit(t *testing.T, server *httptest.Server, offeringID generation.OfferingID, raw string, reference []byte) (generation.Observation, error) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, offeringID, raw)
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: server.URL + openaiimagesv1.Prefix, APIKey: "test-key", HTTPClient: server.Client(),
		ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: officialAssetStore{"ref": reference},
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
		Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{"reference_assets": {{ID: "ref", MediaType: "image/png", OriginalFilename: "board.png"}}},
	})
}

func TestGPTImageReferenceOverThePixelLimitIsAnInputRefusal(t *testing.T) {
	server, requests := countingFake(t)
	big := transparentPNG(t, 5000, 5000)
	for _, offeringID := range []generation.OfferingID{"openai/gpt-image-2/image-to-image"} {
		t.Run(string(offeringID), func(t *testing.T) {
			_, err := startGPTImageEdit(t, server, offeringID, `{"prompt":"edit","reference_assets":["ref"],"size":"1024x1024"}`, big)
			var provider *generation.ProviderError
			if !errors.As(err, &provider) || provider.Failure == nil {
				t.Fatalf("want a provider failure, got %v", err)
			}
			if provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable || provider.Failure.Ambiguous {
				t.Fatalf("an oversized reference must be a non-retryable invalid_input, got %+v", provider.Failure)
			}
			if generation.UserRetryable(provider.Failure) {
				t.Fatalf("an oversized reference must not offer a one-step retry")
			}
			refusal := generation.UserFacingError(err)
			if refusal == nil {
				t.Fatalf("the refusal must carry the Schema text, got %v", err)
			}
			for _, fact := range []string{"5000×5000", "20000000", "4472×4472", "缩"} {
				if !strings.Contains(refusal.Detail, fact) {
					t.Errorf("refusal %q must name %q", refusal.Detail, fact)
				}
			}
			if strings.Contains(refusal.Detail, "连接") {
				t.Errorf("refusal %q must not read as a connection failure", refusal.Detail)
			}
		})
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("an oversized reference must not reach the upstream, got %d request(s)", got)
	}
}

// The check follows the rule that actually applies: a reference within the
// limit, and one the Offering keeps unflattened (background transparent), are
// sent as before.
func TestGPTImageReferencesTheRuleDoesNotCoverAreStillSent(t *testing.T) {
	server, requests := countingFake(t)
	cases := []struct {
		name      string
		raw       string
		reference []byte
	}{
		{"within the limit", `{"prompt":"edit","reference_assets":["ref"],"size":"1024x1024"}`, transparentPNG(t, 4000, 4000)},
		{"kept transparent", `{"prompt":"edit","reference_assets":["ref"],"size":"1024x1024","background":"transparent"}`, transparentPNG(t, 5000, 5000)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := requests.Load()
			observation, err := startGPTImageEdit(t, server, "openai/gpt-image-2/image-to-image", c.raw, c.reference)
			if err != nil {
				t.Fatalf("the reference must still be sent: %v", err)
			}
			if len(observation.Artifacts) == 0 {
				t.Fatalf("the fake answered without a picture")
			}
			if requests.Load() == before {
				t.Fatalf("the reference did not reach the upstream")
			}
		})
	}
}

// The same refusal happens at pre-admission (generation's ProviderInputValidator),
// so the person reads it before a Task exists; it never contacts the fake.
func TestGPTImageValidateInputRefusesTheOversizedReference(t *testing.T) {
	server, requests := countingFake(t)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, "openai/gpt-image-2/image-to-image", `{"prompt":"edit","reference_assets":["ref"],"size":"1024x1024"}`)
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: server.URL + openaiimagesv1.Prefix, APIKey: "test-key", HTTPClient: server.Client(),
		InputAssets: officialAssetStore{"ref": transparentPNG(t, 5000, 5000), "small": transparentPNG(t, 64, 64)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var validator generation.ProviderInputValidator = adapter
	err = validator.ValidateInput(t.Context(), generation.InputValidationRequest{
		OwnerID: "owner", Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{"reference_assets": {{ID: "ref", MediaType: "image/png"}}},
	})
	refusal := generation.UserFacingError(err)
	if refusal == nil || refusal.Code != generation.ErrInvalidInput || !strings.Contains(refusal.Detail, "4472×4472") {
		t.Fatalf("pre-admission must refuse with the Schema text, got %v", err)
	}
	if err := validator.ValidateInput(t.Context(), generation.InputValidationRequest{
		OwnerID: "owner", Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{"reference_assets": {{ID: "small", MediaType: "image/png"}}},
	}); err != nil {
		t.Fatalf("a reference within the limit must pass pre-admission: %v", err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("pre-admission must not contact the upstream, got %d request(s)", got)
	}
}

// #801 (found with #802): a reference over the Offering's max_bytes failed the
// same way inside the multipart pipe ("读取本地上传文件失败，尚未向上游提交",
// transport). It is a non-retryable invalid_input that names compressing or
// shrinking, and no request reaches the fake.
func TestGPTImageReferenceOverTheByteLimitIsAnInputRefusal(t *testing.T) {
	server, requests := countingFake(t)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, "openai/gpt-image-2/image-to-image", `{"prompt":"edit","reference_assets":["ref"],"size":"1024x1024"}`)
	var limit int64
	for _, parameter := range offering.Parameters {
		if parameter.Name == "reference_assets" {
			limit = parameter.MaxBytes
		}
	}
	if limit <= 0 {
		t.Fatal("reference_assets declares no max_bytes")
	}
	// Synthetic bytes: the stored size alone decides, as it did on the wire.
	oversized := bytes.Repeat([]byte{0xff}, int(limit)+1024)
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: server.URL + openaiimagesv1.Prefix, APIKey: "test-key", HTTPClient: server.Client(),
		ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: officialAssetStore{"ref": oversized},
	})
	if err != nil {
		t.Fatal(err)
	}
	assets := map[string][]generation.InputAsset{"reference_assets": {{ID: "ref", MediaType: "image/jpeg", OriginalFilename: "photo.jpg", Size: int64(len(oversized))}}}
	_, err = adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
		Offering: offering, Input: input, InputAssets: assets,
	})
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure.Class != generation.FailureInvalidInput || provider.Failure.Retryable || generation.UserRetryable(provider.Failure) {
		t.Fatalf("an oversized file must be a non-retryable invalid_input, got %v", err)
	}
	refusal := generation.UserFacingError(err)
	if refusal == nil || !strings.Contains(refusal.Detail, "压缩") || !strings.Contains(refusal.Detail, "缩小") || strings.Contains(refusal.Detail, "连接") {
		t.Fatalf("refusal must name compressing or shrinking, got %v", err)
	}
	if err := adapter.ValidateInput(t.Context(), generation.InputValidationRequest{OwnerID: "owner", Offering: offering, Input: input, InputAssets: assets}); generation.UserFacingError(err) == nil {
		t.Fatalf("pre-admission must refuse the same file, got %v", err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("an oversized file must not reach the upstream, got %d request(s)", got)
	}
}
