package generation_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// canceledCharge1345 cancels the Task and reads what is known of its charge.
func canceledCharge1345(t *testing.T, h *harness, id generation.TaskID) generation.CanceledCharge {
	t.Helper()
	task, err := h.module.Cancel(context.Background(), "owner-a", id)
	if err != nil || task.State != generation.TaskCanceled {
		t.Fatalf("cancel = %s, %v", task.State, err)
	}
	view, err := h.module.RefetchEligibility(context.Background(), "owner-a", id)
	if err != nil || view.Eligible {
		t.Fatalf("view = %+v, %v", view, err)
	}
	return view.CanceledCharge
}

// #1345: what the stored Attempts prove about a canceled Task's charge.
func TestCanceledChargeFollowsTheAttempts1345(t *testing.T) {
	expect := func(t *testing.T, got, want generation.CanceledCharge) {
		t.Helper()
		if got != want {
			t.Fatalf("charge = %q, want %q", got, want)
		}
	}
	meshy := func(t *testing.T, port generation.ProviderPort) (*harness, generation.TaskID) {
		h := newHarness(t, port, nil)
		return h, h.submitRetryTask(t, generation.TextTo3D, "meshy/meshy-7.1/text-to-3d", `{"prompt":"stool"}`)
	}
	t.Run("still queued", func(t *testing.T) {
		h, id := meshy(t, mock.New())
		expect(t, canceledCharge1345(t, h, id), generation.CanceledUncharged)
	})
	t.Run("refused by a rate limit", func(t *testing.T) {
		h, id := newQueueHarness(t, newScripted(false, limited(0)))
		h.reconcile(t)
		expect(t, canceledCharge1345(t, h, id), generation.CanceledUncharged)
	})
	t.Run("submission without an answer", func(t *testing.T) {
		port := &cancelingPort1345{ProviderPort: mock.New()}
		h, id := meshy(t, port)
		port.start = func() { expect(t, canceledCharge1345(t, h, id), generation.CanceledMayBeCharged) }
		h.reconcile(t)
		if port.start != nil {
			t.Fatal("the task was not submitted")
		}
	})
	t.Run("failed job waiting for its resend", func(t *testing.T) {
		h, _, id := failedJobTask(t, always("task-failed"), nil)
		h.waitForResend(t, id)
		expect(t, canceledCharge1345(t, h.harness, id), generation.CanceledMayBeCharged)
	})
	t.Run("accepted, then finished", func(t *testing.T) {
		for state, want := range map[generation.TaskState]generation.CanceledCharge{
			generation.TaskRunning:       generation.CanceledMayBeCharged,
			generation.TaskMaterializing: generation.CanceledCharged,
		} {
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
			expect(t, canceledCharge1345(t, h, id), want)
		}
	})
}

// cancelingPort1345 runs start once, while the submission is on the wire.
type cancelingPort1345 struct {
	generation.ProviderPort
	start func()
}

func (p *cancelingPort1345) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	if start := p.start; start != nil {
		p.start = nil
		start()
	}
	return p.ProviderPort.Start(ctx, request)
}

func TestProcessingStepTask1345(t *testing.T) {
	for key, want := range map[string]bool{"processing:plan-1:0:2": true, "agent-call-1": false, "": false} {
		if got := generation.ProcessingStepTask(generation.Task{IdempotencyKey: key}); got != want {
			t.Errorf("%q = %v", key, got)
		}
	}
}
