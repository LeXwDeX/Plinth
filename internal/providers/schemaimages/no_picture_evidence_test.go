package schemaimages_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	geminiimagesv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/gemini/images-v1"
	openaiimagesv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/openai/images-v1"
)

// #802: a GPT Image 2 answer with a 2xx status and no picture used to leave
// nothing but "上游完成但未返回图片" behind, whatever its shape. The class,
// retry flag and text stay as they were; the failure's internal excerpt (which
// the kernel logs as upstream_excerpt with the task and attempt IDs) now names
// the shape, the HTTP status, the upstream request ID and the field structure,
// never the values: no image bytes, Base64 or prompt text.
const noPicturePrompt = "a quiet harbour at dawn, pastel boats"

func TestGPTImageNoPictureAnswerRecordsItsShape(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	encoded := fakePictureBase64(t)
	base := noPictureFake(t)
	for name, testCase := range map[string]struct {
		shape     string
		wantShape string
		want      []string
		notWant   []string
	}{
		"no data": {
			shape:     openaiimagesv1.NoPictureDataAbsent,
			wantShape: "data_absent",
			want:      []string{"body={", "created:number"},
			notWant:   []string{"data:"},
		},
		"data null": {
			shape:     openaiimagesv1.NoPictureDataNull,
			wantShape: "data_absent",
			want:      []string{"data:null"},
		},
		"data empty": {
			shape:     openaiimagesv1.NoPictureDataEmpty,
			wantShape: "data_empty",
			want:      []string{"data:array[0]"},
		},
		"data not a list": {
			shape:     openaiimagesv1.NoPictureDataNotList,
			wantShape: "data_not_list",
			want:      []string{"data:object"},
		},
		"entry without b64_json": {
			shape:     openaiimagesv1.NoPictureImageFieldMissing,
			wantShape: "image_field_missing",
			want:      []string{"items=[{image_base64:string,revised_prompt:string}]"},
		},
		"entry with empty b64_json": {
			shape:     openaiimagesv1.NoPictureB64Empty,
			wantShape: "image_field_missing",
			want:      []string{"items=[{b64_json:empty_string}]"},
		},
		"explicit refusal in a 2xx body": {
			shape:     openaiimagesv1.NoPictureRefused,
			wantShape: "upstream_refused",
			want:      []string{"reason=moderation_blocked", "error:object"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			adapter, err := schemaimages.New(schemaimages.Config{
				BaseURL: base, APIKey: noPictureKey(testCase.shape), HTTPClient: http.DefaultClient,
				ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: officialAssetStore{},
			})
			if err != nil {
				t.Fatal(err)
			}
			offering, input := normalizedInput(t, product, "openai/gpt-image-2/text-to-image", `{"prompt":"`+noPicturePrompt+`"}`)
			_, err = adapter.Start(t.Context(), generation.StartRequest{
				TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
				Offering: offering, Input: input,
			})
			failure := requireFailure(t, err)
			// Unchanged: class, retry flag, text, and no HTTP error status.
			if failure.Class != generation.FailureProtocol || failure.Retryable || failure.SafeDetail != "上游完成但未返回图片" ||
				failure.UpstreamStatus != 0 || failure.UpstreamCode != "" {
				t.Fatalf("failure = %+v, want the unchanged protocol failure", failure)
			}
			excerpt := failure.UpstreamExcerpt
			for _, want := range append([]string{"no_image=" + testCase.wantShape, "http_status=200", "upstream_request_id=" + openaiimagesv1.NoPictureRequestID}, testCase.want...) {
				if !strings.Contains(excerpt, want) {
					t.Errorf("excerpt %q lacks %q", excerpt, want)
				}
			}
			for _, notWant := range testCase.notWant {
				if strings.Contains(excerpt, notWant) {
					t.Errorf("excerpt %q has %q", excerpt, notWant)
				}
			}
			requireNoPayload(t, excerpt, encoded)
		})
	}
}

// The image-to-image Offering sends multipart; its picture-less answer carries
// the same evidence.
func TestGPTImageEditNoPictureAnswerRecordsItsShape(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	png := opaqueFixturePNG(1)
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: noPictureFake(t), APIKey: noPictureKey(""), HTTPClient: http.DefaultClient,
		ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: assets{png},
	})
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, "openai/gpt-image-2/image-to-image", `{"prompt":"`+noPicturePrompt+`","reference_assets":["a"]}`)
	_, err = adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
		Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{"reference_assets": {{ID: "a", MediaType: "image/png"}}},
	})
	failure := requireFailure(t, err)
	if failure.Class != generation.FailureProtocol || failure.SafeDetail != "上游完成但未返回图片" {
		t.Fatalf("failure = %+v", failure)
	}
	for _, want := range []string{"no_image=data_empty", "http_status=200", "upstream_request_id=" + openaiimagesv1.NoPictureRequestID} {
		if !strings.Contains(failure.UpstreamExcerpt, want) {
			t.Errorf("excerpt %q lacks %q", failure.UpstreamExcerpt, want)
		}
	}
	requireNoPayload(t, failure.UpstreamExcerpt, base64.StdEncoding.EncodeToString(png))
}

// A 204 still records its real status, and a request ID header that only
// echoes the X-Request-ID the client sent is not taken for the upstream's own.
func TestNoPictureEvidenceKeeps204StatusAndDropsEchoedRequestID(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: noPictureFake(t), APIKey: noPictureKey(openaiimagesv1.NoPictureNoContent), HTTPClient: http.DefaultClient,
		ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: officialAssetStore{},
	})
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, "openai/gpt-image-2/text-to-image", `{"prompt":"`+noPicturePrompt+`"}`)
	_, err = adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission-802",
		Offering: offering, Input: input,
	})
	failure := requireFailure(t, err)
	if failure.Class != generation.FailureProtocol || failure.SafeDetail != "上游完成但未返回图片" {
		t.Fatalf("failure = %+v", failure)
	}
	for _, want := range []string{"no_image=data_absent", "http_status=204"} {
		if !strings.Contains(failure.UpstreamExcerpt, want) {
			t.Errorf("excerpt %q lacks %q", failure.UpstreamExcerpt, want)
		}
	}
	if strings.Contains(failure.UpstreamExcerpt, "upstream_request_id") {
		t.Errorf("excerpt %q takes the echoed submission key for an upstream request ID", failure.UpstreamExcerpt)
	}
	requireNoPayload(t, failure.UpstreamExcerpt, "")
}

// A mapped refusal word keeps its class, retry flag and text, and the evidence
// does not add a content-safety reason the user would see. The Gemini fake's
// content-filtered scenario is a 200 whose choice ends in finish_reason
// content_filter, a word the connection maps to a content rejection.
func TestMappedRefusalKeepsItsClassAndRecordsTheReason(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	fake, err := fakeupstream.New(fakeupstream.Config{}, geminiimagesv1.Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	adapter, err := schemaimages.New(schemaimages.Config{
		BaseURL: server.URL + geminiimagesv1.Prefix, APIKey: fakeupstream.KeyPrefix + string(fakeupstream.ScenarioContentFiltered),
		HTTPClient: http.DefaultClient, ErrorMapping: declaredImageMapping(t, "gemini-images"), InputAssets: officialAssetStore{},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", OwnerID: "owner", SubmissionKey: "submission",
		Offering: officialOffering(t, product, "gemini/gemini-3-pro-image/text-to-image"), Input: []byte(`{"prompt":"` + noPicturePrompt + `"}`),
	})
	failure := requireFailure(t, err)
	if failure.Class != generation.FailureContentRejected || failure.Retryable || failure.UpstreamStatus != 0 || failure.UpstreamCode != "" {
		t.Fatalf("failure = %+v", failure)
	}
	for _, want := range []string{"no_image=upstream_refused", "http_status=200", "reason=content_filter"} {
		if !strings.Contains(failure.UpstreamExcerpt, want) {
			t.Errorf("excerpt %q lacks %q", failure.UpstreamExcerpt, want)
		}
	}
	if reasons := generation.ContentRejectedReasons(failure); len(reasons) != 0 {
		t.Fatalf("evidence must not add user-facing reasons, got %v", reasons)
	}
	requireNoPayload(t, failure.UpstreamExcerpt, "")
}

// noPictureFake serves the OpenAI-compatible images fake and returns the base
// URL of its /v1 mount; the no-picture shape is chosen by the API key.
func noPictureFake(t *testing.T) string {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, openaiimagesv1.Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return server.URL + openaiimagesv1.Prefix
}

// noPictureKey is the test key that selects the no-picture scenario and shape.
func noPictureKey(shape string) string {
	key := fakeupstream.KeyPrefix + string(fakeupstream.ScenarioNoPicture)
	if shape != "" {
		key += "-" + shape
	}
	return key
}

// fakePictureBase64 is the Base64 of the picture the fake tucks into the
// misplaced shapes, so a log that repeated it would be caught.
func fakePictureBase64(t *testing.T) string {
	t.Helper()
	file, err := fakeupstream.ImageFile("png")
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(file.Data)
}

func requireNoPayload(t *testing.T, excerpt, encoded string) {
	t.Helper()
	if strings.Contains(excerpt, "harbour") || strings.Contains(excerpt, "pastel") {
		t.Errorf("excerpt repeats the prompt: %q", excerpt)
	}
	if strings.Contains(excerpt, "rejected") {
		t.Errorf("excerpt repeats an upstream message: %q", excerpt)
	}
	if encoded != "" && strings.Contains(excerpt, encoded[:16]) {
		t.Errorf("excerpt carries Base64: %q", excerpt)
	}
	if len([]rune(excerpt)) > generation.UpstreamExcerptRunes {
		t.Errorf("excerpt is %d runes", len([]rune(excerpt)))
	}
}
