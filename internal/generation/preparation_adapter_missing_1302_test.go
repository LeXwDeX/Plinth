package generation_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
)

// #1302: a connection removed while a Task is PREPARING. The first dispatch only
// uploads a file, so the failure names no charge; once the second one, which
// creates the job, was permitted, the job may exist and the reason says so.
func TestAdapterMissingWhilePreparingNamesAPossibleJobOnly1302(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		jobRequest bool
		reason     string
	}{
		{"only the file was uploaded", false, generation.FailureReasonAdapterUnavailable},
		{"the job request may have been sent", true, generation.FailureReasonAdapterUnavailableAfterSubmit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := &preparationAdapter{}
			h, registry := adapterMissingHarness(t, adapter, func(dependencies *generation.Dependencies) {
				// The harness's wrapper hides ResumePreparation: register the adapter itself.
				direct := providers.NewRegistry()
				if err := direct.Register("meshy.v2", adapter); err != nil {
					t.Fatal(err)
				}
				dependencies.Providers = direct
			})
			id := submitMeshyPrompt(t, h, "connection removed while preparing")
			h.reconcile(t)
			if tc.jobRequest {
				adapter.afterConvert = func() { panic("process died after the job request") }
				h.clock.Advance(time.Minute)
				if _, err := h.module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: "crash", LeaseFor: time.Minute, BatchSize: 1}); err == nil {
					t.Fatal("want simulated crash error")
				}
			}
			aggregate, err := h.repository.Load(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if attempt := aggregate.CurrentAttempt; attempt == nil || attempt.LastObservationPhase != generation.UpstreamPreparing || attempt.UpstreamJob != nil {
				t.Fatalf("the Task is not preparing: %+v", attempt)
			}
			registry.gone.Store(true)
			h.clock.Advance(2 * time.Minute)
			failure := h.runUntilTerminal(t, "owner-a", id).Failure
			if failure == nil || failure.Reason != tc.reason {
				t.Fatalf("failure = %#v, want reason %s", failure, tc.reason)
			}
			if failure.Class != generation.FailureInternal || failure.Retryable || failure.Ambiguous {
				t.Fatalf("classification = %#v", failure)
			}
			if exit := adapterMissingExit(t, h, id); exit != "attempt.adapter_missing" {
				t.Fatalf("exit = %q", exit)
			}
		})
	}
}
