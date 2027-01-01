package generation_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// upstreamCanceled1398 ends every accepted job as canceled by the provider.
type upstreamCanceled1398 struct {
	generation.ProviderPort
	notCharged bool
}

func (p upstreamCanceled1398) Observe(_ context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	return generation.Observation{Phase: generation.UpstreamCanceled, Job: &request.Job,
		Failure: &generation.Failure{Class: generation.FailureRejected, NotCharged: p.notCharged}}, nil
}

// #1345 item 23: a job the provider itself canceled is free only when the
// provider says so.
func TestProviderCanceledJobIsFreeWhenItSaysSo1398(t *testing.T) {
	t.Parallel()
	for notCharged, want := range map[bool]generation.CanceledCharge{true: generation.CanceledUncharged, false: generation.CanceledMayBeCharged} {
		h := newHarness(t, upstreamCanceled1398{mock.New(), notCharged}, nil)
		id := h.submitRetryTask(t, generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", `{"prompt":"stool"}`)
		runToTerminal(t, h, "owner-a", id, 20)
		if got := canceledCharge1345(t, h, id); got != want {
			t.Fatalf("not charged %v: charge = %q, want %q", notCharged, got, want)
		}
	}
}

// #1345 item 32: deleting a Task that waits for its retry after a refusal
// proves as little of a charge as canceling it first.
func TestDeletedTaskWaitingForItsRetryIsNotCharged1398(t *testing.T) {
	t.Parallel()
	charged := func(t *testing.T, h *harness, id generation.TaskID) int {
		t.Helper()
		task, err := h.module.Get(context.Background(), "owner-a", id)
		if err != nil {
			t.Fatal(err)
		}
		tombstoneTask(t, h, id)
		tasks, err := h.module.DeletedChargedTasks(context.Background(), "owner-a", task.SessionID, []generation.OfferingID{task.Offering.ID})
		if err != nil {
			t.Fatal(err)
		}
		return len(tasks)
	}
	h, id := newQueueHarness(t, newScripted(false, limited(0)))
	h.reconcile(t)
	if n := charged(t, h, id); n != 0 {
		t.Fatalf("a refused submission reads as charged: %d", n)
	}
	// One that the provider has may be charged.
	h, id = newQueueHarness(t, mock.New())
	h.reconcile(t)
	if n := charged(t, h, id); n != 1 {
		t.Fatalf("an accepted job reads as free: %d", n)
	}
	// So may a failed job whose Task waits to send it again.
	failed, _, id := failedJobTask(t, always("task-failed"), nil)
	failed.waitForResend(t, id)
	if n := charged(t, failed.harness, id); n != 1 {
		t.Fatalf("a failed job waiting for its resend reads as free: %d", n)
	}
}
