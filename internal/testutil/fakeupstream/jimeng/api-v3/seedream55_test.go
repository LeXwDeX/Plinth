package jimengapiv3

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// Seedream 5.5 (#819): the fake follows the current official pages (read
// 2026-12-03) for this model only, the 4.0 and 4.5 rules stay as they were.
const model55 = "doubao-seedream-5-5-261028"

func request55(extra map[string]any) map[string]any {
	request := map[string]any{"model": model55, "prompt": "a plain red cube", "response_format": "b64_json"}
	for key, value := range extra {
		request[key] = value
	}
	return request
}

func post55(f *testkit.Fixture, request map[string]any) (int, map[string]any) {
	f.T.Helper()
	status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, request)
	return status, decoded
}

func picture55(t *testing.T, body map[string]any) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(testkit.Field(t, body, "data", 0, "b64_json").(string))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSeedream55AnswersPNGWithFormatAndBackgroundEchoed(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := post55(f, request55(map[string]any{"size": "3840x2160"}))
	if status != http.StatusOK {
		t.Fatalf("default: %d %v", status, body)
	}
	data := picture55(t, body)
	if err := testkit.DeliveryErr(t, data, "image", "", "image/png"); err != nil {
		t.Fatalf("5.5 answers PNG by default: %v", err)
	}
	if testkit.Field(t, body, "data", 0, "size") != "3840x2160" ||
		testkit.Field(t, body, "data", 0, "output_format") != "png" ||
		testkit.Field(t, body, "data", 0, "background") != "opaque" {
		t.Fatalf("size, output_format or background not echoed: %v", body)
	}

	status, body = post55(f, request55(map[string]any{"output_format": "jpeg"}))
	if status != http.StatusOK {
		t.Fatalf("jpeg: %d %v", status, body)
	}
	if err := testkit.DeliveryErr(t, picture55(t, body), "image", "", "image/jpeg"); err != nil || testkit.Field(t, body, "data", 0, "output_format") != "jpeg" {
		t.Fatalf("output_format jpeg must answer a JPEG: %v %v", err, body)
	}
}

func TestSeedream55TransparentBackgroundDrawsAnRGBAPNG(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := post55(f, request55(map[string]any{"background": "transparent", "size": "2048x2048"}))
	if status != http.StatusOK {
		t.Fatalf("transparent: %d %v", status, body)
	}
	decoded, err := png.Decode(bytes.NewReader(picture55(t, body)))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, alpha := decoded.At(0, 0).RGBA(); alpha != 0 {
		t.Fatalf("the corner of a transparent answer must be transparent, alpha = %d", alpha)
	}
	if testkit.Field(t, body, "data", 0, "background") != "transparent" {
		t.Fatalf("background not echoed: %v", body)
	}
}

func TestSeedream55URLAnswerServesPNG(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := post55(f, request55(map[string]any{"response_format": "url"}))
	if status != http.StatusOK {
		t.Fatalf("url: %d %v", status, body)
	}
	// created is epoch seconds like the real 5.5 sample, not the millisecond
	// placeholder of the 4.5 samples.
	if created, _ := body["created"].(float64); created <= 0 || created >= 1e11 {
		t.Fatalf("created should be epoch seconds: %v", body["created"])
	}
	link := testkit.Field(t, body, "data", 0, "url").(string)
	if !strings.Contains(link, ".png?") {
		t.Fatalf("the signed URL of a PNG answer should end in .png: %s", link)
	}
	code, contentType, data := f.Download(link)
	if code != http.StatusOK || contentType != "image/png" || testkit.DeliveryErr(t, data, "image", "", contentType) != nil {
		t.Fatalf("download: %d %s", code, contentType)
	}
}

func TestSeedream55SizeRulesAreItsOwn(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, accepted := range []string{"1K", "1.5K", "2K", "2880x2880", "3840x2160", "2160x3840", "1280x720"} {
		if status, body := post55(f, request55(map[string]any{"size": accepted})); status != http.StatusOK {
			t.Fatalf("size %s must be accepted: %d %v", accepted, status, body)
		}
	}
	if _, body := post55(f, request55(map[string]any{"size": "1.5K"})); testkit.Field(t, body, "data", 0, "size") != "1536x1536" {
		t.Fatalf("1.5K draws a 1536 square: %v", body)
	}
	for _, refused := range []string{"4K", "3K", "4096x4096", "2881x2881", "3841x2160", "1024x768"} {
		status, body := post55(f, request55(map[string]any{"size": refused}))
		if status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "size" {
			t.Fatalf("size %s must be refused for 5.5: %d", refused, status)
		}
	}
	// The 4.5 rules are unchanged on the legacy fake (#930): 4096x4096 and 4K,
	// which 5.5 refuses, are still accepted for 4.5.
	legacy := newLegacyFixture(t, fakeupstream.Config{})
	for _, accepted := range []string{"4K", "4096x4096"} {
		request := request55(map[string]any{"size": accepted, "model": Model})
		if status, body := post55(legacy, request); status != http.StatusOK {
			t.Fatalf("4.5 must still accept %s: %d %v", accepted, status, body)
		}
	}
}

func TestSeedream55ReferenceLimitIsTen(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	references := func(count int) []string {
		list := make([]string, count)
		for index := range list {
			list[index] = "https://example.test/reference.png"
		}
		return list
	}
	if status, body := post55(f, request55(map[string]any{"image": references(10)})); status != http.StatusOK {
		t.Fatalf("10 references must be accepted: %d %v", status, body)
	}
	status, body := post55(f, request55(map[string]any{"image": references(11)}))
	if status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "image" {
		t.Fatalf("11 references must be refused: %d %v", status, body)
	}
	// 4.5 still takes 14 on the legacy fake (#930).
	if status, body := post55(newLegacyFixture(t, fakeupstream.Config{}), request55(map[string]any{"model": Model, "image": references(14)})); status != http.StatusOK {
		t.Fatalf("4.5 must still accept 14 references: %d %v", status, body)
	}
}

func TestSeedream55RefusesGroupGenerationAndBadFormats(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for name, extra := range map[string]map[string]any{
		"group auto":            {"sequential_image_generation": "auto"},
		"output_format webp":    {"output_format": "webp"},
		"background glass":      {"background": "glass"},
		"transparent with jpeg": {"background": "transparent", "output_format": "jpeg"},
	} {
		status, body := post55(f, request55(extra))
		if status != http.StatusBadRequest || testkit.Field(t, body, "error", "code") != "InvalidParameter" {
			t.Fatalf("%s must be refused: %d %v", name, status, body)
		}
	}
	// Turning group generation off is what the Catalog never sends, but it is
	// not a group request, so the fake lets it through.
	if status, body := post55(f, request55(map[string]any{"sequential_image_generation": "disabled"})); status != http.StatusOK {
		t.Fatalf("disabled must pass: %d %v", status, body)
	}
}

// The 5.5 page (read 2026-12-03) gives usage input_images, generated_images,
// output_tokens = sum(width x height) / 256 rounded down and an equal
// total_tokens; safety_identifier is echoed back.
func TestSeedream55UsageAndSafetyIdentifier(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := post55(f, request55(map[string]any{
		"size": "2880x1440", "safety_identifier": "user-hash-1",
		"image": []string{"https://example.test/a.png", "https://example.test/b.png"},
	}))
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	tokens := float64(2880 * 1440 / 256)
	if testkit.Field(t, body, "usage", "input_images") != float64(2) ||
		testkit.Field(t, body, "usage", "generated_images") != float64(1) ||
		testkit.Field(t, body, "usage", "output_tokens") != tokens ||
		testkit.Field(t, body, "usage", "total_tokens") != tokens {
		t.Fatalf("usage does not follow the page: %v", body["usage"])
	}
	if body["safety_identifier"] != "user-hash-1" {
		t.Fatalf("safety_identifier not echoed: %v", body)
	}
	_, plain := post55(f, request55(nil))
	if _, present := plain["safety_identifier"]; present || testkit.Field(t, plain, "usage", "input_images") != float64(0) {
		t.Fatalf("no safety_identifier was sent and no reference: %v", plain)
	}
}

// The page requires data:image/<lowercase format>;base64,... with a format of
// jpeg, png, webp, bmp, tiff, gif, heic or heif; the table's
// InvalidImageURL.InvalidFormat is the constructed refusal for the others.
func TestSeedream55ReferenceDataURIFormats(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	pixel := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	for _, refused := range []string{"data:image/PNG;base64," + pixel, "data:image/svg+xml;base64," + pixel, "data:image/jpg;base64," + pixel,
		"data:image/png," + pixel, "data:image/png;base64,%%%not-base64", "DATA:IMAGE/png;base64," + pixel, "data:image/png;base64,"} {
		status, body := post55(f, request55(map[string]any{"image": []string{refused}}))
		if status != http.StatusBadRequest || testkit.Field(t, body, "error", "code") != "InvalidImageURL.InvalidFormat" ||
			testkit.Field(t, body, "error", "message") != "Invalid base64 image url" {
			t.Fatalf("%.30s must be refused as InvalidFormat: %d %v", refused, status, body)
		}
	}
	// A listed lowercase format passes the format check (the 1x1 picture then
	// fails the size check, which is a different refusal).
	status, body := post55(f, request55(map[string]any{"image": []string{"data:image/png;base64," + pixel}}))
	if status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "image" {
		t.Fatalf("a 1x1 PNG is below the 15 pixel floor: %d %v", status, body)
	}
	// Seedream 4.5 keeps accepting what it accepted on the legacy fake (#930).
	if status, body := post55(newLegacyFixture(t, fakeupstream.Config{}), request55(map[string]any{"model": Model, "image": []string{"data:image/PNG;base64," + pixel}})); status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "image" {
		t.Fatalf("4.5 format handling changed: %d %v", status, body)
	}
}

// The IPM 429 of the official table answers the table's English message.
func TestSeedream55IPMRateLimitAnswersTheOfficialMessage(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, _, body := f.Do("POST", Prefix+"/images/generations", key, request55(nil), UpstreamCodeHeader, "ModelAccountIpmRateLimitExceeded")
	if status != http.StatusTooManyRequests || testkit.Field(t, body, "error", "code") != "ModelAccountIpmRateLimitExceeded" ||
		testkit.Field(t, body, "error", "type") != "TooManyRequests" ||
		testkit.Field(t, body, "error", "message") != "IPM (Images Per Minute) limit of the model is exceeded." {
		t.Fatalf("%d %v", status, body)
	}
}

// The one real Seedream 5.5 sample (2026-12-07: a paid 1024x1024 PNG
// text-to-image and two free probes, transcribed from a direct local probe; the
// picture bytes are not stored). The fake answers the sampled requests with the
// sampled envelopes, and its usage, sizes and error fields agree with them.
func TestSeedream55FakeMatchesTheRealSample(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, "testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07.candidate.json")
	if err != nil {
		t.Fatal(err)
	}
	exchanges := samples.Find("POST "+samplePrefix+"/images/generations", "")
	if len(exchanges) != 3 {
		t.Fatalf("the sample holds %d exchanges, want the 200, the 400 and the 404", len(exchanges))
	}
	checked := map[int]bool{}
	for _, exchange := range exchanges {
		f := newFixture(t, fakeupstream.Config{})
		var want map[string]any
		if err := json.Unmarshal(exchange.Response.Body.JSON, &want); err != nil {
			t.Fatal(err)
		}
		switch exchange.Response.Status {
		case http.StatusOK:
			var request map[string]any
			if err := json.Unmarshal(exchange.Request.Body.JSON, &request); err != nil {
				t.Fatal(err)
			}
			status, _, raw := f.Raw("POST", Prefix+"/images/generations", key, request)
			if status != http.StatusOK {
				t.Fatalf("the sampled request answered %d %s", status, raw)
			}
			testkit.AssertSameShape(t, "5.5 success", exchange.Response.Body.JSON, raw)
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			// The sampled values, not only their shape: model, the response
			// size equal to the requested size, the PNG/opaque echo and the
			// usage (4096 = 1024*1024/256, one picture, no input image).
			for _, path := range [][]any{{"model"}, {"created"}, {"usage"}, {"data", 0, "size"}, {"data", 0, "output_format"}, {"data", 0, "background"}} {
				if g, w := testkit.Field(t, got, path...), testkit.Field(t, want, path...); !reflect.DeepEqual(g, w) {
					t.Errorf("%v: the fake answered %v, the real service %v", path, g, w)
				}
			}
			if testkit.Field(t, got, "data", 0, "size") != request["size"] {
				t.Errorf("the response size must equal the requested size %v: %v", request["size"], got["data"])
			}
			picture, err := base64.StdEncoding.DecodeString(testkit.Field(t, got, "data", 0, "b64_json").(string))
			if err != nil {
				t.Fatalf("the picture is not base64: %v", err)
			}
			if err := testkit.DeliveryErr(t, picture, "image", "", "image/png"); err != nil {
				t.Fatalf("the picture is not a PNG: %v", err)
			}
			// IHDR: the real picture is a non-interlaced 8-bit RGB PNG.
			if len(picture) < 29 || picture[24] != 8 || picture[25] != 2 || picture[28] != 0 {
				t.Errorf("the PNG should be 8-bit RGB (colour type 2) and not interlaced")
			}
		case http.StatusBadRequest:
			status, _, raw := f.Raw("POST", Prefix+"/images/generations", key, map[string]any{"model": model55})
			var got map[string]any
			if status != http.StatusBadRequest || json.Unmarshal(raw, &got) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("a 5.5 request without prompt answered %d %s, the real service %v", status, raw, want)
			}
			if testkit.Field(t, got, "error", "param") != "prompt" || testkit.Field(t, got, "error", "type") != "BadRequest" {
				t.Fatalf("the real MissingParameter names the prompt: %v", got)
			}
			// The same answer when watermark is set either way (the probe
			// observed that the prompt is checked first).
			for _, watermark := range []bool{true, false} {
				_, _, raw := f.Raw("POST", Prefix+"/images/generations", key, map[string]any{"model": model55, "watermark": watermark})
				var again map[string]any
				if json.Unmarshal(raw, &again) != nil || !reflect.DeepEqual(again, want) {
					t.Fatalf("watermark %v changed the answer: %s", watermark, raw)
				}
			}
		case http.StatusNotFound:
			// The real service stopped Seedream 4.5 (404, #930): the probe sent
			// only the model, no prompt, and the default fake answers the
			// recorded body byte for byte (the 404 comes before the prompt check).
			sampled := map[string]any{}
			if err := json.Unmarshal(exchange.Request.Body.JSON, &sampled); err != nil {
				t.Fatal(err)
			}
			status, _, raw := f.Raw("POST", Prefix+"/images/generations", key, sampled)
			testkit.AssertSameShape(t, "5.5 sample 404", exchange.Response.Body.JSON, raw)
			var got map[string]any
			if status != http.StatusNotFound || json.Unmarshal(raw, &got) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("the sampled 4.5 request answered %d %s, the real service %v", status, raw, want)
			}
			for _, path := range [][]any{{"error", "code"}, {"error", "type"}, {"error", "param"}, {"error", "message"}} {
				if g, w := testkit.Field(t, got, path...), testkit.Field(t, want, path...); g != w {
					t.Errorf("%v: the fake answered %v, the real service %v", path, g, w)
				}
			}
		}
		checked[exchange.Response.Status] = true
	}
	for _, status := range []int{200, 400, 404} {
		if !checked[status] {
			t.Errorf("no %d exchange was compared", status)
		}
	}
}
