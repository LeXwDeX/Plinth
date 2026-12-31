package modeldelivery

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1432: a conversion plan the person ended gives its formats back, and the row
// says so when its earlier run may have been charged.
func TestAnEndedPlanGivesItsFormatsBack1432(t *testing.T) {
	for reason, charge := range map[string]Charge{processing.ReasonEnded: "", processing.ReasonEndedUnverified: ChargePossible} {
		f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected}, generation.RefetchEligibility{})
		if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
			t.Fatal(err)
		}
		for id, plan := range f.store.plans {
			plan.State, plan.Failure = processing.Failed, reason
			plan.Steps[0].State, plan.Steps[0].Failure = processing.Failed, reason
			f.store.plans[id] = plan
		}
		coverage := f.coverage1337(t)
		if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusObtainable || fbx.LastRun == nil || fbx.LastRun.Charge != charge {
			t.Fatalf("%s: fbx = %#v, last run = %#v", reason, fbx, fbx.LastRun)
		}
		if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
			t.Fatalf("%s: convert again = %v", reason, err)
		}
		if len(f.store.plans) != 2 {
			t.Fatalf("%s: %d plans, want a new one beside the ended one", reason, len(f.store.plans))
		}
	}
}
