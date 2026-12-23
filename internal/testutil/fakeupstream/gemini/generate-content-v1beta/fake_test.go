package geminigeneratecontentv1beta

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

const key = "test-key"

const modelPath = Prefix + "/models/" + Model + ":" + method

func newFixture(t *testing.T) *testkit.Fixture {
	t.Helper()
	return testkit.New(t, fakeupstream.Config{}, Version())
}

func textBody(prompt string, imageConfig map[string]any) map[string]any {
	config := map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}}
	if imageConfig != nil {
		config["imageConfig"] = imageConfig
	}
	return map[string]any{
		"contents":         []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": prompt}}}},
		"generationConfig": config,
	}
}

func inline(data string) map[string]any {
	return map[string]any{"inlineData": map[string]any{"mimeType": "image/jpeg", "data": data}}
}

func editBody(references int, imageConfig map[string]any) map[string]any {
	body := textBody("make it blue", imageConfig)
	parts := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	for index := 0; index < references; index++ {
		parts = append(parts, inline("AAAA"))
	}
	body["contents"].([]any)[0].(map[string]any)["parts"] = parts
	return body
}

// generate sends the request the way Plinth's Offering declares it: the key in
// x-goog-api-key and no Authorization header.
func generate(f *testkit.Fixture, body any, headers ...string) (int, http.Header, map[string]any) {
	f.T.Helper()
	return f.Do("POST", modelPath, "", body, append([]string{"x-goog-api-key", key}, headers...)...)
}

func generateWithKey(f *testkit.Fixture, apiKey string, body any) (int, map[string]any) {
	f.T.Helper()
	status, _, decoded := f.Do("POST", modelPath, "", body, "x-goog-api-key", apiKey)
	return status, decoded
}

// picture decodes the inlineData of the first part of a success body.
func picture(t *testing.T, body map[string]any) (mediaType string, data []byte) {
	t.Helper()
	encoded, _ := testkit.Field(t, body, "candidates", 0, "content", "parts", 0, "inlineData", "data").(string)
	mediaType, _ = testkit.Field(t, body, "candidates", 0, "content", "parts", 0, "inlineData", "mimeType").(string)
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		t.Fatalf("inlineData.data holds no picture: %v", err)
	}
	return mediaType, data
}

func decode(t *testing.T, body map[string]any) (image.Config, string, []byte) {
	t.Helper()
	_, data := picture(t, body)
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the picture does not decode: %v", err)
	}
	return config, format, data
}

func TestGenerationAndEditDeliverAValidJPEGInlineData(t *testing.T) {
	f := newFixture(t)
	for name, request := range map[string]map[string]any{"text-to-image": textBody("a cube", nil), "image-to-image": editBody(1, nil)} {
		status, _, body := generate(f, request)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", name, status, body)
		}
		mediaType, data := picture(t, body)
		if err := testkit.DeliveryErr(t, data, "image", "", mediaType); err != nil {
			t.Fatalf("%s: picture fails the delivery check: %v", name, err)
		}
		if mediaType != "image/jpeg" || body["modelVersion"] != Model ||
			testkit.Field(t, body, "candidates", 0, "finishReason") != "STOP" ||
			testkit.Field(t, body, "candidates", 0, "content", "role") != "model" ||
			testkit.Field(t, body, "candidates", 0, "content", "parts", 0, "thoughtSignature") != FixedThoughtSignature {
			t.Fatalf("%s: envelope not the recorded one: %v", name, body)
		}
	}
	// The default is 1:1 at 1K, the official defaults, as the real text-to-image sample.
	_, _, body := generate(f, textBody("a cube", nil))
	if config, format, _ := decode(t, body); format != "jpeg" || config.Width != 1024 || config.Height != 1024 {
		t.Fatalf("the default picture is %s %dx%d, want jpeg 1024x1024", format, config.Width, config.Height)
	}
}

// The size cells are the official table of the Nano Banana 3 page (checked
// 2026-12-10); 16:9 at 1K is the cell the gateway answered for real.
func TestPictureHasTheSizeOfItsAspectRatioAndImageSize(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		ratio, size   string
		width, height int
	}{
		{"1:1", "1K", 1024, 1024}, {"1:1", "2K", 2048, 2048}, {"1:1", "4K", 4096, 4096},
		{"16:9", "1K", 1344, 756}, {"16:9", "2K", 2720, 1530}, {"16:9", "4K", 5440, 3060},
		{"3:4", "1K", 864, 1152}, {"3:4", "2K", 1752, 2336}, {"2:3", "1K", 832, 1248},
		{"9:16", "4K", 3060, 5440}, {"21:9", "1K", 1493, 640}, {"4:5", "1K", 895, 1120},
		{"1:4", "1K", 512, 2048}, {"1:8", "1K", 352, 2816}, {"8:1", "2K", 5632, 704},
	} {
		config := map[string]any{"aspectRatio": tc.ratio, "imageSize": tc.size}
		status, _, body := generate(f, textBody("a cube", config))
		if status != http.StatusOK {
			t.Fatalf("%s %s: %d %v", tc.ratio, tc.size, status, body)
		}
		got, format, _ := decode(t, body)
		if format != "jpeg" || got.Width != tc.width || got.Height != tc.height {
			t.Fatalf("%s %s: %s %dx%d, want jpeg %dx%d", tc.ratio, tc.size, format, got.Width, got.Height, tc.width, tc.height)
		}
	}
	// An edit answers the same table (the real 16:9 1K image-to-image is 1344x756).
	_, _, body := generate(f, editBody(1, map[string]any{"aspectRatio": "16:9", "imageSize": "1K"}))
	if got, format, _ := decode(t, body); format != "jpeg" || got.Width != 1344 || got.Height != 756 {
		t.Fatalf("edit: %s %dx%d, want jpeg 1344x756", format, got.Width, got.Height)
	}
}

func TestEverySizeUpToTheFakeBoundIsDrawnAnd8KIsRefused(t *testing.T) {
	if len(pictureSizes) != 14 || len(imageSizes) != 4 {
		t.Fatalf("the official table has fourteen ratios and four sizes, got %d and %d", len(pictureSizes), len(imageSizes))
	}
	f := newFixture(t)
	for ratio, sizes := range pictureSizes {
		for index, dimensions := range sizes {
			if index == 3 {
				continue // 8K
			}
			if pixels := dimensions[0] * dimensions[1]; pixels > fakeupstream.MaxPicturePixels {
				t.Fatalf("%s %s is %d pixels, over the fake picture bound", ratio, imageSizes[index], pixels)
			}
		}
		status, _, body := generate(f, textBody("a cube", map[string]any{"aspectRatio": ratio, "imageSize": "8K"}))
		if status != http.StatusBadRequest || testkit.Field(t, body, "error", "code") != "invalid_request" {
			t.Fatalf("%s 8K: %d %v; the fake draws no 8K picture and says so", ratio, status, body)
		}
	}
}

func TestOutOfContractRequestsAreRefused(t *testing.T) {
	f := newFixture(t)
	for name, body := range map[string]map[string]any{
		"aspect 7:1":          textBody("a", map[string]any{"aspectRatio": "7:1"}),
		"aspect auto":         textBody("a", map[string]any{"aspectRatio": "auto"}),
		"lower-case 1k":       textBody("a", map[string]any{"imageSize": "1k"}),
		"half size 512":       textBody("a", map[string]any{"imageSize": "512"}),
		"size 3K":             textBody("a", map[string]any{"imageSize": "3K"}),
		"non-string aspect":   textBody("a", map[string]any{"aspectRatio": 1}),
		"15 references":       editBody(15, nil),
		"no contents":         {"generationConfig": map[string]any{}},
		"modalities no IMAGE": {"contents": textBody("a", nil)["contents"], "generationConfig": map[string]any{"responseModalities": []string{"TEXT"}}},
	} {
		status, _, answer := generate(f, body)
		if status != http.StatusBadRequest || testkit.Field(t, answer, "error", "code") != "invalid_request" {
			t.Errorf("%s: %d %v", name, status, answer)
		}
	}
	// The edge of the reference limit and an empty-config body are fine.
	if status, _, answer := generate(f, editBody(14, nil)); status != http.StatusOK {
		t.Errorf("14 references: %d %v", status, answer)
	}
	broken := editBody(1, nil)
	broken["contents"].([]any)[0].(map[string]any)["parts"].([]any)[1] = map[string]any{"inlineData": map[string]any{"mimeType": "image/jpeg", "data": "***"}}
	if status, _, answer := generate(f, broken); status != http.StatusBadRequest {
		t.Errorf("base64 refused: %d %v", status, answer)
	}
	noType := editBody(1, nil)
	noType["contents"].([]any)[0].(map[string]any)["parts"].([]any)[1] = map[string]any{"inlineData": map[string]any{"data": "AAAA"}}
	if status, _, answer := generate(f, noType); status != http.StatusBadRequest {
		t.Errorf("mimeType refused: %d %v", status, answer)
	}
	// Only the documented inline image types are read: a GIF reference is refused.
	gif := editBody(1, nil)
	gif["contents"].([]any)[0].(map[string]any)["parts"].([]any)[1] = map[string]any{"inlineData": map[string]any{"mimeType": "image/gif", "data": "AAAA"}}
	if status, _, answer := generate(f, gif); status != http.StatusBadRequest || testkit.Field(t, answer, "error", "code") != "invalid_request" {
		t.Errorf("image/gif refused: %d %v", status, answer)
	}
	for _, mediaType := range []string{"image/png", "image/webp", "image/heic", "image/heif"} {
		ok := editBody(1, nil)
		ok["contents"].([]any)[0].(map[string]any)["parts"].([]any)[1] = map[string]any{"inlineData": map[string]any{"mimeType": mediaType, "data": "AAAA"}}
		if status, _, answer := generate(f, ok); status != http.StatusOK {
			t.Errorf("%s accepted: %d %v", mediaType, status, answer)
		}
	}
}

// The key is x-goog-api-key: a bearer header alone (what the chat/completions
// route takes) is not a key here, so a Plinth request that falls back to
// Authorization is caught.
func TestOnlyTheXGoogAPIKeyHeaderAuthenticates(t *testing.T) {
	f := newFixture(t)
	for name, headers := range map[string][]string{"no key": nil, "empty key": {"x-goog-api-key", ""}} {
		status, _, raw := f.Raw("POST", modelPath, "", textBody("a", nil), headers...)
		if status != http.StatusUnauthorized || !strings.Contains(string(raw), "unauthorized") {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	if status, _, _ := f.Raw("POST", modelPath, key, textBody("a", nil)); status != http.StatusUnauthorized {
		t.Errorf("a bearer key must not authenticate: %d", status)
	}
	if status, _, _ := generate(f, textBody("a", nil), fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioInvalidKey)); status != http.StatusUnauthorized {
		t.Errorf("invalid-key scenario: %d", status)
	}
}

func TestOnlyThisModelAndMethodAreServed(t *testing.T) {
	f := newFixture(t)
	for path, code := range map[string]string{
		// An unknown model is the documented model_not_found (404).
		Prefix + "/models/gemini-3-pro-image:generateContent":  "model_not_found",
		Prefix + "/models/" + Model + ":streamGenerateContent": "not_found",
		Prefix + "/models/" + Model:                            "not_found",
	} {
		status, _, body := f.Do("POST", path, "", textBody("a", nil), "x-goog-api-key", key)
		if status != http.StatusNotFound || testkit.Field(t, body, "error", "code") != code {
			t.Errorf("%s: %d %v", path, status, body)
		}
	}
}

func TestPicturelessAnswersFollowTheRESTReference(t *testing.T) {
	f := newFixture(t)
	status, _, body := generate(f, textBody("a", nil), fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioContentFiltered))
	candidates, _ := body["candidates"].([]any)
	candidate, _ := candidates[0].(map[string]any)
	if status != http.StatusOK || candidate["finishReason"] != "IMAGE_SAFETY" || candidate["content"] != nil {
		t.Fatalf("content-filtered: %d %v", status, body)
	}
	status, _, body = generate(f, textBody("a", nil), fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioTaskFailed))
	if status != http.StatusOK || body["candidates"] != nil || testkit.Field(t, body, "promptFeedback", "blockReason") != "PROHIBITED_CONTENT" {
		t.Fatalf("prompt block: %d %v", status, body)
	}
}

func TestFaultScenariosAnswerTheOfficialVocabulary(t *testing.T) {
	f := newFixture(t)
	for scenario, want := range map[fakeupstream.Scenario]struct {
		status int
		code   string
	}{
		fakeupstream.ScenarioForbidden:           {http.StatusForbidden, "permission_denied"},
		fakeupstream.ScenarioPermissionDenied:    {http.StatusForbidden, "permission_denied"},
		fakeupstream.ScenarioModelNotFound:       {http.StatusNotFound, "model_not_found"},
		fakeupstream.ScenarioServiceUnavailable:  {http.StatusServiceUnavailable, "service_unavailable"},
		fakeupstream.ScenarioQuotaExceeded:       {http.StatusTooManyRequests, "quota_exceeded"},
		fakeupstream.ScenarioRateLimit:           {http.StatusTooManyRequests, "rate_limit_exceeded"},
		fakeupstream.ScenarioServerError:         {http.StatusInternalServerError, "api_error"},
		fakeupstream.ScenarioInsufficientBalance: {http.StatusPaymentRequired, "payment_required"},
		fakeupstream.ScenarioKeyQuota:            {http.StatusPaymentRequired, "insufficient_quota"},
	} {
		status, header, body := generate(f, textBody("a", nil), fakeupstream.ScenarioHeader, string(scenario))
		if status != want.status || testkit.Field(t, body, "error", "code") != want.code {
			t.Errorf("%s: %d %v", scenario, status, body)
		}
		if scenario == fakeupstream.ScenarioRateLimit && header.Get("Retry-After") == "" {
			t.Errorf("a rate limit answers Retry-After")
		}
	}
	// A key that cannot carry a header selects the same scenario.
	if status, body := generateWithKey(f, "fake-forbidden-key1", textBody("a", nil)); status != http.StatusForbidden ||
		testkit.Field(t, body, "error", "code") != "permission_denied" {
		t.Errorf("key-selected scenario: %d %v", status, body)
	}
}

func TestErrorSelectorWorksThroughHeaderAndKey(t *testing.T) {
	f := newFixture(t)
	status, _, body := generate(f, textBody("a", nil), ErrorCodeHeader, "deadline_exceeded", ErrorStatusHeader, "504")
	if status != http.StatusGatewayTimeout || testkit.Field(t, body, "error", "code") != "deadline_exceeded" {
		t.Fatalf("header: %d %v", status, body)
	}
	for apiKey, want := range map[string]struct {
		status int
		code   string
	}{
		"fake-error-image_safety":     {http.StatusBadRequest, "image_safety"},
		"fake-error-409-image_safety": {http.StatusConflict, "image_safety"},
	} {
		status, body := generateWithKey(f, apiKey, textBody("a", nil))
		if status != want.status || testkit.Field(t, body, "error", "code") != want.code {
			t.Errorf("%s: %d %v", apiKey, status, body)
		}
	}
}

func TestDifferentRequestsAnswerDifferentBytesAndTheSameRequestTheSame(t *testing.T) {
	f := newFixture(t)
	_, _, a := generate(f, textBody("a red cube", nil))
	_, _, b := generate(f, textBody("a blue cube", nil))
	_, _, again := generate(f, textBody("a red cube", nil))
	_, da := picture(t, a)
	_, db := picture(t, b)
	_, dagain := picture(t, again)
	if bytes.Equal(da, db) || !bytes.Equal(da, dagain) {
		t.Fatal("different prompts must answer different bytes and a repeat the same bytes")
	}
}

func TestResponseBytesSelectorPadsThePicture(t *testing.T) {
	f := newFixture(t)
	_, _, plain := generate(f, textBody("a", nil))
	_, _, heavy := generate(f, textBody("a", nil), ResponseBytesHeader, strconv.Itoa(3<<20))
	_, small := picture(t, plain)
	config, format, big := decode(t, heavy)
	if format != "jpeg" || config.Width != 1024 || len(big) < 3<<20 || len(big) <= len(small) {
		t.Fatalf("padded picture: %s %dx%d %d bytes (plain %d)", format, config.Width, config.Height, len(big), len(small))
	}
}

// The usage follows the official price table: the output tokens of the size,
// the reference picture 1120 tokens as in the one real image-to-image sample.
func TestUsageFollowsTheOfficialTokenTable(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		size   string
		tokens float64
	}{{"1K", 1120}, {"2K", 1680}, {"4K", 3780}} {
		_, _, body := generate(f, textBody("a cube", map[string]any{"imageSize": tc.size}))
		if got := testkit.Field(t, body, "usageMetadata", "candidatesTokenCount"); got != tc.tokens {
			t.Errorf("%s: candidatesTokenCount %v, want %v", tc.size, got, tc.tokens)
		}
	}
	_, _, body := generate(f, editBody(2, nil))
	details, _ := testkit.Field(t, body, "usageMetadata", "promptTokensDetails").([]any)
	image := 0.0
	for _, item := range details {
		if entry, _ := item.(map[string]any); entry["modality"] == "IMAGE" {
			image, _ = entry["tokenCount"].(float64)
		}
	}
	if image != 2240 {
		t.Errorf("two references are %v image tokens, want 2240", image)
	}
}

// The fake's success envelopes keep the shape of the committed real samples
// (the thoughtSignature key is not in the samples: the sanitizer cannot keep a
// signature key, so the fake adds it itself).
func TestDriftFakeResponsesMatchTheRealSamples(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	checked := map[string]bool{}
	for _, exchange := range samples.Find(sampleKey, "") {
		if exchange.Metadata.Scenario != baseScenario {
			continue // the hi-res cells have their own test
		}
		request, name := textBody("a cube", nil), "text success"
		if strings.Contains(string(exchange.Request.Body.JSON), `"inlineData"`) {
			request, name = editBody(1, map[string]any{"aspectRatio": "16:9", "imageSize": "1K"}), "edit success"
		}
		_, _, raw := f.Raw("POST", modelPath, "", request, "x-goog-api-key", key)
		stripped := bytes.ReplaceAll(raw, []byte(`,"thoughtSignature":"`+FixedThoughtSignature+`"`), nil)
		if bytes.Equal(stripped, raw) {
			t.Fatalf("%s: the fake answered no thoughtSignature", name)
		}
		testkit.AssertSameShape(t, name, exchange.Response.Body.JSON, stripped)
		checked[name] = true
	}
	for _, want := range []string{"text success", "edit success"} {
		if !checked[want] {
			t.Errorf("the samples have no %s exchange to compare", want)
		}
	}
}

// The gateway answered the 4K 1:1, 4K 16:9, 4K 3:4 and 2K 3:4 text-to-image
// cells and the 4K 1:1 image-to-image cell for real (2026-12-10): one picture
// part without a thought part, the picture sizes read from the JPEG headers
// (4096x4096, 5440x3060, 3504x4672, 1752x2336, 4096x4096) and the image tokens
// of the official price table (3780, 3780, 3780, 1680, 3780). The fake replays
// each sample's own request (the placeholder reference picture of the
// image-to-image sample becomes a valid base64 one) and must answer the same
// cell: the same envelope shape, the recorded picture size and the recorded
// image tokens.
func TestFakeAnswersTheRealHiResCellsLikeTheGateway(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	type cell struct {
		width, height int
		tokens        float64
	}
	want := map[string]cell{
		"1:1/4K": {4096, 4096, 3780}, "3:4/2K": {1752, 2336, 1680},
		"16:9/4K": {5440, 3060, 3780}, "3:4/4K": {3504, 4672, 3780},
		"1:1/4K/edit": {4096, 4096, 3780},
	}
	seen := map[string]bool{}
	for _, exchange := range samples.Find(sampleKey, "") {
		if exchange.Metadata.Scenario != hiResScenario {
			continue
		}
		var request map[string]any
		if err := json.Unmarshal(exchange.Request.Body.JSON, &request); err != nil {
			t.Fatal(err)
		}
		imageConfig, _ := testkit.Field(t, request, "generationConfig", "imageConfig").(map[string]any)
		name := fmt.Sprintf("%v/%v", imageConfig["aspectRatio"], imageConfig["imageSize"])
		if strings.Contains(string(exchange.Request.Body.JSON), `"inlineData"`) {
			// The sample keeps a placeholder reference picture; the fake rejects
			// data that is not base64, so replay it with a valid one.
			name += "/edit"
			request = editRequestWithReference(t, request)
		}
		cellWant, ok := want[name]
		if !ok {
			t.Fatalf("sample cell %s is not in this test's table", name)
		}
		status, _, raw := f.Raw("POST", modelPath, "", request, "x-goog-api-key", key)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %s", name, status, raw)
		}
		stripped := bytes.ReplaceAll(raw, []byte(`,"thoughtSignature":"`+FixedThoughtSignature+`"`), nil)
		testkit.AssertSameShape(t, name, exchange.Response.Body.JSON, stripped)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if parts, _ := testkit.Field(t, body, "candidates", 0, "content", "parts").([]any); len(parts) != 1 {
			t.Errorf("%s: %d parts, the gateway answered one picture part and no thought part", name, len(parts))
		}
		if config, format, _ := decode(t, body); format != "jpeg" || config.Width != cellWant.width || config.Height != cellWant.height {
			t.Errorf("%s: %s %dx%d, the gateway drew jpeg %dx%d", name, format, config.Width, config.Height, cellWant.width, cellWant.height)
		}
		var sample map[string]any
		if err := json.Unmarshal(exchange.Response.Body.JSON, &sample); err != nil {
			t.Fatal(err)
		}
		recorded := testkit.Field(t, sample, "usageMetadata", "candidatesTokensDetails", 0, "tokenCount")
		if recorded != cellWant.tokens || testkit.Field(t, body, "usageMetadata", "candidatesTokensDetails", 0, "tokenCount") != recorded {
			t.Errorf("%s: image tokens fake %v, sample %v, want %v", name, testkit.Field(t, body, "usageMetadata", "candidatesTokensDetails", 0, "tokenCount"), recorded, cellWant.tokens)
		}
		if strings.HasSuffix(name, "/edit") {
			if got, real := promptImageTokens(t, body), promptImageTokens(t, sample); got != real || real != 1120 {
				t.Errorf("%s: reference picture tokens fake %v, sample %v, want 1120", name, got, real)
			}
		}
		seen[name] = true
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("the samples hold no %s exchange", name)
		}
	}
}

func TestEndpointTableIsCompleteAndHonest(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	testkit.AssertEndpointTable(t, endpoints, samples, func(endpoint fakeupstream.Endpoint) int {
		status, _, _ := f.Raw(endpoint.Method, Prefix+endpoint.Path, "", map[string]any{})
		return status
	})
}

// editRequestWithReference returns the request with the placeholder data of its
// inlineData parts replaced by a valid base64 string.
func editRequestWithReference(t *testing.T, request map[string]any) map[string]any {
	t.Helper()
	contents, _ := request["contents"].([]any)
	replaced := 0
	for _, content := range contents {
		parts, _ := content.(map[string]any)["parts"].([]any)
		for _, p := range parts {
			if inline, ok := p.(map[string]any)["inlineData"].(map[string]any); ok {
				inline["data"] = base64.StdEncoding.EncodeToString([]byte("reference"))
				replaced++
			}
		}
	}
	if replaced != 1 {
		t.Fatalf("the image-to-image sample has %d inlineData parts, want 1", replaced)
	}
	return request
}

// promptImageTokens is the IMAGE entry of usageMetadata.promptTokensDetails.
func promptImageTokens(t *testing.T, body map[string]any) float64 {
	t.Helper()
	details, _ := testkit.Field(t, body, "usageMetadata", "promptTokensDetails").([]any)
	for _, item := range details {
		if entry, _ := item.(map[string]any); entry["modality"] == "IMAGE" {
			tokens, _ := entry["tokenCount"].(float64)
			return tokens
		}
	}
	return 0
}

// #979: the picture is what the request asks for.
func TestPicturesFollowTheRequest(t *testing.T) {
	f := newFixture(t)
	testkit.AssertPicturesFollowTheRequest(t, func(prompt string, reference []byte) []byte {
		request := textBody(prompt, nil)
		if reference != nil {
			content := request["contents"].([]any)[0].(map[string]any)
			content["parts"] = append(content["parts"].([]any), inline(base64.StdEncoding.EncodeToString(reference)))
		}
		status, _, body := generate(f, request)
		if status != http.StatusOK {
			t.Fatalf("%d %v", status, body)
		}
		_, data := picture(t, body)
		return data
	})
}

// #1150: imageConfig.background and responseFormat.image.mimeType. The two
// TRANSPARENT answers and the JPEG refusal text are the ones the gateway gave
// on 2026-12-11.
func TestTransparentBackgroundAnswersAnRGBAPNG(t *testing.T) {
	f := newFixture(t)
	reference, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 256, Height: 256, Prompt: "a red knight on a grey background"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(edit bool, background, mimeType string) map[string]any {
		body := textBody("only the helmet of the knight", map[string]any{"aspectRatio": "1:1", "imageSize": "1K"})
		if edit {
			content := body["contents"].([]any)[0].(map[string]any)
			content["parts"] = append(content["parts"].([]any), inline(base64.StdEncoding.EncodeToString(reference.Data)))
		}
		config := body["generationConfig"].(map[string]any)
		if background != "" {
			config["imageConfig"].(map[string]any)["background"] = background
		}
		if mimeType != "" {
			config["responseFormat"] = map[string]any{"image": map[string]any{"mimeType": mimeType}}
		}
		return body
	}
	for _, edit := range []bool{false, true} {
		for _, tc := range []struct {
			background, mimeType, format string
			transparent                  bool
		}{
			{"TRANSPARENT", "IMAGE_PNG", "png", true}, {"TRANSPARENT", "", "png", true},
			{"", "", "jpeg", false}, {"AUTO", "", "jpeg", false}, {"OPAQUE", "IMAGE_JPEG", "jpeg", false}, {"AUTO", "IMAGE_PNG", "png", false},
		} {
			status, _, body := generate(f, request(edit, tc.background, tc.mimeType))
			if status != http.StatusOK {
				t.Fatalf("edit %v %+v: %d %v", edit, tc, status, body)
			}
			mediaType, data := picture(t, body)
			decoded, format, err := image.Decode(bytes.NewReader(data))
			if err != nil || format != tc.format || mediaType != "image/"+tc.format || decoded.Bounds().Dx() != 1024 {
				t.Fatalf("edit %v %+v: %s %s %v", edit, tc, format, mediaType, err)
			}
			clear, solid := 0, 0
			for y := 0; y < 1024; y += 8 {
				for x := 0; x < 1024; x += 8 {
					switch _, _, _, alpha := decoded.At(x, y).RGBA(); alpha {
					case 0:
						clear++
					case 0xffff:
						solid++
					}
				}
			}
			if solid == 0 || (clear > 0) != tc.transparent {
				t.Errorf("edit %v %+v: %d clear and %d solid samples", edit, tc, clear, solid)
			}
		}
		for _, tc := range [][3]string{
			{"TRANSPARENT", "IMAGE_JPEG", "Transparent image generation requires output MIME type 'image/png' when output MIME type is set."},
			{"BOGUS", "", "generation_config.image_config.background"}, {"", "image/png", "mime_type"},
		} {
			status, _, body := generate(f, request(edit, tc[0], tc[1]))
			message, _ := testkit.Field(t, body, "error", "message").(string)
			if status != http.StatusBadRequest || !strings.Contains(message, tc[2]) {
				t.Errorf("edit %v %v: %d %v", edit, tc, status, body)
			}
		}
	}
}

// #1369: the background of a real TRANSPARENT answer is not exactly clear. Of
// the eight real pictures of 2026-12-23 the corners had alpha 0 to 5 at 1K and
// 0 to 1 at 4K, and 0.11 % to 1.42 % (1K) and 0.05 % (4K) of the pixels had
// alpha 1 to 5. The fake draws 0.1 % to 0.2 % at every size and leaves the rest
// of the background 0. Every check that reads transparency still says cut out.
func TestTransparentBackgroundIsAlmostClear(t *testing.T) {
	f := newFixture(t)
	reference, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 256, Height: 256, Prompt: "a red knight on a grey background"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		size   string
		edit   bool
		corner uint8
	}{{"1K", false, 5}, {"1K", true, 5}, {"4K", true, 1}} {
		name := fmt.Sprintf("%s edit %v", tc.size, tc.edit)
		body := textBody("only the helmet of the knight", map[string]any{"aspectRatio": "1:1", "imageSize": tc.size, "background": "TRANSPARENT"})
		if tc.edit {
			content := body["contents"].([]any)[0].(map[string]any)
			content["parts"] = append(content["parts"].([]any), inline(base64.StdEncoding.EncodeToString(reference.Data)))
		}
		answer := func() []byte {
			status, _, answered := generate(f, body)
			if status != http.StatusOK {
				t.Fatalf("%s: %d %v", name, status, answered)
			}
			_, data := picture(t, answered)
			return data
		}
		data := answer()
		if !bytes.Equal(data, answer()) {
			t.Errorf("%s: the same request answered other bytes", name)
		}
		decoded, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		pixels, ok := decoded.(*image.NRGBA)
		if !ok {
			t.Fatalf("%s: decoded as %T", name, decoded)
		}
		var counts [256]int
		for index := 3; index < len(pixels.Pix); index += 4 {
			counts[pixels.Pix[index]]++
		}
		total, faint := len(pixels.Pix)/4, 0
		for alpha := 1; alpha <= 5; alpha++ {
			if counts[alpha] == 0 {
				t.Errorf("%s: no pixel has alpha %d", name, alpha)
			}
			faint += counts[alpha]
		}
		if share := float64(faint) / float64(total); share < 0.0005 || share > 0.002 {
			t.Errorf("%s: %.3f%% of the pixels have alpha 1 to 5, want about 0.1%%", name, 100*share)
		}
		if share := float64(counts[0]) / float64(total); share < 0.5 {
			t.Errorf("%s: only %.1f%% of the pixels are clear", name, 100*share)
		}
		last := pixels.Bounds().Dx() - 1
		low, high := uint8(255), uint8(0)
		for _, corner := range [][2]int{{0, 0}, {last, 0}, {0, last}, {last, last}} {
			alpha := pixels.NRGBAAt(corner[0], corner[1]).A
			low, high = min(low, alpha), max(high, alpha)
		}
		if low != 0 || high != tc.corner {
			t.Errorf("%s: the corners have alpha %d to %d, want 0 to %d", name, low, high, tc.corner)
		}
		report, err := imageinspect.Inspect(data, imageinspect.Limits{})
		if err != nil || !report.HasAlpha || report.TouchesEdge || report.ComponentCount != 1 || report.TransparentRatio < 0.5 {
			t.Errorf("%s: inspected as %+v %v", name, report, err)
		}
	}
}
