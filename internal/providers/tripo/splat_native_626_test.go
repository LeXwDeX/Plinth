package tripo_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #626: a Splat task frozen before the Offering was priced natively keeps its
// legacy snapshot (estimated credits 30, no native price, no NativeQuote) and
// runs the same wire to a completed claim: nothing in the adapter reads a price.
func TestSplatTaskFrozenBeforeNativePricingStillRuns626(t *testing.T) {
	// The fixture supplies the frozen request and the image bytes; the adapter runs against the Tripo v3 fake.
	f := newSplatFixture(t)
	upstream := newTripoFakeRecorder(t)
	f.adapter = upstream.adapter(t, f.input)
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
	uploads, creates := upstream.sent("/generation/image-to-splat")
	if err != nil || accepted.Job == nil || uploads != 1 || len(creates) != 1 {
		t.Fatalf("accepted = %+v %v uploads=%d creates=%v", accepted, err, uploads, creates)
	}
	if token, _ := creates[0]["input"].(string); !strings.HasPrefix(token, "file_") || creates[0]["model_seed"] != float64(42) || len(creates[0]) != 2 {
		t.Fatalf("create body = %#v", creates[0])
	}
	completed, err := f.observe(t, accepted)
	for i := 0; i < 8 && err == nil && completed.Phase != generation.UpstreamCompleted; i++ { // the fake answers queued and running first
		completed, err = f.observe(t, accepted)
	}
	if err != nil || completed.Phase != generation.UpstreamCompleted || len(completed.Artifacts) != 1 {
		t.Fatalf("completion = %+v %v", completed, err)
	}
}
