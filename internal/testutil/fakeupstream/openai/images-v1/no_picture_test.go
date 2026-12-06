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
			if len(list) != 1 {
				t.Fatalf("data = %v, want one entry", body["data"])
			}
			entry, _ := list[0].(map[string]any)
			if _, present := entry["b64_json"]; present || entry["image_base64"] == nil || entry["revised_prompt"] != prompt {
				t.Errorf("data = %v, want one entry without b64_json that carries the prompt and another image field", body["data"])
			}
		}},
		"b64-empty": {http.StatusOK, func(t *testing.T, body map[string]any) {
			list, _ := body["data"].([]any)
			if len(list) != 1 {
				t.Fatalf("data = %v, want one entry", body["data"])
			}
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
			if keyStatus != status {
				t.Errorf("key selector answered %d %v, header selector %d %v", keyStatus, keyBody, status, body)
			}
			want.check(t, keyBody)
			// ScenarioFromKey also takes '_' after the scenario name.
			keyStatus, _, keyBody = f.Do("POST", Prefix+"/images/generations", "fake-no-picture_"+shape, request)
			if keyStatus != status {
				t.Errorf("'_' key selector answered %d %v, header selector %d %v", keyStatus, keyBody, status, body)
			}
			want.check(t, keyBody)
		})
	}

	t.Run("default shape", func(t *testing.T) {
		// A key suffix that names no shape is a free-form key suffix, as with
		// every other fake-<scenario>[-suffix] key.
		for _, apiKey := range []string{"fake-no-picture", "fake-no-picture-key1"} {
			status, _, body := f.Do("POST", Prefix+"/images/generations", apiKey, request)
			if list, ok := body["data"].([]any); status != http.StatusOK || !ok || len(list) != 0 {
				t.Errorf("key %s: status %d, data = %v, want an empty list", apiKey, status, body["data"])
			}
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
		// Without a request ID to echo, the 204 carries no X-Request-Id.
		status, header, _ = f.Raw("POST", Prefix+"/images/generations", key, request,
			"X-Fake-Scenario", "no-picture", NoPictureShapeHeader, "no-content")
		if status != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", status)
		}
		if _, present := header["X-Request-Id"]; present {
			t.Errorf("X-Request-Id = %q, want no header when the client sent none", header.Get("X-Request-Id"))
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
