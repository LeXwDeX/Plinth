package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1449: the 加工 panel asks what a plan would cost before the person confirms
// it. The answer is the price the plan then freezes, for the same parameters.
func TestProcessingQuoteIsThePriceThePlanFreezes(t *testing.T) {
	t.Parallel()
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	session := styleLock187Session(t, handler, cookie, "processing quote")
	source, asset := processingPurposeSource(t, module, session, "meshy/meshy-7.5/text-to-3d", `{"prompt":"a knight"}`)
	plans := func() int {
		t.Helper()
		response := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/processing-plans?session_id="+session, "", "")
		var listed struct{ Plans []json.RawMessage }
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &listed) != nil {
			t.Fatalf("plans: %d %s", response.Code, response.Body.String())
		}
		return len(listed.Plans)
	}
	quote := func(body string) []*processing.Price {
		t.Helper()
		before := plans()
		response := grantTestRequest(t, handler, cookie, http.MethodPost, "/api/v1/processing-plans/quote", body, "")
		var answer struct{ Quotes []*processing.Price }
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &answer) != nil {
			t.Fatalf("quote: %d %s", response.Code, response.Body.String())
		}
		if after := plans(); after != before {
			t.Fatalf("a quote left %d plans, want %d", after, before)
		}
		return answer.Quotes
	}
	for resolution, want := range map[string]string{"2k": "10", "8k": "15", "": "15"} {
		input := map[string]any{"prompt": "walnut", "authorize_extra_credits": true}
		if resolution != "" {
			input["texture_resolution"] = resolution
		}
		body := processingPurposeBody(t, session, source, asset, "meshy/processing/retexture", input)
		quotes := quote(body)
		if len(quotes) != 1 || quotes[0] == nil || quotes[0].NativeQuote == nil || quotes[0].NativeQuote.TotalAmount != want {
			t.Fatalf("%q quotes %+v, want %s", resolution, quotes, want)
		}
		created := grantTestRequest(t, handler, cookie, http.MethodPost, "/api/v1/processing-plans", body, "processing-quote-plan-"+resolution+session)
		var plan struct {
			Steps []processing.Price `json:"steps"`
		}
		if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &plan) != nil || len(plan.Steps) != 1 ||
			plan.Steps[0].NativeQuote == nil || plan.Steps[0].NativeQuote.TotalAmount != want {
			t.Fatalf("%q plan: %d %s, want %s", resolution, created.Code, created.Body.String(), want)
		}
	}
	// A step that cannot be priced now has no price, and does not hide that of the others.
	mixed := processingPurposeBody(t, session, source, asset, "meshy/processing/remesh", map[string]any{})
	var request map[string]any
	if err := json.Unmarshal([]byte(mixed), &request); err != nil {
		t.Fatal(err)
	}
	request["steps"] = append(request["steps"].([]any),
		map[string]any{"offering_id": "meshy/processing/rigging", "expected_offering_revision": "older", "input": map[string]any{}},
		map[string]any{"offering_id": "missing", "expected_offering_revision": "v1", "input": map[string]any{}})
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if quotes := quote(string(body)); len(quotes) != 3 || quotes[0] == nil || quotes[0].NativeQuote.TotalAmount != "5" || quotes[1] != nil || quotes[2] != nil {
		t.Fatalf("quotes = %+v", quotes)
	}
	for body, want := range map[string]int{
		`{"session_id":"somebody-elses","steps":[{"offering_id":"meshy/processing/remesh","input":{}}]}`: http.StatusNotFound,
		`{"session_id":"` + session + `","steps":[]}`:                                                    http.StatusBadRequest,
	} {
		if response := grantTestRequest(t, handler, cookie, http.MethodPost, "/api/v1/processing-plans/quote", body, ""); response.Code != want {
			t.Fatalf("%s = %d %s, want %d", body, response.Code, response.Body.String(), want)
		}
	}
}
