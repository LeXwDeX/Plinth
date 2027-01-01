package generation_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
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
		OfferingID: "meshy/meshy-7.5/text-to-3d", Input: []byte(`{"prompt":"refetch retry source"}`),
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

func outlookOf(t *testing.T, h *harness, id generation.TaskID) generation.RetryOutlook {
	t.Helper()
	ctx := context.Background()
	full, err := h.module.Get(ctx, "owner-a", id)
	if err != nil || full.RetryOutlook == nil {
		t.Fatalf("task = %#v %v", full.RetryOutlook, err)
	}
	summary, err := h.module.GetSummaryScoped(ctx, generation.OwnTasks("owner-a"), id)
	if err != nil || !reflect.DeepEqual(summary.RetryOutlook, full.RetryOutlook) {
		t.Fatalf("summary = %+v %v, want %+v", summary.RetryOutlook, err, full.RetryOutlook)
	}
	page, err := h.module.List(ctx, generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	// The list's own projection holds neither the price nor the whole input.
	listed := slices.IndexFunc(page.Tasks, func(task generation.Task) bool { return task.ID == id })
	if listed < 0 || !reflect.DeepEqual(page.Tasks[listed].RetryOutlook, full.RetryOutlook) {
		t.Fatalf("listed = %+v, want %+v", page.Tasks, full.RetryOutlook)
	}
	// The free refetch and the amount are those the source's own recovery view gives.
	if view, err := h.module.RefetchEligibility(ctx, "owner-a", full.RetryOutlook.SourceTaskID); err == nil &&
		(view.Eligible != full.RetryOutlook.Refetchable || full.RetryOutlook.ChargedAmount != nil && *view.ChargedAmount != *full.RetryOutlook.ChargedAmount) {
		t.Fatalf("recovery view = %+v, outlook = %+v", view, full.RetryOutlook)
	}
	return *full.RetryOutlook
}

func execute1348(t *testing.T, h *harness, statement string, args ...any) {
	t.Helper()
	database, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if result, err := database.Exec(statement, args...); err != nil {
		t.Fatal(err)
	} else if changed, _ := result.RowsAffected(); changed == 0 {
		t.Fatalf("nothing changed: %s", statement)
	}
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
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "processing:plan-1348:0:0")
	refetch := refetchOnce(t, h, store, source.ID, true)

	outlook := outlookOf(t, h, refetch.ID)
	if outlook.Retry != generation.RetryPlanStep || outlook.SourceTaskID != source.ID || !outlook.Refetchable ||
		outlook.PlanID != "plan-1348" || !outlook.Conversion || outlook.ChargedAmount == nil {
		t.Fatalf("outlook = %+v", outlook)
	}
	refusedRetry(t, h, source.ID)
	refusedRetry(t, h, refetch.ID)
	// Deleting the source does not turn its step into a standalone Task.
	tombstoneTask(t, h, source.ID)
	if outlook := outlookOf(t, h, refetch.ID); outlook.Retry != generation.RetryPlanStep || outlook.Refetchable ||
		outlook.PlanID != "plan-1348" || !outlook.Conversion {
		t.Fatalf("outlook after the source was deleted = %+v", outlook)
	}
	refusedRetry(t, h, refetch.ID)
}

// A refetch of a standalone Task is retried as that Task: one paid Task for the
// failure, whichever of its cards is used and however often.
func TestRetryOfARefetchIsTheRetryOfItsStandaloneSource1348(t *testing.T) {
	t.Parallel()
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
			if deleted {
				tombstoneTask(t, h, source.ID)
			}
			outlook := outlookOf(t, h, first.ID)
			if outlook.Retry != generation.RetryAllowed || !outlook.ChargesAgain || outlook.Refetchable == deleted ||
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
	t.Parallel()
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
				if outlook.Retry != generation.RetryDelivered || outlook.ResultTaskID != delivered.ID || outlook.Refetchable {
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
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	model, source := chargedConversion(t, h, store, "processing:plan-1348:0:0")
	refetch := refetchOnce(t, h, store, source.ID, true)
	retried := submitWithPlanGrant(t, h, "owner-a", generation.FormatConversion, "meshy/processing/convert", convertInput(model),
		"plan-1348", "0:1", "processing:plan-1348:0:1")
	if task := runToTerminal(t, h, "owner-a", retried, 30); task.State != generation.TaskSucceeded {
		t.Fatalf("plan retry = %s", task.State)
	}
	if outlook := outlookOf(t, h, refetch.ID); outlook.Retry != generation.RetryPlanStep || outlook.Refetchable {
		t.Fatalf("outlook = %+v", outlook)
	}
	refusedRetry(t, h, refetch.ID)
}

// The failed plan step's own card is judged like its refetch's: the plan owns
// the retry, so the card never offers one that the retry route refuses.
func TestFailedPlanStepIsJudgedOnItsOwnCard1348(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		key        string
		planID     string
		conversion bool
	}{
		"processing plan":          {key: "processing:plan-1348:0:0", planID: "plan-1348", conversion: true},
		"a later step of a plan":   {key: "processing:plan-1348:1:0", planID: "plan-1348"},
		"a view of the three-view": {key: "skill_submit_1348"},
	} {
		t.Run(name, func(t *testing.T) {
			h, store, _ := newCompletionHarness(t)
			_, step := chargedConversion(t, h, store, tc.key)
			outlook := outlookOf(t, h, step.ID)
			if outlook.Retry != generation.RetryPlanStep || outlook.SourceTaskID != step.ID || !outlook.Refetchable ||
				outlook.PlanID != tc.planID || outlook.Conversion != tc.conversion || outlook.ChargedAmount == nil {
				t.Fatalf("outlook = %+v", outlook)
			}
			refusedRetry(t, h, step.ID)
			// Without proof of a charge the step still belongs to its flow.
			execute1348(t, h, `UPDATE generation_attempts SET last_observation_phase='RUNNING' WHERE task_id=?`, step.ID)
			if outlook := outlookOf(t, h, step.ID); outlook.Retry != generation.RetryPlanStep || outlook.Refetchable || outlook.ChargedAmount != nil {
				t.Fatalf("outlook of an uncharged step = %+v", outlook)
			}
			// An unknown outcome is not the person's to retry anywhere.
			execute1348(t, h, `UPDATE generation_tasks SET failure_json=json_set(failure_json,'$.ambiguous',json('true')) WHERE id=?`, step.ID)
			if task, err := h.module.Get(context.Background(), "owner-a", step.ID); err != nil || task.RetryOutlook != nil {
				t.Fatalf("ambiguous step = %+v %v", task.RetryOutlook, err)
			}
			refusedRetry(t, h, step.ID)
		})
	}
}

// A standalone Task is judged on its own card only when a charge is proven;
// every other ordinary failure is published as before.
func TestChargedStandaloneFailureIsJudgedOnItsOwnCard1348(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, task := chargedConversion(t, h, store, "")
	outlook := outlookOf(t, h, task.ID)
	if outlook.Retry != generation.RetryAllowed || outlook.SourceTaskID != task.ID || !outlook.ChargesAgain || !outlook.Refetchable ||
		outlook.ChargedAmount == nil || outlook.PlanID != "" {
		t.Fatalf("outlook = %+v", outlook)
	}
	read := func() *generation.RetryOutlook {
		t.Helper()
		got, err := h.module.Get(context.Background(), "owner-a", task.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.RetryOutlook
	}
	set := func(failure string) {
		execute1348(t, h, `UPDATE generation_tasks SET failure_json=? WHERE id=?`, failure, task.ID)
	}
	// The provider finished nothing: no charge is proven.
	execute1348(t, h, `UPDATE generation_attempts SET last_observation_phase='RUNNING' WHERE task_id=?`, task.ID)
	if got := read(); got != nil {
		t.Fatalf("uncharged failure = %+v", got)
	}
	// The provider reports a charge for the failed job (#1329). Its amount is not recorded, so none is named.
	set(`{"class":"upstream_unavailable","retryable":false,"detail":"x","charged":true}`)
	if got := read(); got == nil || got.Retry != generation.RetryAllowed || !got.ChargesAgain || got.Refetchable ||
		got.ChargedAmount != nil || got.ChargedCredits != 0 {
		t.Fatalf("reported charge = %+v", got)
	}
	execute1348(t, h, `UPDATE generation_attempts SET last_observation_phase='COMPLETED' WHERE task_id=?`, task.ID)
	for _, failure := range []string{
		`{"class":"submission_unknown","retryable":false,"ambiguous":true,"detail":"x"}`,
		`{"class":"integrity_failure","retryable":false,"detail":"x"}`,
	} {
		set(failure)
		if got := read(); got != nil {
			t.Fatalf("%s = %+v", failure, got)
		}
	}
}

// A free step proves no charge, however far its provider came.
func TestFreeStandaloneFailureKeepsItsCard1348(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, task := chargedConversion(t, h, store, "")
	execute1348(t, h, `UPDATE generation_tasks SET offering_json=json_set(offering_json,'$.credits_metered',json('false')) WHERE id=?`, task.ID)
	if got, err := h.module.Get(context.Background(), "owner-a", task.ID); err != nil || got.RetryOutlook != nil {
		t.Fatalf("outlook = %+v %v", got.RetryOutlook, err)
	}
}

// An earlier release retried a failed refetch under the refetch's own key. The
// source's own card, and its other refetches, find that retry again.
func TestRetryFindsAnEarlierReleasesRetryOfARefetch1348(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	model, source := chargedConversion(t, h, store, "")
	first := refetchOnce(t, h, store, source.ID, true)
	second := refetchOnce(t, h, store, source.ID, true)
	earlier := submitWithPlanGrant(t, h, "owner-a", generation.FormatConversion, "meshy/processing/convert", convertInput(model),
		"task:earlier", "", taskretry.IdempotencyKey(first.ID))
	before := meteredTasks(t, h)
	for _, id := range []generation.TaskID{source.ID, second.ID, first.ID} {
		result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(id))
		if err != nil || result.TaskID != string(earlier) || !result.Replayed {
			t.Fatalf("retry of %s = %+v err=%v, want %s", id, result, err, earlier)
		}
	}
	if after := meteredTasks(t, h); after != before {
		t.Fatalf("%d more paid tasks", after-before)
	}
}

// deletingRepository deletes a Task after the list was read and before its
// outlook is judged.
type deletingRepository struct {
	*sqlite.Repository
	remove func()
}

func (r *deletingRepository) SessionUpstreamRefetches(ctx context.Context, owner generation.OwnerID, session string) ([]generation.UpstreamRefetch, error) {
	if remove := r.remove; remove != nil {
		r.remove = nil
		remove()
	}
	return r.Repository.SessionUpstreamRefetches(ctx, owner, session)
}

// A Task deleted while the list is read does not fail the whole list, nor does
// a refetch deleted together with its source; that one is given no retry.
func TestListSurvivesADeletionWhileJudgingARetry1348(t *testing.T) {
	t.Parallel()
	for name, refetched := range map[string]bool{"standalone": false, "refetch and its source": true} {
		t.Run(name, func(t *testing.T) {
			h, store, _ := newCompletionHarness(t)
			_, task := chargedConversion(t, h, store, "")
			deleted, listed := []generation.TaskID{task.ID}, 2
			if refetched {
				deleted, listed = append(deleted, refetchOnce(t, h, store, task.ID, true).ID), 3
			}
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			repository := &deletingRepository{Repository: h.repository, remove: func() {
				for _, id := range deleted {
					tombstoneTask(t, h, id)
				}
			}}
			module, err := generation.New(generation.Dependencies{
				Repository: repository, Catalog: product, Providers: providers.NewRegistry(), Assets: h.assets,
				Inputs: h.inputs, Cache: h.cache, Clock: h.clock, SchemaVersion: "retry-outlook", Conversions: generation.NoConversions,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = module.Close() })
			page, err := module.List(context.Background(), generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 100})
			if err != nil || len(page.Tasks) != listed || repository.remove != nil {
				t.Fatalf("list = %d tasks, err=%v", len(page.Tasks), err)
			}
			for _, listed := range page.Tasks {
				if refetched && listed.ID == deleted[1] && (listed.RetryOutlook == nil || listed.RetryOutlook.Retry != "") {
					t.Fatalf("deleted refetch = %+v", listed.RetryOutlook)
				}
			}
		})
	}
}

// Past the provider's retention nothing is left to fetch for free, whether the
// provider named the deadline or it is counted from when the job finished; the
// paid retry stays.
func TestRetryOutlookClosesTheRefetchPastRetention1348(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, task := chargedConversion(t, h, store, "")
	if outlook := outlookOf(t, h, task.ID); !outlook.Refetchable {
		t.Fatalf("outlook = %+v", outlook)
	}
	execute1348(t, h, `UPDATE generation_artifact_claims SET expires_at=? WHERE attempt_id=(SELECT current_attempt_id FROM generation_tasks WHERE id=?)`,
		h.clock.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), task.ID)
	if outlook := outlookOf(t, h, task.ID); outlook.Refetchable || outlook.Retry != generation.RetryAllowed || outlook.ChargedAmount == nil {
		t.Fatalf("outlook past the named deadline = %+v", outlook)
	}
	execute1348(t, h, `UPDATE generation_artifact_claims SET expires_at=NULL WHERE attempt_id=(SELECT current_attempt_id FROM generation_tasks WHERE id=?)`, task.ID)
	if outlook := outlookOf(t, h, task.ID); !outlook.Refetchable {
		t.Fatalf("outlook without a named deadline = %+v", outlook)
	}
	h.clock.Advance(100 * time.Hour)
	if outlook := outlookOf(t, h, task.ID); outlook.Refetchable || outlook.Retry != generation.RetryAllowed {
		t.Fatalf("outlook past the retention = %+v", outlook)
	}
}

// A paid retry that failed as well is retried on its own: a new Task, not the
// failed one again, while the first failure's cards keep answering with it.
func TestAFailedRetryIsRetriedOnItsOwn1348(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, source := chargedConversion(t, h, store, "")
	refetch := refetchOnce(t, h, store, source.ID, true)
	retry := func(id generation.TaskID, failing bool) (generation.TaskID, bool) {
		t.Helper()
		store.setFailing(failing)
		defer store.setFailing(false)
		result, err := retryService(t, h).Retry(context.Background(), retryPrincipal, string(id))
		if err != nil {
			t.Fatal(err)
		}
		runToTerminal(t, h, "owner-a", generation.TaskID(result.TaskID), 30)
		return generation.TaskID(result.TaskID), result.Replayed
	}
	second, _ := retry(refetch.ID, true)
	if outlook := outlookOf(t, h, second); outlook.SourceTaskID != second || outlook.Retry != generation.RetryAllowed {
		t.Fatalf("outlook of the failed retry = %+v", outlook)
	}
	third, replayed := retry(second, false)
	if replayed || third == second || third == source.ID {
		t.Fatalf("retry of %s = %s replayed=%v", second, third, replayed)
	}
	for _, id := range []generation.TaskID{source.ID, refetch.ID} {
		if again, replayed := retry(id, false); again != second || !replayed {
			t.Fatalf("retry of %s = %s replayed=%v, want %s", id, again, replayed, second)
		}
	}
}

// countingReads counts the Tasks read one by one.
type countingReads struct {
	*sqlite.Repository
	single int
}

func (r *countingReads) Get(ctx context.Context, owner generation.OwnerID, id generation.TaskID) (generation.Task, error) {
	r.single++
	return r.Repository.Get(ctx, owner, id)
}

func (r *countingReads) Load(ctx context.Context, id generation.TaskID) (generation.Aggregate, error) {
	r.single++
	return r.Repository.Load(ctx, id)
}

// The list judges its failures together, not by reads of every one, and one
// historical row that cannot be read does not take the others' list away.
func TestListJudgesItsFailuresTogether1348(t *testing.T) {
	t.Parallel()
	h, store, _ := newCompletionHarness(t)
	_, broken := chargedConversion(t, h, store, "")
	_, source := chargedConversion(t, h, store, "")
	refetch := refetchOnce(t, h, store, source.ID, true)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	repository := &countingReads{Repository: h.repository}
	module, err := generation.New(generation.Dependencies{
		Repository: repository, Catalog: product, Providers: providers.NewRegistry(), Assets: h.assets,
		Inputs: h.inputs, Cache: h.cache, Clock: h.clock, SchemaVersion: "retry-outlook", Conversions: generation.NoConversions,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Close() })
	execute1348(t, h, `UPDATE generation_tasks SET offering_json=json_set(offering_json,'$.adapter_key',1) WHERE id=?`, broken.ID)
	repository.single = 0
	page, err := module.List(context.Background(), generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 100})
	if err != nil || len(page.Tasks) != 5 || repository.single != 0 {
		t.Fatalf("list = %d tasks, %d single reads, err=%v", len(page.Tasks), repository.single, err)
	}
	for _, task := range page.Tasks {
		if judged := task.ID == source.ID || task.ID == refetch.ID; judged != (task.RetryOutlook != nil) {
			t.Fatalf("%s outlook = %+v", task.ID, task.RetryOutlook)
		}
	}
}
