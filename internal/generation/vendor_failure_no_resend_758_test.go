package generation_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

// #758 AC-3: a Tripo task the upstream accepted and then failed with
// error_code 1001 (the fake's task-failed scenario, the shape of the
// production R-704e failure) ends the public Task failed after one upstream
// task under the default Catalog, whose failed-job budget is zero (#1215; a
// budget of one is covered in failed_job_retry_1215_test.go). The Offering's
// retry policy declares upstream_unavailable retryable (max_attempts 5), but the
// failure is not retryable, so that budget sends nothing again; the retry is
// the person's one step (generation.UserRetryable).
func TestTripoTaskFailedWith1001IsNotResentBySystem(t *testing.T) {
	t.Parallel()
	var creates atomic.Int32
	fake, err := fakeupstream.New(fakeupstream.Config{}, tripov3.Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == tripov3.Prefix+"/generation/text-to-model" {
			creates.Add(1)
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var config tripo.Config
	for _, connection := range taskCatalog.Application().Runtime.ProviderConnections {
		if connection.AdapterKey == "tripo.v3" {
			config.ErrorMapping, config.StatusMapping = connection.ErrorMapping, connection.StatusMapping
		}
	}
	config.BaseURL = server.URL + tripov3.Prefix
	config.APIKey = fakeupstream.KeyPrefix + string(fakeupstream.ScenarioTaskFailed)
	config.HTTPClient, config.AllowHTTPAssets = server.Client(), true
	adapter, err := tripo.New(config)
	if err != nil {
		t.Fatal(err)
	}
	const offeringID = "tripo/tripo-v3.1-full/text-to-3d"
	offering, ok := taskCatalog.Get(offeringID)
	if !ok || offering.Retry.MaxAttempts < 2 {
		t.Fatalf("offering %s retry = %+v", offeringID, offering.Retry)
	}
	if offering.FailedJobRetry != nil {
		t.Fatalf("the default Catalog declares %+v, want no resend of a failed job", offering.FailedJobRetry)
	}
	h := newHarness(t, adapter, nil)
	accepted, err := h.submitApproved(t, context.Background(), generation.SubmitCommand{
		OwnerID: "owner-758", Capability: generation.TextTo3D, OfferingID: offeringID,
		Input: []byte(`{"prompt":"a carved oak chair","authorize_extra_credits":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.runUntilTerminal(t, "owner-758", accepted.TaskID)
	// A few more passes: nothing schedules a second attempt later either.
	for range 5 {
		h.reconcile(t)
	}
	task, err := h.module.Get(context.Background(), "owner-758", accepted.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	failure := task.Failure
	if task.State != generation.TaskFailed || failure == nil || failure.Class != generation.FailureUpstreamUnavailable ||
		failure.UpstreamCode != "1001" || failure.Retryable || failure.Ambiguous {
		t.Fatalf("task = %s failure = %+v", task.State, failure)
	}
	if got := creates.Load(); got != 1 {
		t.Fatalf("upstream task creations = %d, want 1", got)
	}
	if task.SystemRetry != nil {
		t.Fatalf("the Task claims the system retried it: %+v", task.SystemRetry)
	}
	if !generation.UserRetryable(failure) {
		t.Fatal("the vendor failure is not the person's to retry")
	}
}
