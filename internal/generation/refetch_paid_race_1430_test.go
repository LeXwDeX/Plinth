package generation_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/taskretry"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// lateKernel1430 is the real kernel with something happening after every check
// of the caller and before its paid submission.
type lateKernel1430 struct {
	*generation.Module
	before func()
}

func (k *lateKernel1430) SubmitPrepared(ctx context.Context, command generation.SubmitPreparedCommand) (generation.Accepted, error) {
	if before := k.before; before != nil {
		k.before = nil
		before()
	}
	return k.Module.SubmitPrepared(ctx, command)
}

// paidEntry1430 is one way a person pays for a failed Task again, brought to the
// point where only the submission is left.
type paidEntry1430 struct {
	*harness
	store  *switchableStore
	kernel *lateKernel1430
	failed generation.TaskID
	// submit asks for the paid Task and reports a refusal; running and delivered
	// are the refusals the entry names.
	submit             func(t *testing.T) error
	running, delivered error
}

func retryEntry1430(t *testing.T) *paidEntry1430 {
	h, store, _ := newCompletionHarness(t)
	_, failed := chargedConversion(t, h, store, "")
	kernel := &lateKernel1430{Module: h.module}
	service := retryServiceOn1430(t, h, kernel, true)
	return &paidEntry1430{harness: h, store: store, kernel: kernel, failed: failed.ID,
		running: taskretry.ErrRefetching, delivered: taskretry.ErrNotRetryable,
		submit: func(*testing.T) error {
			_, err := service.Retry(context.Background(), retryPrincipal, string(failed.ID))
			return err
		}}
}

func retryServiceOn1430(t *testing.T, h *harness, kernel taskretry.Kernel, approves bool) *taskretry.Service {
	t.Helper()
	var grants taskretry.Grants = executiongrant.Service{Grants: h.repository, Prepared: h.repository}
	if approves {
		grants = approvingGrants{executiongrant.Service{Grants: h.repository, Prepared: h.repository}}
	}
	service, err := taskretry.New(taskretry.Config{Kernel: kernel, Grants: grants, Origins: h.repository,
		OperationID: func(id generation.PreparedInputID) string { return "task:" + string(id) }})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

// confirmEntry1430 is a retry that waited for the person: the page submits it
// through the ordinary Task route, which only has the frozen input and its key.
func confirmEntry1430(t *testing.T) *paidEntry1430 {
	ctx := context.Background()
	h, store, _ := newCompletionHarness(t)
	_, failed := chargedConversion(t, h, store, "")
	kernel := &lateKernel1430{Module: h.module}
	service := retryServiceOn1430(t, h, kernel, false)
	asked, err := service.Retry(ctx, retryPrincipal, string(failed.ID))
	if err != nil || asked.Waiting == nil {
		t.Fatalf("retry = %+v, %v", asked, err)
	}
	waiting := asked.Waiting
	grants := executiongrant.Service{Grants: h.repository, Prepared: h.repository}
	if _, err := grants.Decide(ctx, retryPrincipal, waiting.RequestID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	return &paidEntry1430{harness: h, store: store, kernel: kernel, failed: failed.ID,
		running: taskretry.ErrRefetching, delivered: taskretry.ErrNotRetryable,
		submit: func(*testing.T) error {
			if err := service.CheckSubmit(ctx, "owner-a", failed.SessionID, waiting.IdempotencyKey); err != nil {
				return err
			}
			_, err := kernel.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner-a", SessionID: failed.SessionID,
				PreparedInputID: generation.PreparedInputID(waiting.PreparedInputID), IdempotencyKey: waiting.IdempotencyKey,
				OperationID: "task:" + waiting.PreparedInputID, AuthorizationRef: waiting.RequestID})
			return service.RefetchRefusal(ctx, "owner-a", failed.SessionID, waiting.IdempotencyKey, err)
		}}
}

var (
	errPlanWaits1430     = errors.New("the plan step stays queued")
	errPlanDelivered1430 = errors.New("the plan step is its failed attempt again")
)

// planEntry1430 is the approved retry of a processing plan's step.
func planEntry1430(t *testing.T) *paidEntry1430 {
	ctx := context.Background()
	h, store, _ := newCompletionHarness(t)
	model, failed := chargedConversion(t, h, store, "processing:plan-1348:0:0")
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, _ := product.Get("meshy/processing/convert")
	quote, err := offering.DefaultNativeQuote([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	plan := processing.Plan{ID: "plan-1348", OwnerID: "owner-a", SessionID: failed.SessionID, SourceTaskID: model.ID,
		State: processing.Failed, Failure: processing.ReasonTaskFailed, RequestHash: "plan-1348", Version: 1, CreatedAt: now, UpdatedAt: now,
		Steps: []processing.Step{{Capability: offering.Capability, OfferingID: offering.ID, Input: []byte(`{}`), Revision: offering.Revision, NativeQuote: quote,
			State: processing.Failed, Failure: processing.ReasonTaskFailed, Retryable: true, TaskID: failed.ID}}}
	for _, asset := range model.Assets {
		if asset.Role == "model" {
			plan.SourceAssetID = asset.ID
			break
		}
	}
	if err := h.repository.CreateProcessingPlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	kernel := &lateKernel1430{Module: h.module}
	plans, err := processing.New(h.repository, planCatalog1356{product}, kernel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plans.Retry(ctx, processing.RetryCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: 1, ExpectedOfferingRevision: offering.Revision}); err != nil {
		t.Fatal(err)
	}
	stored := func() processing.Plan {
		t.Helper()
		plan, err := h.repository.GetProcessingPlan(ctx, "owner-a", "plan-1348")
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	// advance runs the background worker until it wrote what it did to the step.
	advance := func(done func(processing.Plan) bool) processing.Plan {
		t.Helper()
		execute1348(t, h, `UPDATE processing_plans SET steps_json=json_remove(steps_json,'$[0].queued_until') WHERE id=?`, plan.ID)
		running, stop := context.WithCancel(ctx)
		ended := make(chan error, 1)
		go func() { ended <- plans.Run(running) }()
		current := stored()
		for deadline := time.Now().Add(10 * time.Second); !done(current) && time.Now().Before(deadline); current = stored() {
			time.Sleep(5 * time.Millisecond)
		}
		stop()
		if err := <-ended; err != nil || !done(current) {
			t.Fatalf("the plan was not advanced: %+v, %v", current, err)
		}
		return current
	}
	waiting := advance(func(plan processing.Plan) bool { return plan.Failure == processing.ReasonConsentRequired })
	step := waiting.Steps[0]
	grants := executiongrant.Service{Grants: h.repository, Prepared: h.repository}
	grant, err := grants.Prepare(ctx, executiongrant.PrepareCommand{Principal: retryPrincipal, SessionID: plan.SessionID,
		OfferingID: string(step.OfferingID), OfferingRevision: step.Revision, PreparedInputID: string(step.PreparedInputID),
		PreparedInputHash: step.PreparedInputHash, IdempotencyKey: step.IdempotencyKey, OperationID: step.OperationID, PlanStepID: step.PlanStepID})
	if err != nil {
		t.Fatal(err)
	}
	if grant, err = grants.Decide(ctx, retryPrincipal, grant.RequestID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	if _, err := plans.Resume(ctx, processing.ResumeCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: waiting.Version,
		ExpectedOfferingRevision: offering.Revision, AuthorizationRef: grant.RequestID}); err != nil {
		t.Fatal(err)
	}
	return &paidEntry1430{harness: h, store: store, kernel: kernel, failed: failed.ID, running: errPlanWaits1430, delivered: errPlanDelivered1430,
		submit: func(t *testing.T) error {
			t.Helper()
			after := advance(func(plan processing.Plan) bool {
				return plan.Steps[0].QueuedUntil != nil || plan.Steps[0].TaskID != "" || plan.State == processing.Paused
			})
			switch {
			case after.State == processing.Failed && after.Steps[0].TaskID == failed.ID:
				return errPlanDelivered1430
			case after.Steps[0].QueuedUntil != nil && after.State == processing.Pending:
				return errPlanWaits1430
			case after.Steps[0].TaskID != "" && after.State == processing.Running:
				return nil
			}
			return fmt.Errorf("plan = %+v", after)
		}}
}

// viewEntry1430 is the approved retry of a three-view's view.
func viewEntry1430(t *testing.T) *paidEntry1430 {
	w := newViewWorld1421(t)
	if err := w.act(threeview.Retry, 0); err != nil {
		t.Fatal(err)
	}
	w.approve(t)
	kernel := &lateKernel1430{Module: w.module}
	w.runtime.Generation = kernel
	return &paidEntry1430{harness: w.harness, store: w.store, kernel: kernel, failed: w.failed,
		running: skillrun.ErrRefetching, delivered: skillrun.ErrRefetched,
		submit: func(*testing.T) error {
			_, _, err := w.runtime.SubmitStep(context.Background(), "owner-a", w.run.ID, "front")
			return err
		}}
}

var paidEntries1430 = map[string]func(*testing.T) *paidEntry1430{
	"task retry": retryEntry1430, "confirmed task retry": confirmEntry1430, "processing plan": planEntry1430, "three-view": viewEntry1430,
}

// The free refetch starts between the last check of a paid retry and its
// submission: the transaction that would create the paid Task refuses it, on
// every way to pay. The approval outlives a refetch that ends without the result.
func TestAPaidRetryIsRefusedByARefetchThatStartedAfterItsCheck1430(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for name, open := range paidEntries1430 {
		for _, end := range []string{"failed", "delivered", "delivered before the submission"} {
			t.Run(name+"/"+end, func(t *testing.T) {
				entry := open(t)
				paid := meteredTasks(t, entry.harness)
				var refetch generation.TaskID
				finish := func() {
					entry.store.setFailing(end == "failed")
					runToTerminal(t, entry.harness, "owner-a", refetch, 60)
					entry.store.setFailing(false)
				}
				want := entry.running
				entry.kernel.before = func() {
					refetch = startRefetch1356(t, entry.harness, entry.failed)
					if end == "delivered before the submission" {
						finish()
						want = entry.delivered
					}
				}
				if err := entry.submit(t); !errors.Is(err, want) || refetch == "" {
					t.Fatalf("submit = %v, want %v, refetch %q", err, want, refetch)
				}
				if after := meteredTasks(t, entry.harness); after != paid {
					t.Fatalf("%d paid tasks, want %d", after, paid)
				}
				if end == "delivered before the submission" {
					return
				}
				finish()
				if end == "delivered" {
					if err := entry.submit(t); !errors.Is(err, entry.delivered) {
						t.Fatalf("submit after the delivery = %v", err)
					}
				} else if err := entry.submit(t); err != nil {
					t.Fatalf("submit after the refetch failed = %v", err)
				}
				if after := meteredTasks(t, entry.harness); after != paid && end == "delivered" || after != paid+1 && end == "failed" {
					t.Fatalf("%d paid tasks after the refetch %s, had %d", after, end, paid)
				}
			})
		}
	}
}

// The paid retry came first: the free refetch still works, and it neither pays
// nor makes anything pay again.
func TestARefetchAfterAPaidRetryPaysNothing1430(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for name, open := range paidEntries1430 {
		t.Run(name, func(t *testing.T) {
			entry := open(t)
			paid := meteredTasks(t, entry.harness)
			if err := entry.submit(t); err != nil {
				t.Fatal(err)
			}
			refetch := startRefetch1356(t, entry.harness, entry.failed)
			if task := runToTerminal(t, entry.harness, "owner-a", refetch, 60); task.State != generation.TaskSucceeded {
				t.Fatalf("refetch = %s %+v", task.State, task.Failure)
			}
			if name != "processing plan" { // asking again answers with the Task there is, or refuses
				_ = entry.submit(t)
			}
			if after := meteredTasks(t, entry.harness); after != paid+1 {
				t.Fatalf("%d paid tasks, want %d", after, paid+1)
			}
		})
	}
}

// Both at the same moment: whichever wins, a paid Task is never created once the
// refetch exists.
func TestAPaidRetryAndARefetchAtTheSameMoment1430(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for name, open := range paidEntries1430 {
		if name == "processing plan" {
			continue // its submission runs in the background worker; the order is forced above
		}
		t.Run(name, func(t *testing.T) {
			for range 4 {
				entry := open(t)
				paid := meteredTasks(t, entry.harness)
				var refetchErr, payErr error
				var both sync.WaitGroup
				both.Add(2)
				start := make(chan struct{})
				go func() {
					defer both.Done()
					<-start
					_, refetchErr = entry.module.RefetchUpstreamResult(context.Background(), "owner-a", entry.failed, generation.RefetchByOwner)
				}()
				go func() {
					defer both.Done()
					<-start
					payErr = entry.submit(t)
				}()
				close(start)
				both.Wait()
				if refetchErr != nil {
					t.Fatalf("refetch = %v", refetchErr)
				}
				after := meteredTasks(t, entry.harness)
				if payErr != nil && (after != paid || !errors.Is(payErr, entry.running)) || payErr == nil && after != paid+1 {
					t.Fatalf("submit = %v, %d paid tasks, had %d", payErr, after, paid)
				}
				if payErr == nil && !paidFirst1430(t, entry.harness, entry.failed) {
					t.Fatal("the paid task was created after the refetch")
				}
			}
		})
	}
}

// paidFirst1430 reads the order in which SQLite inserted the last two Tasks.
func paidFirst1430(t *testing.T, h *harness, source generation.TaskID) bool {
	t.Helper()
	database, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var refetch, last int64
	if err := database.QueryRow(`SELECT (SELECT t.rowid FROM generation_tasks t JOIN generation_upstream_refetches b ON b.task_id=t.id WHERE b.source_task_id=?),
		(SELECT max(rowid) FROM generation_tasks)`, source).Scan(&refetch, &last); err != nil {
		t.Fatal(err)
	}
	return refetch == last
}
