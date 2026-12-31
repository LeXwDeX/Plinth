package schemaimages_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	bailiancompatv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/bailian/compatible-mode-v1"
)

// #1480: the two shipped Qwen-Image 3.5 Offerings through the real adapter to
// the fake of Alibaba Cloud Model Studio's OpenAI-compatible route.

const (
	qwenTextToImage  = generation.OfferingID("bailian/qwen-image-3.5/text-to-image")
	qwenImageToImage = generation.OfferingID("bailian/qwen-image-3.5/image-to-image")
)

var bailianImages = imageConnection{"bailian", "bailian-images", qwenTextToImage, bailiancompatv1.Prefix, bailiancompatv1.Version}

// newBailianStack serves the fake and keeps every request body it received.
func newBailianStack(t *testing.T) (fakeStack, func() []map[string]any) {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, bailiancompatv1.Version())
	if err != nil {
		t.Fatal(err)
	}
	// A dropped connection gives the client no answer to order its read after.
	var mu sync.Mutex
	var sent []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if json.Unmarshal(raw, &body) == nil {
			mu.Lock()
			sent = append(sent, body)
			mu.Unlock()
		}
		if r.URL.Path != bailiancompatv1.Prefix+"/images/generations" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request to %s as %s", r.URL.Path, r.Header.Get("Content-Type"))
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return fakeStack{server: server}, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(sent)
	}
}

// halfClearPNG keeps a purple colour under its clear right half, at alpha 0 and
// 1, as a real Qwen-Image 3.5 cut-out does.
func halfClearPNG() []byte {
	picture := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 32 {
			picture.SetNRGBA(x, y, color.NRGBA{R: 200, A: 255})
			picture.SetNRGBA(32+x, y, color.NRGBA{R: 165, G: 57, B: 209, A: uint8(y % 2)})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		panic(err)
	}
	return encoded.Bytes()
}

func TestQwenImage35TextToImage(t *testing.T) {
	stack, sent := newBailianStack(t)
	for _, test := range []struct {
		input         string
		width, height int
		want          map[string]any
	}{
		{`{"prompt":"a red cube"}`, 2048, 2048, map[string]any{"size": "2048x2048", "force_rgba": false, "prompt_extend": false}},
		{`{"prompt":"a red cube","size":"2688x1512","background":"transparent","prompt_extend":true}`, 2688, 1512,
			map[string]any{"size": "2688x1512", "force_rgba": true, "prompt_extend": true}},
	} {
		observation, err := stack.startOffering(t, bailianImages, qwenTextToImage, test.input, nil, nil)
		if err != nil || len(observation.Artifacts) != 1 {
			t.Fatalf("%s: %d pictures, %v", test.input, len(observation.Artifacts), err)
		}
		config, format, decoded := pictureOf(t, observation.Artifacts[0])
		if format != "png" || config.Width != test.width || config.Height != test.height {
			t.Fatalf("%s: %s %dx%d", test.input, format, config.Width, config.Height)
		}
		if _, _, _, alpha := decoded.At(0, 0).RGBA(); (alpha < 0xffff) != (test.want["force_rgba"] == true) {
			t.Fatalf("%s: corner alpha %d", test.input, alpha)
		}
		// Exactly these fields: prompt_extend=false is stated (the vendor's
		// default is true) and nothing the platform does not offer is sent.
		test.want["model"], test.want["prompt"], test.want["n"] = "qwen-image-3.5", "a red cube", float64(1)
		test.want["watermark"], test.want["response_format"] = false, "b64_json"
		if got := sent()[len(sent())-1]; fmt.Sprint(got) != fmt.Sprint(test.want) {
			t.Fatalf("sent %v\nwant %v", got, test.want)
		}
	}
}

// Reference pictures go out in order as data URIs. Transparent ones keep their
// bytes, except for consistent editing, which asks for RGB.
func TestQwenImage35ImageToImage(t *testing.T) {
	stack, sent := newBailianStack(t)
	clear, solid := halfClearPNG(), solidPNG(48, 64)
	store := officialAssetStore{"clear": clear, "solid": solid}
	inputs := map[string][]generation.InputAsset{"reference_assets": {{ID: "clear", MediaType: "image/png"}, {ID: "solid", MediaType: "image/png"}}}
	uri := func(data []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data) }
	for _, consistent := range []bool{false, true} {
		observation, err := stack.startOffering(t, bailianImages, qwenImageToImage,
			fmt.Sprintf(`{"prompt":"make it blue","reference_assets":["clear","solid"],"size":"1024x1024","consistent_edit":%v}`, consistent), store, inputs)
		if err != nil || len(observation.Artifacts) != 1 {
			t.Fatalf("consistent %v: %d pictures, %v", consistent, len(observation.Artifacts), err)
		}
		body := sent()[len(sent())-1]
		images, _ := body["image"].([]any)
		if body["consistent_edit"] != consistent || body["force_rgba"] != false || len(images) != 2 || images[1] != uri(solid) {
			t.Fatalf("consistent %v: consistent_edit=%v force_rgba=%v images=%d", consistent, body["consistent_edit"], body["force_rgba"], len(images))
		}
		if (images[0] == uri(clear)) == consistent {
			t.Fatalf("consistent %v: the transparent reference was flattened = %v", consistent, images[0] != uri(clear))
		}
		if consistent {
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(images[0].(string), "data:image/png;base64,"))
			flat, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			for _, y := range []int{10, 11} { // alpha 0 and 1
				if got := color.NRGBAModel.Convert(flat.At(60, y)).(color.NRGBA); min(got.R, got.G, got.B) < 254 || got.A != 255 {
					t.Fatalf("clear area became %v, want white", got)
				}
			}
		}
	}
}

func TestQwenImage35ReadsTheDocumentedErrors(t *testing.T) {
	stack, sent := newBailianStack(t)
	type want struct {
		class     generation.FailureClass
		retryable bool
	}
	rejected, limited := want{generation.FailureContentRejected, false}, want{generation.FailureRateLimited, true}
	denied, balance := want{generation.FailureUpstreamDenied, false}, want{generation.FailureInsufficientBalance, false}
	quota, unknown := want{generation.FailureCredentialQuota, false}, want{generation.FailureSubmissionUnknown, false}
	authentication := want{generation.FailureAuthentication, false}
	table := map[string]want{
		"InvalidApiKey": authentication, "invalid_api_key": authentication,
		"Arrearage": balance, "PrepaidBillOverdue": balance, "PostpaidBillOverdue": balance,
		"AllocationQuota.FreeTierOnly": quota, "BudgetLimitExceeded": quota,
		"DataInspectionFailed": rejected, "data_inspection_failed": rejected, "IPInfringementSuspect": rejected,
		"AccessDenied": denied, "AccessDenied.Unpurchased": denied, "ModelNotFound": denied, "model_not_found": denied, "CommodityNotPurchased": denied,
		"Throttling.RateQuota": limited, "LimitRequests": limited, "limit_requests": limited, "Throttling.BurstRate": limited, "Throttling.Concurrency": limited,
		// One code, two meanings: tokens per minute, which passes by itself, and
		// a used-up free quota, which does not. Neither asks for a recharge.
		"Throttling.AllocationQuota": limited, "insufficient_quota": limited, "free-quota-exhausted": quota,
		// A 5xx after the request went out may have been accepted and charged.
		"InternalError": unknown, "ServiceUnavailable": unknown,
	}
	for key, expected := range table {
		t.Run(key, func(t *testing.T) {
			before := len(sent())
			failure := startImageWith(t, bailianImages, stack.base(bailianImages), "test-key",
				&http.Client{Transport: headerTransport1480{bailiancompatv1.UpstreamCodeHeader, key}})
			if failure == nil || failure.Class != expected.class || failure.Retryable != expected.retryable {
				t.Fatalf("failure = %+v, want %+v", failure, expected)
			}
			if got := len(sent()) - before; got != 1 {
				t.Fatalf("the paid request was sent %d times", got)
			}
		})
	}
	// Every code the Catalog names has its row above.
	for code := range declaredImageMapping(t, "bailian-images").UpstreamCodeMap {
		if _, covered := table[code]; !covered {
			t.Errorf("the mapped code %s has no fake answer in this test", code)
		}
	}
	// A dropped connection is never sent again.
	before := len(sent())
	failure := startImage(t, bailianImages, stack.base(bailianImages), fakeupstream.KeyPrefix+string(fakeupstream.ScenarioLostResponse))
	if failure == nil || failure.Class != generation.FailureTransport || failure.Retryable || len(sent())-before != 1 {
		t.Fatalf("lost response: %+v after %d requests", failure, len(sent())-before)
	}
}

type headerTransport1480 struct{ name, value string }

func (transport headerTransport1480) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set(transport.name, transport.value)
	return http.DefaultTransport.RoundTrip(request)
}

// The Catalog and the fake read the same official size bounds.
func TestQwenImage35SizesAgreeWithTheFake(t *testing.T) {
	stack, _ := newBailianStack(t)
	product, err := loadWithGeminiChatImages(t)
	if err != nil {
		t.Fatal(err)
	}
	offering := officialOffering(t, product, qwenTextToImage)
	sizes := []string{"512x512", "511x512", "4096x512", "4104x512", "2048x2049", "1448x181"}
	for _, parameter := range offering.Parameters {
		if parameter.Name == "size" {
			for _, option := range parameter.Options {
				sizes = append(sizes, option.Value)
			}
		}
	}
	for _, size := range slices.Compact(sizes) {
		raw := fmt.Sprintf(`{"prompt":"x","size":%q}`, size)
		_, _, refused := product.Normalize(offering.Capability, offering.ID, []byte(raw))
		body := fmt.Sprintf(`{"model":"qwen-image-3.5","prompt":"x","size":%q}`, size)
		request, _ := http.NewRequest(http.MethodPost, stack.base(bailianImages)+"/images/generations", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer test-key")
		response, err := stack.server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if (refused == nil) != (response.StatusCode == http.StatusOK) {
			t.Errorf("%s: Catalog says %v, the fake HTTP %d", size, refused, response.StatusCode)
		}
	}
}
