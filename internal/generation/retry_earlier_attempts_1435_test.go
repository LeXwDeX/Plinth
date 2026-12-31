package generation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/taskretry"
)

// failedRetry1435 pays for the failed Task again and lets that attempt fail too.
func failedRetry1435(t *testing.T, h *harness, store *switchableStore, failed generation.TaskID) generation.TaskID {
	t.Helper()
	result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(failed))
	if err != nil || result.TaskID == "" || result.Replayed {
		t.Fatalf("retry of %s = %+v, %v", failed, result, err)
	}
	store.setFailing(true)
	defer store.setFailing(false)
	id := generation.TaskID(result.TaskID)
	if task := runToTerminal(t, h, "owner-a", id, 30); task.State != generation.TaskFailed {
		t.Fatalf("the retry ended %s", task.State)
	}
	return id
}

// The retry of a failed retry looks at every attempt before it: a free refetch
// of the first one that runs or delivered refuses the payment, one that failed
// or was canceled does not.
func TestARetryLooksAtTheFreeRefetchOfEveryEarlierAttempt1435(t *testing.T) {
	t.Parallel()
	for _, attempts := range []int{1, 2} {
		for _, end := range []string{"delivered", "canceled"} {
			t.Run(map[int]string{1: "second attempt", 2: "third attempt"}[attempts]+"/"+end, func(t *testing.T) {
				ctx := context.Background()
				h, store, _ := newCompletionHarness(t)
				_, first := chargedConversion(t, h, store, "")
				last := first.ID
				for range attempts {
					last = failedRetry1435(t, h, store, last)
				}
				if outlook := outlookOf(t, h, last); outlook.Retry != generation.RetryAllowed || outlook.SourceTaskID != last || outlook.RefetchSourceTaskID != "" {
					t.Fatalf("outlook = %+v", outlook)
				}
				running := startRefetch1356(t, h, first.ID)
				if outlook := outlookOf(t, h, last); outlook.Retry != generation.RetryRefetching || outlook.RefetchTaskID != running || outlook.SourceTaskID != last {
					t.Fatalf("outlook while the first attempt is fetched = %+v", outlook)
				}
				refetchingRefusal1356(t, h, last, taskretry.ErrRefetching)
				if end == "canceled" {
					if _, err := h.module.Cancel(ctx, "owner-a", running); err != nil {
						t.Fatal(err)
					}
					paid := meteredTasks(t, h)
					if result, err := retryService(t, h).Retry(ctx, retryPrincipal, string(last)); err != nil || result.TaskID == "" || result.Replayed {
						t.Fatalf("retry = %+v, %v", result, err)
					}
					if after := meteredTasks(t, h); after != paid+1 {
						t.Fatalf("%d paid tasks, want %d", after, paid+1)
					}
					return
				}
				if task := runToTerminal(t, h, "owner-a", running, 30); task.State != generation.TaskSucceeded {
					t.Fatalf("refetch = %s", task.State)
				}
				if outlook := outlookOf(t, h, last); outlook.Retry != generation.RetryDelivered || outlook.ResultTaskID != running || outlook.RefetchTaskID != "" {
					t.Fatalf("outlook after the delivery = %+v", outlook)
				}
				refusedRetry(t, h, last)
				// The deleted first attempt still answers through its refetch.
				if err := h.module.Delete(ctx, generation.DeleteCommand{Scope: generation.OwnTasks("owner-a"), ActorID: "owner-a", TaskID: first.ID,
					ExpectedCapability: first.Capability, Policy: generation.TaskDeletionPolicy{LocalRecordPolicy: "tombstone", UpstreamPolicy: "when-supported",
						UpstreamFailurePolicy: "abort", GeneratedAssetPolicy: "retain", AuditEventType: "task.deleted"}}); err != nil {
					t.Fatal(err)
				}
				refusedRetry(t, h, last)
			})
		}
	}
}

// A retry that waited for the person is refused at its confirmation, and one
// already past every check by the transaction that would create the paid Task.
func TestAnEarlierAttemptsRefetchRefusesAPaidRetryUnderWay1435(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, late := range map[string]bool{"before the confirmation": false, "after the last check": true} {
		t.Run(name, func(t *testing.T) {
			h, store, _ := newCompletionHarness(t)
			_, first := chargedConversion(t, h, store, "")
			second := failedRetry1435(t, h, store, first.ID)
			kernel := &lateKernel1430{Module: h.module}
			service := retryServiceOn1430(t, h, kernel, false)
			asked, err := service.Retry(ctx, retryPrincipal, string(second))
			if err != nil || asked.Waiting == nil {
				t.Fatalf("retry = %+v, %v", asked, err)
			}
			grants := executiongrant.Service{Grants: h.repository, Prepared: h.repository}
			if _, err := grants.Decide(ctx, retryPrincipal, asked.Waiting.RequestID, executiongrant.Approve); err != nil {
				t.Fatal(err)
			}
			paid := meteredTasks(t, h)
			key := asked.Waiting.IdempotencyKey
			if err := service.CheckSubmit(ctx, "owner-a", first.SessionID, key); err != nil {
				t.Fatalf("check before any refetch = %v", err)
			}
			var running generation.TaskID
			start := func() { running = startRefetch1356(t, h, first.ID) }
			if late {
				kernel.before = start
				_, err = kernel.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner-a", SessionID: first.SessionID,
					PreparedInputID: generation.PreparedInputID(asked.Waiting.PreparedInputID), IdempotencyKey: key,
					OperationID: "task:" + asked.Waiting.PreparedInputID, AuthorizationRef: asked.Waiting.RequestID})
				if !errors.Is(err, generation.ErrResultRefetched) {
					t.Fatalf("submit = %v", err)
				}
				err = service.RefetchRefusal(ctx, "owner-a", first.SessionID, key, err)
			} else {
				start()
				err = service.CheckSubmit(ctx, "owner-a", first.SessionID, key)
			}
			if !errors.Is(err, taskretry.ErrRefetching) {
				t.Fatalf("refusal = %v", err)
			}
			runToTerminal(t, h, "owner-a", running, 30)
			if err := service.CheckSubmit(ctx, "owner-a", first.SessionID, key); !errors.Is(err, taskretry.ErrNotRetryable) {
				t.Fatalf("check after the delivery = %v", err)
			}
			if after := meteredTasks(t, h); after != paid {
				t.Fatalf("%d paid tasks, want %d", after, paid)
			}
		})
	}
}

// A retry whose provider finished nothing has no result of its own, while the
// first attempt's can still be fetched: its card offers that one, and the paid
// retry stays one click.
func TestAFailedRetryOffersTheFirstAttemptsResult1435(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, first := chargedConversion(t, h, store, "")
	second := failedRetry1435(t, h, store, first.ID)
	execute1348(t, h, `UPDATE generation_attempts SET last_observation_phase='FAILED' WHERE task_id=?`, second)
	task, err := h.module.Get(context.Background(), "owner-a", second)
	if err != nil || task.RetryOutlook == nil {
		t.Fatalf("task = %+v, %v", task.RetryOutlook, err)
	}
	outlook, charged := task.RetryOutlook, outlookOf(t, h, first.ID).ChargedAmount
	if !outlook.Refetchable || outlook.RefetchSourceTaskID != first.ID || outlook.SourceTaskID != second || outlook.Retry != generation.RetryAllowed ||
		charged == nil || outlook.ChargedAmount == nil || *outlook.ChargedAmount != *charged {
		t.Fatalf("outlook = %+v", outlook)
	}
	if result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(second)); err != nil || result.TaskID == "" || result.Replayed {
		t.Fatalf("retry = %+v, %v", result, err)
	}
}
