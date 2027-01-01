package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// #1107: the public Offering list says which models compose a masked result
// back onto its picture, and nothing of the protocol that declares it.
func TestPublicOfferingsSayWhichModelsComposeAMask(t *testing.T) {
	t.Parallel()
	_, handler, _ := newHTTPHarness(t)
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/api/v1/offerings?capability=image-to-image", nil))
	var decoded struct {
		Offerings []map[string]any `json:"offerings"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &decoded); err != nil || out.Code != http.StatusOK {
		t.Fatalf("offerings: %d, %v", out.Code, err)
	}
	composing := map[any]bool{}
	for _, offering := range decoded.Offerings {
		if _, exposed := offering["provider_options"]; exposed {
			t.Errorf("%v projects provider_options", offering["id"])
		}
		if declared, present := offering["mask_composite"]; present {
			composing[offering["id"]] = declared == true
		}
	}
	// The other Offering that declares it (GPT Image 2.5) is not enabled, so it is not listed.
	const gpt, qwen = "openai/gpt-image-2/image-to-image", "bailian/qwen-image-3.5/image-to-image"
	if len(composing) != 2 || !composing[gpt] || !composing[qwen] {
		t.Fatalf("offerings with mask_composite = %v", composing)
	}
	// #1483: only an Offering that sends its mask as a reference enlarges the answer.
	for _, offering := range decoded.Offerings {
		if enlarges := offering["mask_enlarge"] == true; enlarges != (offering["id"] == qwen) {
			t.Errorf("%v mask_enlarge = %v", offering["id"], offering["mask_enlarge"])
		}
	}
}
