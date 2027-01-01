package generation_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

const mayChargeReason1413 = "failure.reason.canceled_by_user_may_charge"

// #1413: the reason of a Task the person stopped says that the provider may
// still charge exactly when the kernel cannot prove that it does not.
func TestCanceledReasonSaysAPossibleCharge1413(t *testing.T) {
	t.Parallel()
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
		// #1444: the Agent reads the same judgment, frozen with the Task.
		frozen, stopped := generation.UserCanceled(task)
		want1444 := map[generation.CanceledCharge]generation.UserCancellation{
			generation.CanceledUncharged:    generation.UserCanceledUncharged,
			generation.CanceledMayBeCharged: generation.UserCanceledMayBeCharged,
			generation.CanceledCharged:      generation.UserCanceledCharged,
		}[charge]
		if !stopped || frozen != want1444 {
			t.Fatalf("frozen judgment = %q (%t), want %q", frozen, stopped, want1444)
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

// A free refetch only reads the finished job of its source, so stopping it
// names no charge even after it started.
func TestCanceledRefetchNamesNoCharge1413(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "")
	id := startRefetch1356(t, h, source.ID)
	h.reconcile(t)
	aggregate, err := h.repository.Load(context.Background(), id)
	if err != nil || aggregate.CurrentAttempt == nil || aggregate.Task.State.Terminal() {
		t.Fatalf("the refetch is not running: %+v, %v", aggregate.Task, err)
	}
	task, err := h.module.Cancel(context.Background(), "owner-a", id)
	if err != nil || task.State != generation.TaskCanceled || task.Failure == nil || task.Failure.Reason != generation.FailureReasonCanceledByUser {
		t.Fatalf("canceled refetch = %s %+v, %v", task.State, task.Failure, err)
	}
}

// While a Task is PREPARING only its file was uploaded; the job exists at the
// earliest once the second dispatch was permitted (#1302).
func TestCanceledWhilePreparingNamesAPossibleJobOnly1413(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		jobRequest bool
		reason     string
	}{
		"only the file was uploaded":         {false, generation.FailureReasonCanceledByUser},
		"the job request may have been sent": {true, mayChargeReason1413},
	} {
		t.Run(name, func(t *testing.T) {
			adapter := &preparationAdapter{}
			h, _ := adapterMissingHarness(t, adapter, func(dependencies *generation.Dependencies) {
				// The harness's wrapper hides ResumePreparation: register the adapter itself.
				direct := providers.NewRegistry()
				if err := direct.Register("meshy.v2", adapter); err != nil {
					t.Fatal(err)
				}
				dependencies.Providers = direct
			})
			id := submitMeshyPrompt(t, h, "stopped while preparing")
			h.reconcile(t)
			if tc.jobRequest {
				adapter.afterConvert = func() { panic("process died after the job request") }
				h.clock.Advance(time.Minute)
				if _, err := h.module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: "crash", LeaseFor: time.Minute, BatchSize: 1}); err == nil {
					t.Fatal("want simulated crash error")
				}
			}
			aggregate, err := h.repository.Load(context.Background(), id)
			if err != nil || aggregate.CurrentAttempt == nil || aggregate.CurrentAttempt.LastObservationPhase != generation.UpstreamPreparing {
				t.Fatalf("the Task is not preparing: %+v, %v", aggregate.CurrentAttempt, err)
			}
			task, err := h.module.Cancel(context.Background(), "owner-a", id)
			if err != nil || task.Failure == nil || task.Failure.Reason != tc.reason {
				t.Fatalf("failure = %+v, %v, want reason %s", task.Failure, err, tc.reason)
			}
		})
	}
}
