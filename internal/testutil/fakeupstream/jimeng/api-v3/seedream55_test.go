package jimengapiv3

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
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
	// The 4.5 rules are unchanged: 4096x4096 and 4K, which 5.5 refuses, are
	// still accepted for 4.5.
	for _, accepted := range []string{"4K", "4096x4096"} {
		request := request55(map[string]any{"size": accepted, "model": Model})
		if status, body := post55(f, request); status != http.StatusOK {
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
	// 4.5 still takes 14.
	if status, body := post55(f, request55(map[string]any{"model": Model, "image": references(14)})); status != http.StatusOK {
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
	// Seedream 4.5 keeps accepting what it accepted.
	if status, body := post55(f, request55(map[string]any{"model": Model, "image": []string{"data:image/PNG;base64," + pixel}})); status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "image" {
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
