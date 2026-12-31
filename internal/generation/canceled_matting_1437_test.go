package generation

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1437: the self-hosted background removal declares that it costs nothing, so
// stopping a submitted one names no possible charge. The declaration changes no
// amount and does not mark the service as billing in credits. A Task frozen
// before the declaration keeps the cautious text.
func TestCanceledMattingNamesNoCharge1437(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("matting/default/background-removal")
	if !ok {
		t.Fatal("background removal is missing")
	}
	stopped := Aggregate{Task: Task{Offering: offering}, CurrentAttempt: &Attempt{State: AttemptRunning, Ordinal: 1}}
	if got := (&Module{}).canceledReason(context.Background(), stopped); got != FailureReasonCanceledByUser {
		t.Fatalf("shipped: %q", got)
	}
	if offering.CreditsMetered || offering.QuotedCredits() != 0 || offering.MaximumEstimatedCredits() != 0 || offering.EstimateTotalCredits(nil) != 0 {
		t.Fatalf("the declaration changed the price: %+v", offering.Cost)
	}
	stopped.Task.Offering.Cost = nil
	if got := (&Module{}).canceledReason(context.Background(), stopped); got != FailureReasonCanceledByUserMayCharge {
		t.Fatalf("frozen without a declared cost: %q", got)
	}
}
