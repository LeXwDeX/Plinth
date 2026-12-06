package openaiimagesv1

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #811: the no-picture scenario answers a 2xx without a picture. The shape is
// chosen by X-Fake-No-Picture-Shape, or by the key suffix
// fake-no-picture-<shape> for a caller that cannot add headers; no shape means
// data-empty.
func TestNoPictureScenarioAnswersTheRequestedShape(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	const prompt = "a quiet harbour at dawn"
	request := map[string]any{"model": Model, "prompt": prompt}
	for shape, want := range map[string]struct {
		status int
		check  func(t *testing.T, body map[string]any)
	}{
		"data-absent": {http.StatusOK, func(t *testing.T, body map[string]any) {
			if _, present := body["data"]; present {
				t.Errorf("data is present: %v", body)
			}
		}},
		"data-null": {http.StatusOK, func(t *testing.T, body map[string]any) {
			if value, present := body["data"]; !present || value != nil {
				t.Errorf("data = %v (present %v), want null", value, present)
			}
		}},
		"data-empty": {http.StatusOK, func(t *testing.T, body map[string]any) {
			if list, ok := body["data"].([]any); !ok || len(list) != 0 {
				t.Errorf("data = %v, want an empty list", body["data"])
			}
		}},
		"data-not-list": {http.StatusOK, func(t *testing.T, body map[string]any) {
			object, ok := body["data"].(map[string]any)
			if !ok || object["b64_json"] == "" || object["b64_json"] == nil {
				t.Errorf("data = %v, want an object that holds a b64_json", body["data"])
			}
		}},
		"image-field-missing": {http.StatusOK, func(t *testing.T, body map[string]any) {
			list, _ := body["data"].([]any)
			entry, _ := list[0].(map[string]any)
			if _, present := entry["b64_json"]; present || entry["image_base64"] == nil || entry["revised_prompt"] != prompt {
				t.Errorf("data = %v, want one entry without b64_json that carries the prompt and another image field", body["data"])
			}
		}},
		"b64-empty": {http.StatusOK, func(t *testing.T, body map[string]any) {
			list, _ := body["data"].([]any)
			entry, _ := list[0].(map[string]any)
			if value, present := entry["b64_json"]; !present || value != "" {
				t.Errorf("data = %v, want one entry with an empty b64_json", body["data"])
			}
		}},
		"refused": {http.StatusOK, func(t *testing.T, body map[string]any) {
			if list, ok := body["data"].([]any); !ok || len(list) != 0 {
				t.Errorf("data = %v, want an empty list", body["data"])
			}
			if testkit.Field(t, body, "error", "code") != "moderation_blocked" || !strings.Contains(testkit.Field(t, body, "error", "message").(string), prompt) {
				t.Errorf("error = %v, want moderation_blocked with a message that repeats the prompt", body["error"])
			}
		}},
	} {
		t.Run(shape, func(t *testing.T) {
			status, header, body := f.Do("POST", Prefix+"/images/generations", key, request,
				"X-Fake-Scenario", "no-picture", NoPictureShapeHeader, shape)
			if status != want.status {
				t.Fatalf("status = %d, want %d: %v", status, want.status, body)
			}
			if id := header.Get("X-Request-Id"); id != NoPictureRequestID {
				t.Errorf("X-Request-Id = %q, want %q", id, NoPictureRequestID)
			}
			want.check(t, body)
			// The key suffix selects the same shape.
			keyStatus, _, keyBody := f.Do("POST", Prefix+"/images/generations", "fake-no-picture-"+shape, request)
			if keyStatus != status || len(keyBody) != len(body) {
				t.Errorf("key selector answered %d %v, header selector %d %v", keyStatus, keyBody, status, body)
			}
		})
	}

	t.Run("default shape", func(t *testing.T) {
		_, _, body := f.Do("POST", Prefix+"/images/generations", "fake-no-picture", request)
		if list, ok := body["data"].([]any); !ok || len(list) != 0 {
			t.Errorf("data = %v, want an empty list", body["data"])
		}
	})
	t.Run("no-content is a 204 that only echoes the request ID", func(t *testing.T) {
		status, header, raw := f.Raw("POST", Prefix+"/images/generations", key, request,
			"X-Fake-Scenario", "no-picture", NoPictureShapeHeader, "no-content", "X-Request-ID", "client-sent-id")
		if status != http.StatusNoContent || len(raw) != 0 {
			t.Fatalf("status = %d, %d bytes, want an empty 204", status, len(raw))
		}
		if header.Get("X-Request-Id") != "client-sent-id" {
			t.Errorf("X-Request-Id = %q, want the id the client sent", header.Get("X-Request-Id"))
		}
	})
	t.Run("an unknown shape is refused", func(t *testing.T) {
		status, _, body := f.Do("POST", Prefix+"/images/generations", key, request,
			"X-Fake-Scenario", "no-picture", NoPictureShapeHeader, "no-such-shape")
		if status != http.StatusBadRequest {
			t.Fatalf("status = %d %v, want 400", status, body)
		}
	})
	t.Run("an edit answers it too, after the request is validated", func(t *testing.T) {
		status, _, body := f.Do("POST", Prefix+"/images/edits", key, editBody(t, "image[]", true),
			"X-Fake-Scenario", "no-picture")
		if status != http.StatusOK {
			t.Fatalf("status = %d %v", status, body)
		}
		if list, ok := body["data"].([]any); !ok || len(list) != 0 {
			t.Errorf("data = %v, want an empty list", body["data"])
		}
		if status, _, _ = f.Do("POST", Prefix+"/images/generations", key, map[string]any{"model": Model},
			"X-Fake-Scenario", "no-picture"); status != http.StatusBadRequest {
			t.Errorf("a request without a prompt answered %d, want the validation 400", status)
		}
	})
}
