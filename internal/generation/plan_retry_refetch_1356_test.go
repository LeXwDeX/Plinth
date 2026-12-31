package generation_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

type planCatalog1356 struct{ *catalog.Catalog }

func (planCatalog1356) OfferingAvailable(generation.OfferingID) bool { return true }

// With the real kernel: a plan's failed step can be fetched again for free, and
// the plan's paid retry waits for that, whatever its failure class.
func TestPlanRetryWaitsForTheKernelsRefetch1356(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"failed", "canceled", "delivered"} {
		t.Run(end, func(t *testing.T) {
			ctx := context.Background()
			h, store, _ := newCompletionHarness(t)
			model, step := chargedConversion(t, h, store, "processing:plan-1348:0:0")
			// A final delivery failure has no retry_outlook, but the plan offers its retry.
			execute1348(t, h, `UPDATE generation_tasks SET failure_json=json_set(failure_json,'$.retryable',json('false')) WHERE id=?`, step.ID)
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			offering, _ := product.Get("meshy/processing/convert")
			quote, err := offering.DefaultNativeQuote([]byte(`{}`)) // a plan stores the price it was made at (#1358)
			if err != nil {
				t.Fatal(err)
			}
			var asset generation.AssetID
			for _, candidate := range model.Assets {
				if candidate.Role == "model" {
					asset = candidate.ID
					break
				}
			}
			now := time.Now().UTC()
			plan := processing.Plan{ID: "plan-1348", OwnerID: "owner-a", SessionID: step.SessionID, SourceTaskID: model.ID, SourceAssetID: asset,
				State: processing.Failed, Failure: processing.ReasonTaskFailed, RequestHash: "plan-1348", Version: 1, CreatedAt: now, UpdatedAt: now,
				Steps: []processing.Step{{Capability: offering.Capability, OfferingID: offering.ID, Input: []byte(`{}`), Revision: offering.Revision, NativeQuote: quote,
					State: processing.Failed, Failure: processing.ReasonTaskFailed, Retryable: true, TaskID: step.ID}}}
			if err := h.repository.CreateProcessingPlan(ctx, plan); err != nil {
				t.Fatal(err)
			}
			plans, err := processing.New(h.repository, planCatalog1356{product}, h.module, nil)
			if err != nil {
				t.Fatal(err)
			}
			retry := func() error {
				_, err := plans.Retry(ctx, processing.RetryCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: 1, ExpectedOfferingRevision: offering.Revision})
				return err
			}
			retryable := func() bool {
				shown, err := plans.Get(ctx, "owner-a", plan.ID)
				if err != nil {
					t.Fatal(err)
				}
				return shown.Steps[0].Retryable
			}
			if !retryable() {
				t.Fatal("the failed step is not retryable")
			}
			running := startRefetch1356(t, h, step.ID)
			if err := retry(); retryable() || !errors.Is(err, processing.ErrRetryRefetching) {
				t.Fatalf("retry while the refetch runs = %v", err)
			}
			switch end {
			case "canceled":
				if _, err := h.module.Cancel(ctx, "owner-a", running); err != nil {
					t.Fatal(err)
				}
			default:
				store.setFailing(end == "failed")
				runToTerminal(t, h, "owner-a", running, 30)
				store.setFailing(false)
			}
			if end == "delivered" {
				if err := retry(); retryable() || !errors.Is(err, processing.ErrRetryDelivered) {
					t.Fatalf("retry after the delivery = %v", err)
				}
				return
			}
			if !retryable() {
				t.Fatal("the retry did not come back")
			}
			if err := retry(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Deleting the failed Task does not end its refetch: a retry that was already
// approved still waits for it, and is not paid once the result came for free.
func TestAnApprovedPlanRetryIsHeldAfterItsFailedTaskWasDeleted1356(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for _, end := range []string{"failed", "deleted", "delivered"} {
		t.Run(end, func(t *testing.T) {
			ctx := context.Background()
			h, store, _ := newCompletionHarness(t)
			model, failed := chargedConversion(t, h, store, "processing:plan-1348:0:0")
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			offering, _ := product.Get("meshy/processing/convert")
			quote, err := offering.DefaultNativeQuote([]byte(`{}`)) // a plan stores the price it was made at (#1358)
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
			gateway := &countedGateway1356{Module: h.module}
			plans, err := processing.New(h.repository, planCatalog1356{product}, gateway, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := plans.Retry(ctx, processing.RetryCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: 1, ExpectedOfferingRevision: offering.Revision}); err != nil {
				t.Fatal(err)
			}
			running := startRefetch1356(t, h, failed.ID)
			tombstoneTask(t, h, failed.ID)
			// The deleted Task is still not found by every public read, and by another owner.
			if _, err := h.module.RefetchEligibility(ctx, "owner-a", failed.ID); !generation.IsCode(err, generation.ErrNotFound) {
				t.Fatalf("public read of the deleted Task = %v", err)
			}
			if _, err := h.module.AttemptRefetch(ctx, "owner-b", failed.ID); !generation.IsCode(err, generation.ErrNotFound) {
				t.Fatalf("another owner's read = %v", err)
			}
			// advance runs the plan once, after any wait it was given.
			advance := func() processing.Plan {
				t.Helper()
				execute1348(t, h, `UPDATE processing_plans SET steps_json=json_remove(steps_json,'$[0].queued_until') WHERE id=?`, plan.ID)
				before, err := h.repository.GetProcessingPlan(ctx, "owner-a", plan.ID)
				if err != nil {
					t.Fatal(err)
				}
				running, stop := context.WithCancel(ctx)
				done := make(chan error, 1)
				go func() { done <- plans.Run(running) }()
				stored := before
				for deadline := time.Now().Add(10 * time.Second); err == nil && stored.Version == before.Version && time.Now().Before(deadline); {
					time.Sleep(5 * time.Millisecond)
					stored, err = h.repository.GetProcessingPlan(ctx, "owner-a", plan.ID)
				}
				stop()
				if runErr := <-done; err != nil || runErr != nil || stored.Version == before.Version {
					t.Fatalf("the plan was not advanced: %+v, %v, %v", stored, err, runErr)
				}
				return stored
			}
			if held := advance(); held.State != processing.Pending || held.Steps[0].QueuedUntil == nil || gateway.prepared != 0 {
				t.Fatalf("while the refetch runs = %+v, %d prepared", held, gateway.prepared)
			}
			store.setFailing(end == "failed")
			runToTerminal(t, h, "owner-a", running, 30)
			store.setFailing(false)
			if end == "deleted" {
				tombstoneTask(t, h, running)
			}
			after := advance()
			if end != "delivered" {
				if gateway.prepared != 1 {
					t.Fatalf("the retry did not go on: %+v", after)
				}
				return
			}
			shown, err := plans.Get(ctx, "owner-a", plan.ID)
			if err != nil || after.State != processing.Failed || shown.State != processing.Failed || shown.Failure != processing.ReasonRetryDelivered ||
				shown.Steps[0].Retryable || gateway.prepared != 0 {
				t.Fatalf("after the delivery = %+v, shown %+v, %d prepared, %v", after, shown, gateway.prepared, err)
			}
			if _, err := plans.Retry(ctx, processing.RetryCommand{OwnerID: "owner-a", PlanID: plan.ID, ExpectedPlanVersion: after.Version, ExpectedOfferingRevision: offering.Revision}); !errors.Is(err, processing.ErrRetryDelivered) {
				t.Fatalf("retry after the delivery = %v", err)
			}
		})
	}
}

// countedGateway1356 counts the frozen inputs: nothing is submitted without one.
type countedGateway1356 struct {
	*generation.Module
	prepared int
}

func (g *countedGateway1356) PrepareInput(ctx context.Context, command generation.PrepareInputCommand) (generation.PreparedInput, error) {
	g.prepared++
	return g.Module.PrepareInput(ctx, command)
}
