package meshy_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
)

// #1357: only a FAILED task that reports a positive consumed_credits is a
// charged failure, polled or delivered by webhook. Silence, null, zero and a
// value that is not a number change nothing and break nothing; the price a
// queued or running task shows, and what a canceled one reports, is no charge.
func TestFailedMeshyTaskIsChargedOnlyWhenItSaysSo(t *testing.T) {
	for name, test := range map[string]struct {
		status, credits string // credits is the raw JSON value; "" leaves the field out
		phase           generation.UpstreamPhase
		want            bool
	}{
		"positive":     {"FAILED", "20", generation.UpstreamFailed, true},
		"fraction":     {"FAILED", "0.5", generation.UpstreamFailed, true},
		"zero":         {"FAILED", "0", generation.UpstreamFailed, false},
		"missing":      {"FAILED", "", generation.UpstreamFailed, false},
		"null":         {"FAILED", "null", generation.UpstreamFailed, false},
		"text":         {"FAILED", `"20"`, generation.UpstreamFailed, false},
		"object":       {"FAILED", `{"amount":20}`, generation.UpstreamFailed, false},
		"out of range": {"FAILED", "1e999", generation.UpstreamFailed, false},
		"negative":     {"FAILED", "-5", generation.UpstreamFailed, false},
		"queued":       {"PENDING", "20", generation.UpstreamAccepted, false},
		"running":      {"IN_PROGRESS", "20", generation.UpstreamRunning, false},
		"canceled":     {"CANCELED", "20", generation.UpstreamCanceled, false},

		"canceled, zero":    {"CANCELED", "0", generation.UpstreamCanceled, false},
		"canceled, null":    {"CANCELED", "null", generation.UpstreamCanceled, false},
		"canceled, missing": {"CANCELED", "", generation.UpstreamCanceled, false},
	} {
		t.Run(name, func(t *testing.T) {
			body := fmt.Sprintf(`{"id":"remote-7","status":%q,"progress":10,"task_error":{"type":"server_error","message":"m"}`, test.status)
			if test.credits != "" {
				body += `,"consumed_credits":` + test.credits
			}
			body += "}"
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer upstream.Close()
			adapter := newMeshyAdapter(t, meshy.Config{BaseURL: upstream.URL, APIKey: "meshy-key", HTTPClient: upstream.Client(), AllowHTTPAssets: true})
			offering := generation.Offering{ProviderID: "meshy", ModelID: "meshy-test", Capability: generation.TextTo3D,
				ProviderOptions: json.RawMessage(`{"endpoint":"text-to-3d","api_version":"v2"}`)}
			job := generation.UpstreamJob{ProviderID: "meshy", RemoteID: "remote-7"}
			polled, err := adapter.Observe(context.Background(), generation.ObserveRequest{Offering: offering, Job: job})
			if err != nil {
				t.Fatal(err)
			}
			delivered, err := adapter.DecodeWebhook(context.Background(), generation.WebhookDecodeRequest{Offering: offering, Job: job, Payload: []byte(body)})
			if err != nil {
				t.Fatal(err)
			}
			for source, observation := range map[string]generation.Observation{"poll": polled, "webhook": delivered} {
				failure := observation.Failure
				if observation.Phase != test.phase || (failure != nil && failure.Charged) != test.want {
					t.Fatalf("%s: phase = %s failure = %+v, want charged %v", source, observation.Phase, failure, test.want)
				}
				if test.phase == generation.UpstreamFailed && (failure.Class != generation.FailureUpstreamUnavailable || !failure.Retryable) {
					t.Fatalf("%s: failure = %+v", source, failure)
				}
				// #1398: only a canceled task that reports zero says it was free.
				if free := test.status == "CANCELED" && test.credits == "0"; failure != nil && failure.NotCharged != free {
					t.Fatalf("%s: failure = %+v, want not charged %v", source, failure, free)
				}
			}
		})
	}
}
