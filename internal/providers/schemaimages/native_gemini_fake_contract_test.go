package schemaimages_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	geminigeneratecontentv1beta "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/gemini/generate-content-v1beta"
)

// Nano Banana 3 (#1119) is declared in the Catalog only: the image-sync protocol
// with a native generateContent request projection and the x-goog-api-key
// header. These tests drive the real Adapter and the shipped Offerings against
// the native fake, so a Catalog declaration that drifts from the wire the fake
// (and the sanitized real samples behind it) describes fails here.

const (
	nativeConnection = "gemini-native"
	nativeT2I        = generation.OfferingID("gemini/gemini-nano-banana-3/text-to-image")
	nativeI2I        = generation.OfferingID("gemini/gemini-nano-banana-3/image-to-image")
)

// nativeStack is the native fake behind a recorder of the requests that reach it.
type nativeStack struct {
	server *httptest.Server
	mu     sync.Mutex
	seen   []*http.Request
	bodies []string
}

func newNativeStack(t *testing.T) *nativeStack {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, geminigeneratecontentv1beta.Version())
	if err != nil {
		t.Fatal(err)
	}
	stack := &nativeStack{}
	stack.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		stack.mu.Lock()
		stack.seen = append(stack.seen, r)
		stack.bodies = append(stack.bodies, string(raw))
		stack.mu.Unlock()
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(stack.server.Close)
	return stack
}

// base is GEMINI_NATIVE_BASE_URL: the gateway root, the fake's mount without
// its /v1beta (the Offering's endpoint carries v1beta/models/...).
func (s *nativeStack) base() string { return s.server.URL + "/gemini/images" }

func (s *nativeStack) start(t *testing.T, key string, id generation.OfferingID, raw string, store officialAssetStore, inputs map[string][]generation.InputAsset) (generation.Observation, error) {
	t.Helper()
	product := catalogtest.LoadDefaultEnabling(t)
	offering, input := normalizedInput(t, product, id, raw)
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: s.base(), APIKey: key, HTTPClient: s.server.Client(),
		ErrorMapping: declaredImageMapping(t, nativeConnection), InputAssets: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
		Offering: offering, Input: input, InputAssets: inputs,
	})
}

func nativeFailure(t *testing.T, err error) *generation.Failure {
	t.Helper()
	var provider *generation.ProviderError
	if err == nil {
		return nil
	}
	if !errors.As(err, &provider) || provider.Failure == nil {
		t.Fatalf("not a provider failure: %v", err)
	}
	return provider.Failure
}

func TestNanoBanana3OfferingsDeliverThePictureAtTheOfficialSize(t *testing.T) {
	stack := newNativeStack(t)
	store := officialAssetStore{"ref": solidPNG(32, 32)}
	edit := map[string][]generation.InputAsset{"reference_assets": references("ref", 2)}
	for _, tc := range []struct {
		name          string
		offering      generation.OfferingID
		input         string
		inputs        map[string][]generation.InputAsset
		width, height int
	}{
		// The Offering's defaults are 1:1 and 4K.
		{"default is 1:1 at 4K", nativeT2I, `{"prompt":"a cube"}`, nil, 4096, 4096},
		{"1:1 1K", nativeT2I, `{"prompt":"a cube","image_size":"1K"}`, nil, 1024, 1024},
		{"16:9 2K", nativeT2I, `{"prompt":"a cube","aspect_ratio":"16:9","image_size":"2K"}`, nil, 2720, 1530},
		{"3:4 1K", nativeT2I, `{"prompt":"a cube","aspect_ratio":"3:4","image_size":"1K"}`, nil, 864, 1152},
		// The 3:4 2K cell is one the gateway answered for real (1752x2336, 2026-12-10).
		{"3:4 2K", nativeT2I, `{"prompt":"a cube","aspect_ratio":"3:4","image_size":"2K"}`, nil, 1752, 2336},
		{"21:9 4K", nativeT2I, `{"prompt":"a cube","aspect_ratio":"21:9"}`, nil, 6122, 2624},
		{"edit 16:9 1K", nativeI2I, `{"prompt":"edit","reference_assets":["ref","ref"],"aspect_ratio":"16:9","image_size":"1K"}`, edit, 1344, 756},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			observation, err := stack.start(t, "test-key", tc.offering, tc.input, store, tc.inputs)
			if err != nil {
				t.Fatalf("the fake refused a request the Offering sends: %v", err)
			}
			if len(observation.Artifacts) != 1 {
				t.Fatalf("delivered %d pictures, want 1", len(observation.Artifacts))
			}
			config, format, _ := pictureOf(t, observation.Artifacts[0])
			if format != "jpeg" || config.Width != tc.width || config.Height != tc.height {
				t.Fatalf("picture is %s %dx%d, want jpeg %dx%d", format, config.Width, config.Height, tc.width, tc.height)
			}
		})
	}
}

// The key travels in x-goog-api-key and in nothing else: the connection's
// Authorization: Bearer default would be a 401 on the native route, and the
// Offering's declaration is what changes it. The projected body is the native
// request: the prompt and the reference pictures are contents parts, the size
// is generationConfig.imageConfig.
func TestNanoBanana3RequestIsTheNativeGenerateContentWire(t *testing.T) {
	stack := newNativeStack(t)
	picture := solidPNG(32, 32)
	store := officialAssetStore{"ref": picture}
	inputs := map[string][]generation.InputAsset{"reference_assets": references("ref", 1)}
	if _, err := stack.start(t, "native-key", nativeI2I,
		`{"prompt":"make it blue","reference_assets":["ref"],"aspect_ratio":"16:9","image_size":"2K"}`, store, inputs); err != nil {
		t.Fatal(err)
	}
	if len(stack.seen) != 1 {
		t.Fatalf("%d requests reached the fake, want 1", len(stack.seen))
	}
	request := stack.seen[0]
	if request.Method != http.MethodPost || request.URL.Path != "/gemini/images/v1beta/models/gemini-nano-banana-3:generateContent" {
		t.Fatalf("%s %s", request.Method, request.URL.Path)
	}
	if request.Header.Get("x-goog-api-key") != "native-key" || request.Header.Get("Authorization") != "" {
		t.Fatalf("key headers: x-goog-api-key=%q Authorization=%q", request.Header.Get("x-goog-api-key"), request.Header.Get("Authorization"))
	}
	var body struct {
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				Text       *string `json:"text"`
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"contents"`
		GenerationConfig struct {
			ResponseModalities []string          `json:"responseModalities"`
			ImageConfig        map[string]string `json:"imageConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal([]byte(stack.bodies[0]), &body); err != nil {
		t.Fatalf("%v: %s", err, stack.bodies[0])
	}
	if len(body.Contents) != 1 || body.Contents[0].Role != "user" || len(body.Contents[0].Parts) != 2 {
		t.Fatalf("contents: %s", stack.bodies[0])
	}
	parts := body.Contents[0].Parts
	if parts[0].Text == nil || *parts[0].Text != "make it blue" || parts[0].InlineData != nil {
		t.Fatalf("the first part is the prompt: %s", stack.bodies[0])
	}
	if parts[1].InlineData == nil || parts[1].InlineData.MimeType != "image/png" || parts[1].InlineData.Data == "" || parts[1].Text != nil {
		t.Fatalf("the second part is the reference picture: %s", stack.bodies[0])
	}
	if strings.Join(body.GenerationConfig.ResponseModalities, ",") != "TEXT,IMAGE" ||
		len(body.GenerationConfig.ImageConfig) != 2 ||
		body.GenerationConfig.ImageConfig["aspectRatio"] != "16:9" || body.GenerationConfig.ImageConfig["imageSize"] != "2K" {
		t.Fatalf("generationConfig: %s", stack.bodies[0])
	}
}

// A text-to-image body carries the prompt alone: no empty reference part.
func TestNanoBanana3TextToImageBodyHasOnlyThePrompt(t *testing.T) {
	stack := newNativeStack(t)
	if _, err := stack.start(t, "native-key", nativeT2I, `{"prompt":"a cube"}`, officialAssetStore{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stack.bodies[0], `"parts":[{"text":"a cube"}]`) || strings.Contains(stack.bodies[0], "inlineData") {
		t.Fatalf("body: %s", stack.bodies[0])
	}
}

// #1150: transparent asks for TRANSPARENT and PNG on the wire and delivers a
// picture with a real alpha channel; the default (or an output_format alone)
// sends neither field, so other requests are what they were.
func TestNanoBanana3TransparentBackgroundIsOneStep(t *testing.T) {
	stack := newNativeStack(t)
	store := officialAssetStore{"ref": solidPNG(32, 32)}
	inputs := map[string][]generation.InputAsset{"reference_assets": references("ref", 1)}
	for _, tc := range []struct {
		offering generation.OfferingID
		input    string
		inputs   map[string][]generation.InputAsset
	}{
		{nativeT2I, `"prompt":"a cube","image_size":"1K"`, nil},
		{nativeI2I, `"prompt":"only the cube","image_size":"1K","reference_assets":["ref"]`, inputs},
	} {
		for extra, transparent := range map[string]bool{
			"": false, `,"background":"auto"`: false, `,"output_format":"png"`: false, `,"background":"transparent"`: true,
			// A turn's settings follow the person to another model: the "opaque" that
			// GPT Image and Seedream offer is this model's default, not a refusal.
			`,"background":"opaque"`: false,
		} {
			observation, err := stack.start(t, "test-key", tc.offering, "{"+tc.input+extra+"}", store, tc.inputs)
			if err != nil {
				t.Fatalf("%s %s: %v", tc.offering, extra, err)
			}
			body := stack.bodies[len(stack.bodies)-1]
			if strings.Contains(body, `"background":"TRANSPARENT"`) != transparent ||
				strings.Contains(body, `"responseFormat":{"image":{"mimeType":"IMAGE_PNG"}}`) != transparent ||
				strings.Contains(body, "background") != transparent || strings.Contains(body, "responseFormat") != transparent {
				t.Errorf("%s %s: wire %s", tc.offering, extra, body)
			}
			artifact := observation.Artifacts[0]
			decoded, format, err := image.Decode(bytes.NewReader(artifact.Inline))
			if err != nil {
				t.Fatal(err)
			}
			// Alpha below 16 is clear, as inspect_image counts it: a real corner
			// has alpha 0 to 5 (#1369).
			_, _, _, corner := decoded.At(0, 0).RGBA()
			if corner >>= 8; transparent != (format == "png" && artifact.MediaType == "image/png" && corner < 16) {
				t.Errorf("%s %s: delivered %s, corner alpha %d", tc.offering, extra, format, corner)
			}
		}
	}
}

// Every option the Offerings expose is accepted by the fake at the ratio it
// names, and one more reference than the Offering's limit is refused, like the
// other two Gemini routes (the limit is the official 14).
func TestNanoBanana3OfferingOptionsAreAllAcceptedByTheFake(t *testing.T) {
	product := catalogtest.LoadDefaultEnabling(t)
	stack := newNativeStack(t)
	offering := officialOffering(t, product, nativeT2I)
	var ratios, sizes []string
	for _, parameter := range offering.Parameters {
		for _, option := range parameter.Options {
			switch parameter.Name {
			case "aspect_ratio":
				ratios = append(ratios, fmt.Sprint(option.Value))
			case "image_size":
				sizes = append(sizes, fmt.Sprint(option.Value))
			}
		}
	}
	if len(ratios) != 10 || len(sizes) != 3 {
		t.Fatalf("the Offering exposes %d ratios and %d sizes, want 10 and 3", len(ratios), len(sizes))
	}
	for _, ratio := range ratios {
		t.Run(ratio, func(t *testing.T) {
			t.Parallel()
			for _, size := range sizes {
				observation, err := stack.start(t, "test-key", nativeT2I,
					fmt.Sprintf(`{"prompt":"a cube","aspect_ratio":%q,"image_size":%q}`, ratio, size), officialAssetStore{}, nil)
				if err != nil {
					t.Fatalf("%s %s: %v", ratio, size, err)
				}
				config, _, _ := pictureOf(t, observation.Artifacts[0])
				var w, h float64
				if _, err := fmt.Sscanf(ratio, "%f:%f", &w, &h); err != nil {
					t.Fatal(err)
				}
				if math.Abs(float64(config.Width)/float64(config.Height)-w/h) > 0.01*w/h {
					t.Errorf("%s %s: %dx%d is not the ratio", ratio, size, config.Width, config.Height)
				}
			}
		})
	}
}

func TestNanoBanana3ReferenceLimitMatchesTheFake(t *testing.T) {
	product := catalogtest.LoadDefaultEnabling(t)
	stack := newNativeStack(t)
	store := officialAssetStore{"ref": solidPNG(32, 32)}
	offering := officialOffering(t, product, nativeI2I)
	declared := 0
	for _, parameter := range offering.Parameters {
		if parameter.Name == "reference_assets" {
			declared = parameter.MaxItems
		}
	}
	if declared != 14 {
		t.Fatalf("the Offering declares %d references, the official limit is 14", declared)
	}
	// 1K: this test is about the count of references, not the default 4K size.
	raw := fmt.Sprintf(`{"prompt":"edit","reference_assets":%s,"image_size":"1K"}`, assetNames("ref", declared))
	if _, err := stack.start(t, "test-key", nativeI2I, raw, store,
		map[string][]generation.InputAsset{"reference_assets": references("ref", declared)}); err != nil {
		t.Fatalf("%d references (the limit): %v", declared, err)
	}
	// Lift the Offering's own bound on a copy to get one more picture past it.
	lifted := offering
	lifted.Parameters = append([]generation.Parameter(nil), offering.Parameters...)
	for index := range lifted.Parameters {
		if lifted.Parameters[index].Name == "reference_assets" {
			lifted.Parameters[index].MaxItems = declared + 1
		}
	}
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: stack.base(), APIKey: "test-key", HTTPClient: stack.server.Client(),
		ErrorMapping: declaredImageMapping(t, nativeConnection), InputAssets: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, input := normalizedInput(t, product, nativeI2I, raw)
	if _, err := adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission", Offering: lifted, Input: input,
		InputAssets: map[string][]generation.InputAsset{"reference_assets": references("ref", declared+1)},
	}); err == nil {
		t.Fatalf("the fake accepted %d references", declared+1)
	}
}

// The native connection reads the fake's faults through its own declared
// error_mapping, the same way the other image connections read theirs.
func TestNanoBanana3ConnectionReadsTheFakeFaults(t *testing.T) {
	stack := newNativeStack(t)
	for _, tc := range []struct {
		key       string
		class     generation.FailureClass
		retryable bool
	}{
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioInsufficientBalance), generation.FailureInsufficientBalance, false},
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioKeyQuota), generation.FailureInsufficientBalance, false},
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioRateLimit), generation.FailureRateLimited, true},
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioQuotaExceeded), generation.FailureCredentialQuota, false},
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioForbidden), generation.FailureUpstreamDenied, false},
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioPermissionDenied), generation.FailureUpstreamDenied, false},
		// A 5xx on a create that is not idempotent may have been accepted and charged.
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioServerError), generation.FailureSubmissionUnknown, false},
		{fakeupstream.KeyPrefix + "error-invalid_request", generation.FailureInvalidInput, false},
		{fakeupstream.KeyPrefix + "error-image_safety", generation.FailureContentRejected, false},
		// The two answers that carry no picture (REST reference: finishReason
		// IMAGE_SAFETY without content, promptFeedback.blockReason).
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioContentFiltered), generation.FailureContentRejected, false},
		{fakeupstream.KeyPrefix + string(fakeupstream.ScenarioTaskFailed), generation.FailureContentRejected, false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			_, err := stack.start(t, tc.key, nativeT2I, `{"prompt":"a plain red cube"}`, officialAssetStore{}, nil)
			failure := nativeFailure(t, err)
			if failure == nil || failure.Class != tc.class || failure.Retryable != tc.retryable {
				t.Fatalf("failure = %+v, want class %s retryable %v", failure, tc.class, tc.retryable)
			}
		})
	}
}

// #1124: the artboard frame a canvas turn draws is the size of the picture the
// model delivers. Every cell of the Schema's artboard pixel table
// (ratio_pixel_tiers.image_size, 10 ratios x 1K/2K/4K) is run through the real
// Adapter and the native fake, whose table is the official one with six cells
// checked against real answers of the gateway, and the delivered picture must have exactly the
// frame's width and height. (Gemini 3 Pro Image's table did not match its
// pictures by a few dozen pixels; its removal and this table end that.)
func TestNanoBanana3ArtboardFrameIsTheDeliveredPictureSize(t *testing.T) {
	stack := newNativeStack(t)
	store := officialAssetStore{"ref": solidPNG(32, 32)}
	edit := map[string][]generation.InputAsset{"reference_assets": references("ref", 1)}
	tiers := catalogtest.LoadDefaultEnabling(t).Application().Canvas.Frontend.Artboard.RatioPixelTiers["image_size"]
	if len(tiers) != 3 {
		t.Fatalf("tiers = %d, want 1K, 2K and 4K", len(tiers))
	}
	cells := 0
	for tier, ratios := range tiers {
		if len(ratios) != 10 {
			t.Fatalf("tier %s has %d ratios, want the Offering's 10", tier, len(ratios))
		}
		for ratio, frame := range ratios {
			cells++
			offering, raw, inputs := nativeT2I, fmt.Sprintf(`{"prompt":"a cube","aspect_ratio":%q,"image_size":%q}`, ratio, tier), map[string][]generation.InputAsset(nil)
			// The image-to-image Offering shares the table: it is run for the
			// 16:9 row of each tier as well, below.
			observation, err := stack.start(t, "test-key", offering, raw, store, inputs)
			if err != nil {
				t.Fatalf("%s %s: %v", ratio, tier, err)
			}
			// TestNanoBanana3OfferingOptionsAreAllAcceptedByTheFake decodes the
			// pictures of these same requests; the size is in the header.
			config, _, err := image.DecodeConfig(bytes.NewReader(observation.Artifacts[0].Inline))
			if err != nil {
				t.Fatalf("%s %s: the delivered picture does not decode: %v", ratio, tier, err)
			}
			if config.Width != int(frame.Width) || config.Height != int(frame.Height) {
				t.Fatalf("%s %s: the frame is %vx%v, the picture %dx%d", ratio, tier, frame.Width, frame.Height, config.Width, config.Height)
			}
			if ratio == "16:9" {
				observation, err = stack.start(t, "test-key", nativeI2I,
					fmt.Sprintf(`{"prompt":"edit","reference_assets":["ref"],"aspect_ratio":%q,"image_size":%q}`, ratio, tier), store, edit)
				if err != nil {
					t.Fatalf("edit %s %s: %v", ratio, tier, err)
				}
				config, _, _ = pictureOf(t, observation.Artifacts[0])
				if config.Width != int(frame.Width) || config.Height != int(frame.Height) {
					t.Fatalf("edit %s %s: the frame is %vx%v, the picture %dx%d", ratio, tier, frame.Width, frame.Height, config.Width, config.Height)
				}
			}
		}
	}
	if cells != 30 {
		t.Fatalf("cells = %d, want 30", cells)
	}
}
