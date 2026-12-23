package generation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/taskretry"
)

// approvingGrants stands for a session that approves the retry at once.
type approvingGrants struct{ executiongrant.Service }

func (g approvingGrants) ApplyPolicy(ctx context.Context, grant executiongrant.Grant) (executiongrant.Grant, error) {
	if grant.Status != executiongrant.Pending {
		return grant, nil
	}
	return g.Decide(ctx, retryPrincipal, grant.RequestID, executiongrant.Approve)
}

var retryPrincipal = executiongrant.Principal{OwnerID: "owner-a", ActorID: "generation-test-human", Source: executiongrant.HumanBrowser}

func retryService(t *testing.T, h *harness) *taskretry.Service {
	t.Helper()
	service, err := taskretry.New(taskretry.Config{
		Kernel:      h.module,
		Grants:      approvingGrants{executiongrant.Service{Grants: h.repository, Prepared: h.repository}},
		Origins:     h.repository,
		OperationID: func(id generation.PreparedInputID) string { return "task:" + string(id) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func convertInput(source generation.Task) []byte {
	return []byte(`{"source_task":"` + string(source.ID) + `"}`)
}

// chargedConversion makes a model and a paid conversion of it that its provider
// finished and the local store refused. planKey empty submits it on its own.
func chargedConversion(t *testing.T, h *harness, store *switchableStore, planKey string) (generation.Task, generation.Task) {
	t.Helper()
	ctx := context.Background()
	accepted, err := h.submitApproved(t, ctx, generation.SubmitCommand{
		OwnerID: "owner-a", Capability: generation.TextTo3D,
		OfferingID: "meshy/meshy-7.1/text-to-3d", Input: []byte(`{"prompt":"refetch retry source"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	model := runToTerminal(t, h, "owner-a", accepted.TaskID, 30)
	store.setFailing(true)
	defer store.setFailing(false)
	var id generation.TaskID
	if planKey != "" {
		id = submitWithPlanGrant(t, h, "owner-a", generation.FormatConversion, "meshy/processing/convert", convertInput(model),
			"plan-1348", "0:0", planKey)
	} else {
		accepted, err := h.submitApproved(t, ctx, generation.SubmitCommand{
			OwnerID: "owner-a", Capability: generation.FormatConversion, OfferingID: "meshy/processing/convert", Input: convertInput(model),
		})
		if err != nil {
			t.Fatal(err)
		}
		id = accepted.TaskID
	}
	failed := runToTerminal(t, h, "owner-a", id, 30)
	if failed.State != generation.TaskFailed {
		t.Fatalf("conversion = %s %#v", failed.State, failed.Failure)
	}
	return model, failed
}

// refetchOnce runs one free refetch of the source; failing keeps the store down.
func refetchOnce(t *testing.T, h *harness, store *switchableStore, source generation.TaskID, failing bool) generation.Task {
	t.Helper()
	store.setFailing(failing)
	defer store.setFailing(false)
	result, err := h.module.RefetchUpstreamResult(context.Background(), "owner-a", source, generation.RefetchByOwner)
	if err != nil {
		t.Fatal(err)
	}
	task := runToTerminal(t, h, "owner-a", result.TaskID, 30)
	want := generation.TaskSucceeded
	if failing {
		want = generation.TaskFailed
	}
	if task.State != want || failing && !generation.UserRetryable(task.Failure) {
		t.Fatalf("refetch = %s %#v", task.State, task.Failure)
	}
	return task
}

// meteredTasks counts the owner's Tasks that bill, that is every Task but the
// free refetches.
func meteredTasks(t *testing.T, h *harness) int {
	t.Helper()
	page, err := h.module.List(context.Background(), generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, task := range page.Tasks {
		full, err := h.module.Get(context.Background(), "owner-a", task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if full.Offering.CreditsMetered {
			count++
		}
	}
	return count
}

func outlookOf(t *testing.T, h *harness, id generation.TaskID) generation.RefetchOutlook {
	t.Helper()
	ctx := context.Background()
	full, err := h.module.Get(ctx, "owner-a", id)
	if err != nil || full.RefetchOutlook == nil {
		t.Fatalf("task = %#v %v", full.RefetchOutlook, err)
	}
	summary, err := h.module.GetSummaryScoped(ctx, generation.OwnTasks("owner-a"), id)
	if err != nil || summary.RefetchOutlook == nil || summary.RefetchOutlook.Retry != full.RefetchOutlook.Retry {
		t.Fatalf("summary = %#v %v", summary.RefetchOutlook, err)
	}
	page, err := h.module.List(ctx, generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range page.Tasks {
		if task.ID == id && (task.RefetchOutlook == nil || task.RefetchOutlook.Retry != full.RefetchOutlook.Retry) {
			t.Fatalf("listed = %#v", task.RefetchOutlook)
		}
	}
	return *full.RefetchOutlook
}

func refusedRetry(t *testing.T, h *harness, id generation.TaskID) {
	t.Helper()
	before := meteredTasks(t, h)
	if result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(id)); !errors.Is(err, taskretry.ErrNotRetryable) {
		t.Fatalf("retry = %+v err=%v", result, err)
	}
	if after := meteredTasks(t, h); after != before {
		t.Fatalf("a refused retry created %d paid tasks", after-before)
	}
}

// A refetch of a plan's step is retried by the plan only, as the step itself:
// its own retry would be a paid Task outside the plan.
func TestRetryOfARefetchFollowsItsPlanStep1348(t *testing.T) {
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "processing:plan-1348:0:0")
	refetch := refetchOnce(t, h, store, source.ID, true)

	outlook := outlookOf(t, h, refetch.ID)
	if outlook.Retry != generation.RefetchRetryPlanStep || outlook.SourceTaskID != source.ID || !outlook.Refetchable ||
		outlook.PlanID != "plan-1348" || !outlook.Conversion || outlook.ChargedAmount == nil {
		t.Fatalf("outlook = %+v", outlook)
	}
	refusedRetry(t, h, source.ID)
	refusedRetry(t, h, refetch.ID)
	// Deleting the source does not turn its step into a standalone Task.
	tombstoneTask(t, h, source.ID)
	if outlook := outlookOf(t, h, refetch.ID); outlook.Retry != generation.RefetchRetryPlanStep || outlook.Refetchable ||
		outlook.PlanID != "plan-1348" || !outlook.Conversion {
		t.Fatalf("outlook after the source was deleted = %+v", outlook)
	}
	refusedRetry(t, h, refetch.ID)
}

// A refetch of a standalone Task is retried as that Task: one paid Task for the
// failure, whichever of its cards is used and however often.
func TestRetryOfARefetchIsTheRetryOfItsStandaloneSource1348(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		name := "source kept"
		if deleted {
			name = "source deleted"
		}
		t.Run(name, func(t *testing.T) {
			h, store, _ := newCompletionHarness(t)
			_, source := chargedConversion(t, h, store, "")
			first := refetchOnce(t, h, store, source.ID, true)
			second := refetchOnce(t, h, store, source.ID, true)
			if source, err := h.module.Get(context.Background(), "owner-a", source.ID); err != nil || source.RefetchOutlook != nil {
				t.Fatalf("an ordinary failure has a refetch outlook: %#v %v", source.RefetchOutlook, err)
			}
			if deleted {
				tombstoneTask(t, h, source.ID)
			}
			outlook := outlookOf(t, h, first.ID)
			if outlook.Retry != generation.RefetchRetryAllowed || !outlook.ChargesAgain || outlook.Refetchable == deleted ||
				outlook.PlanID != "" || (outlook.ChargedAmount == nil) != deleted {
				t.Fatalf("outlook = %+v", outlook)
			}
			service := retryService(t, h)
			before := meteredTasks(t, h)
			retried, err := service.Retry(context.Background(), retryPrincipal, string(first.ID))
			if err != nil || retried.TaskID == "" || retried.Replayed {
				t.Fatalf("retry = %+v err=%v", retried, err)
			}
			again := []generation.TaskID{first.ID, second.ID}
			if !deleted {
				again = append(again, source.ID)
			}
			for _, id := range again {
				if result, err := service.Retry(context.Background(), retryPrincipal, string(id)); err != nil ||
					result.TaskID != retried.TaskID || !result.Replayed {
					t.Fatalf("retry of %s = %+v err=%v, want %s again", id, result, err, retried.TaskID)
				}
			}
			if paid := meteredTasks(t, h) - before; paid != 1 {
				t.Fatalf("paid tasks = %d, want 1", paid)
			}
		})
	}
}

// Once the source's result was delivered there is nothing to pay for again, on
// any card of the failure, and also after the source was deleted.
func TestRetryOfARefetchIsRefusedOnceTheResultWasDelivered1348(t *testing.T) {
	for name, planKey := range map[string]string{"standalone": "", "plan step": "processing:plan-1348:0:0"} {
		t.Run(name, func(t *testing.T) {
			h, store, _ := newCompletionHarness(t)
			_, source := chargedConversion(t, h, store, planKey)
			failed := refetchOnce(t, h, store, source.ID, true)
			delivered := refetchOnce(t, h, store, source.ID, false)
			if completed, err := h.module.Get(context.Background(), "owner-a", source.ID); err != nil || completed.State != generation.TaskSucceeded {
				t.Fatalf("source = %s %v", completed.State, err)
			}
			for range 2 {
				outlook := outlookOf(t, h, failed.ID)
				if outlook.Retry != generation.RefetchRetryDelivered || outlook.ResultTaskID != delivered.ID || outlook.Refetchable {
					t.Fatalf("outlook = %+v", outlook)
				}
				refusedRetry(t, h, failed.ID)
				if _, err := h.module.Get(context.Background(), "owner-a", source.ID); err == nil {
					tombstoneTask(t, h, source.ID)
				}
			}
		})
	}
}

// A retry of the plan that delivered the step completes it: the refetch's card
// still leads to the plan, where the formats are, and pays for nothing.
func TestRetryOfARefetchIsRefusedAfterThePlanDelivered1348(t *testing.T) {
	h, store, _ := newCompletionHarness(t)
	model, source := chargedConversion(t, h, store, "processing:plan-1348:0:0")
	refetch := refetchOnce(t, h, store, source.ID, true)
	retried := submitWithPlanGrant(t, h, "owner-a", generation.FormatConversion, "meshy/processing/convert", convertInput(model),
		"plan-1348", "0:1", "processing:plan-1348:0:1")
	if task := runToTerminal(t, h, "owner-a", retried, 30); task.State != generation.TaskSucceeded {
		t.Fatalf("plan retry = %s", task.State)
	}
	if outlook := outlookOf(t, h, refetch.ID); outlook.Retry != generation.RefetchRetryPlanStep || outlook.Refetchable {
		t.Fatalf("outlook = %+v", outlook)
	}
	refusedRetry(t, h, refetch.ID)
}
