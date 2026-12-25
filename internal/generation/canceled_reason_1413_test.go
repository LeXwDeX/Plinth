package generation_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

const mayChargeReason1413 = "failure.reason.canceled_by_user_may_charge"

// #1413: the reason of a Task the person stopped says that the provider may
// still charge exactly when the kernel cannot prove that it does not.
func TestCanceledReasonSaysAPossibleCharge1413(t *testing.T) {
	check := func(t *testing.T, h *harness, id generation.TaskID, want string) {
		t.Helper()
		charge := canceledCharge1345(t, h, id)
		task, err := h.module.Get(context.Background(), "owner-a", id)
		if err != nil || task.Failure == nil {
			t.Fatalf("task = %+v, %v", task, err)
		}
		if task.Failure.Reason != want || (want == mayChargeReason1413) != (charge != generation.CanceledUncharged) {
			t.Fatalf("reason = %q with charge %q, want %q", task.Failure.Reason, charge, want)
		}
		// Only the text differs: no retry or billing rule may read a new fact.
		if failure := task.Failure; failure.Class != generation.FailureRejected || failure.Retryable || failure.Ambiguous ||
			failure.Charged || failure.ChargeUnconfirmed {
			t.Fatalf("failure = %+v", failure)
		}
	}
	meshy := func(t *testing.T, port generation.ProviderPort) (*harness, generation.TaskID) {
		h := newHarness(t, port, nil)
		return h, h.submitRetryTask(t, generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", `{"prompt":"stool"}`)
	}
	t.Run("never submitted", func(t *testing.T) {
		h, id := meshy(t, mock.New())
		check(t, h, id, generation.FailureReasonCanceledByUser)
	})
	t.Run("refused by a rate limit", func(t *testing.T) {
		h, id := newQueueHarness(t, newScripted(false, limited(0)))
		h.reconcile(t)
		check(t, h, id, generation.FailureReasonCanceledByUser)
	})
	t.Run("submission without an answer", func(t *testing.T) {
		port := &cancelingPort1345{ProviderPort: mock.New()}
		h, id := meshy(t, port)
		port.start = func() { check(t, h, id, mayChargeReason1413) }
		h.reconcile(t)
		if port.start != nil {
			t.Fatal("the task was not submitted")
		}
	})
	t.Run("failed job waiting for its resend", func(t *testing.T) {
		h, _, id := failedJobTask(t, always("task-failed"), nil)
		h.waitForResend(t, id)
		check(t, h.harness, id, mayChargeReason1413)
	})
	for _, state := range []generation.TaskState{generation.TaskRunning, generation.TaskMaterializing} {
		t.Run(string(state), func(t *testing.T) {
			h, id := meshy(t, mock.New())
			for range 20 {
				task, err := h.module.Get(context.Background(), "owner-a", id)
				if err != nil {
					t.Fatal(err)
				}
				if task.State == state {
					break
				}
				h.reconcile(t)
			}
			check(t, h, id, mayChargeReason1413)
		})
	}
}
