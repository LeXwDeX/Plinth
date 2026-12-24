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
				Steps: []processing.Step{{Capability: offering.Capability, OfferingID: offering.ID, Input: []byte(`{}`), Revision: offering.Revision,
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
