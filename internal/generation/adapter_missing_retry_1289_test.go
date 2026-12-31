package generation_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// acceptedThenRefusedPort accepts the first submission and reports that job as
// failed on the upstream's side; the second submission is refused by the rate
// limit. Both leave the Task waiting for another Attempt.
type acceptedThenRefusedPort struct {
	generation.ProviderPort
	starts atomic.Int32
}

func (p *acceptedThenRefusedPort) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	if p.starts.Add(1) > 1 {
		return generation.Observation{}, &generation.ProviderError{Failure: limited(0)}
	}
	return p.ProviderPort.Start(ctx, request)
}

func (p *acceptedThenRefusedPort) Observe(context.Context, generation.ObserveRequest) (generation.Observation, error) {
	return generation.Observation{Phase: generation.UpstreamFailed, Failure: unavailable()}, nil
}

// waitingAdapterGone submits a Task, runs it until it waits after attempts
// Attempts, takes the adapters away and returns how the Task ended.
func waitingAdapterGone(t *testing.T, adapter generation.ProviderPort, attempts int) generation.Task {
	t.Helper()
	ctx := context.Background()
	h, registry := adapterMissingHarness(t, adapter, func(dependencies *generation.Dependencies) {
		if _, prepares := adapter.(generation.ProviderPreparationResumer); !prepares {
			return
		}
		// The harness's wrapper hides ResumePreparation: register the adapter itself.
		direct := providers.NewRegistry()
		if err := direct.Register("meshy.v2", adapter); err != nil {
			t.Fatal(err)
		}
		dependencies.Providers = direct
	})
	id := submitMeshyPrompt(t, h, "adapter goes away between two attempts")
	for range 20 {
		h.reconcile(t)
		aggregate, err := h.repository.Load(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if aggregate.Task.State.Terminal() {
			t.Fatalf("the Task ended before it waited: %#v", aggregate.Task.Failure)
		}
		if current := aggregate.CurrentAttempt; aggregate.Task.State == generation.TaskQueued && current != nil && current.Ordinal == attempts {
			registry.gone.Store(true)
			break
		}
		h.clock.Advance(5 * time.Minute)
	}
	if !registry.gone.Load() {
		t.Fatalf("the Task never waited after attempt %d", attempts)
	}
	h.clock.Advance(5 * time.Minute)
	task := h.runUntilTerminal(t, "owner-a", id)
	if exit := adapterMissingExit(t, h, id); exit != "attempt.adapter_missing" {
		t.Fatalf("exit = %q, failure = %#v", exit, task.Failure)
	}
	return task
}

// #1289: an Attempt the upstream accepted may have been charged, also when it
// failed and the adapter is gone before the next one. The reason says so, even
// if a later Attempt was refused; nothing else about the failure changes.
func TestAdapterMissingBetweenAttemptsNamesAnEarlierSubmission1289(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		adapter  generation.ProviderPort
		attempts int
		reason   string
	}{
		{"the only Attempt was accepted", &acceptedThenRefusedPort{ProviderPort: mock.New()}, 1, generation.FailureReasonAdapterUnavailableAfterSubmit},
		{"an Attempt before a refused one was accepted", &acceptedThenRefusedPort{ProviderPort: mock.New()}, 2, generation.FailureReasonAdapterUnavailableAfterSubmit},
		{"only the file upload before a refused job was accepted", &preparationAdapter{resumeError: &generation.ProviderError{Failure: limited(0)}}, 1, generation.FailureReasonAdapterUnavailable},
		{"no Attempt was accepted", newScripted(false, limited(0), limited(0)), 1, generation.FailureReasonAdapterUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failure := waitingAdapterGone(t, tc.adapter, tc.attempts).Failure
			if failure == nil || failure.Reason != tc.reason {
				t.Fatalf("failure = %#v, want reason %s", failure, tc.reason)
			}
			if failure.Class != generation.FailureInternal || failure.Retryable || failure.Ambiguous || failure.SafeDetail != "adapter_unregistered" {
				t.Fatalf("the classification changed: %#v", failure)
			}
		})
	}
}
