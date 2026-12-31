package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/authentication"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

const providerStatusRoute = "/api/v1/provider-status"

func readProviderStatus(handler http.Handler, owner, language string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, providerStatusRoute, nil)
	if owner != "" {
		request.Header.Set("X-User-ID", owner)
	}
	if language != "" {
		request.Header.Set("Accept-Language", language)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

// #1263 through the real kernel: Tasks of two people that succeeded, failed for
// good, were canceled and still wait. Both people read the same totals, and the
// answer holds nothing but provider names, numbers and states.
func TestProviderStatusSumsEveryOwnersTasksAndNamesNobody(t *testing.T) {
	t.Parallel()
	module, handler, _ := newHTTPHarness(t)
	ctx := context.Background()
	submit := func(owner generation.OwnerID, prompt string) generation.TaskID {
		t.Helper()
		accepted, err := submitHarnessTask(t, module, ctx, generation.SubmitCommand{
			OwnerID: owner, Capability: generation.TextToImage, OfferingID: "openai/gpt-image-2/text-to-image",
			Input: json.RawMessage(`{"prompt":"` + prompt + `"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return accepted.TaskID
	}
	ended := map[generation.TaskID]generation.OwnerID{
		submit("owner-a", "confidential fox"):                             "owner-a",
		submit("owner-b", "confidential owl"):                             "owner-b",
		submit("owner-b", "confidential cat"):                             "owner-b",
		submit("owner-a", "confidential "+mock.MarkerInsufficientBalance): "owner-a",
	}
	for range 40 {
		if _, err := module.ReconcileOnce(ctx, generation.CoordinatorConfig{WorkerID: "status-test", LeaseFor: time.Minute, BatchSize: 10}); err != nil {
			t.Fatal(err)
		}
		open := 0
		for id, owner := range ended {
			task, err := module.Get(ctx, owner, id)
			if err != nil {
				t.Fatal(err)
			}
			if !task.State.Terminal() {
				open++
			}
		}
		if open == 0 {
			break
		}
		time.Sleep(12 * time.Millisecond)
	}
	canceled := submit("owner-b", "confidential dog")
	if _, err := module.Cancel(ctx, "owner-b", canceled); err != nil {
		t.Fatal(err)
	}
	waiting := submit("owner-a", "confidential hen")

	first := readProviderStatus(handler, "owner-a", "")
	second := readProviderStatus(handler, "owner-b", "")
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("status = %d %s / %d", first.Code, first.Body, second.Code)
	}
	if first.Body.String() != second.Body.String() {
		t.Fatalf("two people read different totals:\n%s\n%s", first.Body, second.Body)
	}
	if first.Header().Get("Cache-Control") == "" {
		t.Fatal("no Cache-Control")
	}
	var body struct {
		WindowSeconds int              `json:"window_seconds"`
		Providers     []map[string]any `json:"providers"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.WindowSeconds != 600 || len(body.Providers) != 9 { // #1480 adds Alibaba Cloud Model Studio
		t.Fatalf("window %d, %d providers: %s", body.WindowSeconds, len(body.Providers), first.Body)
	}
	for _, row := range body.Providers {
		keys := make([]string, 0, len(row))
		for key := range row {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if want := []string{"failure_rate", "name", "provider", "queued", "running", "state"}; !reflect.DeepEqual(keys, want) {
			t.Fatalf("row fields = %v, want %v", keys, want)
		}
		want := map[string]any{"provider": row["provider"], "name": row["name"], "state": row["state"], "queued": 0.0, "running": 0.0, "failure_rate": nil}
		if row["provider"] == "openai" {
			// One of four failed; four are fewer than the smallest sample.
			want = map[string]any{"provider": "openai", "name": "OpenAI", "state": "normal", "queued": 1.0, "running": 0.0, "failure_rate": 0.25}
		}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("row = %v, want %v", row, want)
		}
	}
	for _, secret := range []string{"owner-", "confidential", string(waiting), string(canceled), "http://", "https://", "gpt-image"} {
		if strings.Contains(first.Body.String(), secret) {
			t.Fatalf("the answer holds %q: %s", secret, first.Body)
		}
	}
	if english := readProviderStatus(handler, "owner-a", "en"); !strings.Contains(english.Body.String(), `"Background removal"`) ||
		!strings.Contains(english.Body.String(), `"Platform processing"`) {
		t.Fatalf("english names: %s", english.Body)
	}
}

func TestProviderStatusNeedsALogin(t *testing.T) {
	t.Parallel()
	_, handler, _ := newHTTPHarnessWithAuthentication(t, nil, nil, func(config *authentication.Config) {
		config.Fallback = deniedFallbackIdentity{}
	})
	if response := readProviderStatus(handler, "owner-a", ""); response.Code != http.StatusUnauthorized ||
		strings.Contains(response.Body.String(), "providers") {
		t.Fatalf("anonymous read = %d %s", response.Code, response.Body)
	}
}
