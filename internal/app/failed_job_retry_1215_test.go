package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// publicFailedTaskBudget is the number in the Catalog that says how often a
// public Task sends its failed job again.
var publicFailedTaskBudget = regexp.MustCompile(`("failed_task_retry": \{\s*"statuses": \["failed"\],\s*"max_retries": )\d+`)

// resendOnceCatalog writes the default Catalog with that number set to one: the
// default is zero (#1215), and this is how an operator turns the resend on.
func resendOnceCatalog(t *testing.T) string {
	t.Helper()
	document := catalog.DefaultDocument()
	if found := len(publicFailedTaskBudget.FindAll(document, -1)); found != 1 {
		t.Fatalf("the default Catalog declares %d failed_task_retry budgets, want 1", found)
	}
	file := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(file, publicFailedTaskBudget.ReplaceAll(document, []byte("${1}1")), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// #1215: with a budget of one, on a fake stack where every Tripo task fails its
// first time with 1001, the job is sent again once inside the approved Task, its
// GLB export a second time inside the Attempt, and the Task succeeds. A
// production plan holds the price once throughout and spends it once.
func TestFailedTripoJobSucceedsOnTheResendAndSpendsItsBudgetOnce(t *testing.T) {
	t.Parallel()
	const jobs, exports = "/generation/text-to-model", "/models/convert"
	h, _, log, _ := fakeStackHarnessWithCatalog(t, resendOnceCatalog(t), func(origin string) map[string]string {
		return map[string]string{"tripo_base_url": origin + "/tripo/v3", "tripo_api_key": fakeUpstreamKeyPrefix + "task-failed-once-1215"}
	}, jobs, exports)
	ctx, now := context.Background(), time.Now().UTC()
	plan, err := h.repository.CreateProductionBudget(ctx, budget.ProductionBudget{ID: "pb-1215", OwnerID: "owner-acme", SessionID: "acme-session",
		Plan: budget.Plan{Title: "plan", Steps: []budget.PlanStep{
			{Capability: string(generation.TextTo3D), Purpose: "chair", Estimate: budget.Legacy(7)},
			{Capability: string(generation.Rigging), Purpose: "rig", Estimate: budget.Legacy(7)},
		}}, Limits: []budget.Amount{budget.Legacy(20)}, State: budget.StatePending, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.repository.DecideProductionBudget(ctx, "owner-acme", plan.ID, "human", true, now); err != nil {
		t.Fatal(err)
	}
	prepared, err := h.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-acme", SessionID: "acme-session",
		Capability: generation.TextTo3D, OfferingID: "tripo/tripo-v3.1-full/text-to-3d",
		Input:            json.RawMessage(`{"prompt":"a carved oak chair","authorize_extra_credits":true,"output_formats":["GLTF"]}`),
		ParameterReasons: map[string]string{"output_formats": "one export is enough"}, ParameterSources: map[string]string{"output_formats": "agent"}})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := h.repository.PreparePendingWithBudget(ctx, executiongrant.Identity{OwnerID: "owner-acme", SessionID: "acme-session",
		OfferingID: string(prepared.OfferingID), OfferingRevision: prepared.OfferingRevision, PreparedInputID: string(prepared.ID),
		PreparedInputHash: prepared.InputHash, IdempotencyKey: "key-1215", OperationID: "op-1215"}, executiongrant.HumanBrowser, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.repository.ApproveExecutionGrantWithBudget(ctx, "owner-acme", grant.RequestID, plan.ID,
		executiongrant.BudgetActorPrefix+plan.ID, budget.Legacy(7)); err != nil {
		t.Fatal(err)
	}
	accepted, err := h.module.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner-acme", SessionID: "acme-session",
		PreparedInputID: prepared.ID, IdempotencyKey: "key-1215", OperationID: "op-1215", AuthorizationRef: grant.RequestID})
	if err != nil {
		t.Fatal(err)
	}
	spends := func(when string, spent, reserved int64) {
		t.Helper()
		if _, err := h.repository.SettleBudgetReservations(ctx, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		summary, found, err := h.repository.ProductionBudgetSummary(ctx, "owner-acme", "acme-session")
		unit, ok := summary.Unit(budget.LegacyUnit)
		if err != nil || !found || !ok || unit.Spent != spent*1000000 || unit.Reserved != reserved*1000000 {
			t.Fatalf("%s: budget = %+v err = %v, want spent %d reserved %d", when, unit, err, spent, reserved)
		}
	}
	spends("submitted", 0, 7)
	var task generation.Task
	resent := false
	for range 80 {
		h.reconcile(t)
		if task, err = h.module.Get(ctx, "owner-acme", accepted.TaskID); err != nil {
			t.Fatal(err)
		}
		if task.SystemRetry != nil && !resent {
			resent = true
			spends("sent again", 0, 7)
		}
		if task.State.Terminal() {
			break
		}
	}
	if task.State != generation.TaskSucceeded || !resent || task.SystemRetry.Attempt != 2 || len(task.Assets) == 0 {
		t.Fatalf("state = %s failure = %+v retry = %+v assets = %d", task.State, task.Failure, task.SystemRetry, len(task.Assets))
	}
	if len(log.bodies(jobs)) != 2 || len(log.bodies(exports)) != 2 {
		t.Fatalf("jobs = %d exports = %d, want 2 of each", len(log.bodies(jobs)), len(log.bodies(exports)))
	}
	spends("succeeded", 7, 0)
}
