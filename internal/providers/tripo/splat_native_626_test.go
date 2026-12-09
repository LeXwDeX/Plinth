package tripo_test

import (
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #626: a Splat task frozen before the Offering was priced natively keeps its
// legacy snapshot (estimated credits 30, no native price, no NativeQuote) and
// runs the same wire to a completed claim: nothing in the adapter reads a price.
func TestSplatTaskFrozenBeforeNativePricingStillRuns626(t *testing.T) {
	f := newSplatFixture(t)
	if f.request.Offering.NativePricing == nil {
		t.Fatal("the default Offering must be natively priced")
	}
	f.request.Offering.NativePricing = nil
	f.request.Offering.EstimatedCredits = 30
	f.request.Offering.Revision = "2026-10-17.1"
	prepared, err := f.adapter.Start(generation.WithDispatchCheckpointer(t.Context(), &recordingCheckpointer{}), f.request)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := f.resume(t, prepared.Opaque, &recordingCheckpointer{})
	if err != nil || accepted.Job == nil || !reflect.DeepEqual(f.body.Load(), map[string]any{"input": "splat-file-token", "model_seed": float64(42)}) {
		t.Fatalf("accepted = %+v %v body=%v", accepted, err, f.body.Load())
	}
	completed, err := f.observe(t, accepted)
	if err != nil || completed.Phase != generation.UpstreamCompleted || len(completed.Artifacts) != 1 {
		t.Fatalf("completion = %+v %v", completed, err)
	}
}
