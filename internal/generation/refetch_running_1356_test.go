package generation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/taskretry"
)

// startRefetch1356 starts a free refetch and leaves it running.
func startRefetch1356(t *testing.T, h *harness, source generation.TaskID) generation.TaskID {
	t.Helper()
	result, err := h.module.RefetchUpstreamResult(context.Background(), "owner-a", source, generation.RefetchByOwner)
	if err != nil || result.TaskID == "" {
		t.Fatalf("refetch = %+v err=%v", result, err)
	}
	return result.TaskID
}

func refetchingRefusal1356(t *testing.T, h *harness, id generation.TaskID, want error) {
	t.Helper()
	before := meteredTasks(t, h)
	if result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(id)); !errors.Is(err, want) {
		t.Fatalf("retry of %s = %+v err=%v, want %v", id, result, err, want)
	}
	if after := meteredTasks(t, h); after != before {
		t.Fatalf("a refused retry created %d paid tasks", after-before)
	}
}

// While a free refetch runs, no card of the failure starts a paid run; its end
// decides at once what is offered next.
func TestNoPaidRetryWhileARefetchRuns1356(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"failed", "canceled", "delivered"} {
		t.Run(end, func(t *testing.T) {
			h, store, _ := newCompletionHarness(t)
			_, source := chargedConversion(t, h, store, "")
			earlier := refetchOnce(t, h, store, source.ID, true)
			running := startRefetch1356(t, h, source.ID)
			for _, id := range []generation.TaskID{source.ID, earlier.ID} {
				outlook := outlookOf(t, h, id)
				if outlook.Retry != generation.RetryRefetching || outlook.RefetchTaskID != running || outlook.SourceTaskID != source.ID ||
					outlook.ChargesAgain || outlook.ResultTaskID != "" {
					t.Fatalf("outlook of %s = %+v", id, outlook)
				}
				refetchingRefusal1356(t, h, id, taskretry.ErrRefetching)
			}
			switch end {
			case "canceled":
				if _, err := h.module.Cancel(context.Background(), "owner-a", running); err != nil {
					t.Fatal(err)
				}
			default:
				store.setFailing(end == "failed")
				runToTerminal(t, h, "owner-a", running, 30)
				store.setFailing(false)
			}
			if end == "delivered" {
				outlook := outlookOf(t, h, earlier.ID)
				if outlook.Retry != generation.RetryDelivered || outlook.ResultTaskID != running || outlook.RefetchTaskID != "" {
					t.Fatalf("outlook = %+v", outlook)
				}
				refusedRetry(t, h, earlier.ID)
				return
			}
			outlook := outlookOf(t, h, source.ID)
			if outlook.Retry != generation.RetryAllowed || !outlook.ChargesAgain || !outlook.Refetchable || outlook.RefetchTaskID != "" {
				t.Fatalf("outlook = %+v", outlook)
			}
			if result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(source.ID)); err != nil || result.TaskID == "" || result.Replayed {
				t.Fatalf("retry = %+v err=%v", result, err)
			}
		})
	}
}

// A step without proof of a charge has no judgment of its own, except while its
// result is being fetched again.
func TestAFreeTaskIsJudgedOnlyWhileItsRefetchRuns1356(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "")
	execute1348(t, h, `UPDATE generation_tasks SET offering_json=json_set(offering_json,'$.credits_metered',json('false')) WHERE id=?`, source.ID)
	running := startRefetch1356(t, h, source.ID)
	if outlook := outlookOf(t, h, source.ID); outlook.Retry != generation.RetryRefetching || outlook.RefetchTaskID != running {
		t.Fatalf("outlook = %+v", outlook)
	}
	if _, err := h.module.Cancel(context.Background(), "owner-a", running); err != nil {
		t.Fatal(err)
	}
	if task, err := h.module.Get(context.Background(), "owner-a", source.ID); err != nil || task.RetryOutlook != nil {
		t.Fatalf("outlook = %+v %v", task.RetryOutlook, err)
	}
}

// A plan's step is still refused as the plan's own, and gets its plan back once
// the refetch ended.
func TestAPlanStepWaitsForItsRunningRefetch1356(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "processing:plan-1348:0:0")
	running := startRefetch1356(t, h, source.ID)
	if outlook := outlookOf(t, h, source.ID); outlook.Retry != generation.RetryRefetching || outlook.RefetchTaskID != running {
		t.Fatalf("outlook = %+v", outlook)
	}
	refetchingRefusal1356(t, h, source.ID, taskretry.ErrNotRetryable)
	if _, err := h.module.Cancel(context.Background(), "owner-a", running); err != nil {
		t.Fatal(err)
	}
	if outlook := outlookOf(t, h, source.ID); outlook.Retry != generation.RetryPlanStep || outlook.PlanID != "plan-1348" {
		t.Fatalf("outlook = %+v", outlook)
	}
}

// A retry that was already paid for stays the answer: it starts nothing new.
func TestAnEarlierPaidRetryAnswersWhileARefetchRuns1356(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "")
	first, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(source.ID))
	if err != nil {
		t.Fatal(err)
	}
	startRefetch1356(t, h, source.ID)
	if again, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(source.ID)); err != nil || !again.Replayed || again.TaskID != first.TaskID {
		t.Fatalf("retry = %+v err=%v, want %s", again, err, first.TaskID)
	}
}
