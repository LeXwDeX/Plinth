package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #1124: Gemini 3 Pro Image (taken down on the gateway on 2026-12-10) is gone
// from the Catalog, so a direct request for its Offering id is an unknown
// Offering: refused before anything is frozen or sent, in both locales (the
// #933 case of Seedream 4.5). The model switch is offered where a person picks
// a model (retired_generation_models), not by guessing on a direct request.
func TestDirectPreparationRefusesTheRemovedGemini3ProImageOffering(t *testing.T) {
	t.Parallel()
	_, api, _ := newHTTPHarness(t)
	server := httptest.NewServer(api)
	defer server.Close()
	created := boundaryRequest(t, api, http.MethodPost, "/api/chat/sessions", "owner-a", "application/json", `{"title":"gemini pro"}`)
	var session struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &session); err != nil || session.ID == "" {
		t.Fatalf("session = %d %s", created.Code, created.Body)
	}
	asset := uploadInputAsset(t, server.URL, "owner-a")
	for _, locale := range []string{"", "en"} {
		for capability, input := range map[string]string{
			"text-to-image":  `{"prompt":"a fox"}`,
			"image-to-image": `{"prompt":"a fox","reference_assets":["` + asset + `"]}`,
		} {
			request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/tasks/prepare", strings.NewReader(
				`{"session_id":"`+session.ID+`","capability":"`+capability+`","offering_id":"gemini/gemini-3-pro-image/`+capability+`","input":`+input+`}`))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("X-User-ID", "owner-a")
			request.Header.Set("Content-Type", "application/json")
			if locale != "" {
				request.Header.Set("Accept-Language", locale)
			}
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			_ = json.Unmarshal(readBody(t, response), &body)
			if response.StatusCode != http.StatusBadRequest || body["code"] != "unknown_offering" || body["prepared_input_id"] != nil {
				t.Fatalf("%s (%q) = %d %v", capability, locale, response.StatusCode, body)
			}
		}
	}
}
