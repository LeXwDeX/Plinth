package processing

import (
	"fmt"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1443: an input that is stale every time it is submitted is prepared again a
// few times in a row, then the step waits for the person; their continue starts
// the count over.
func TestAStepIsNotPreparedAgainForGood1443(t *testing.T) {
	service, gateway, _, plan := policyPlanFixture(t, "remesh", "budget")
	gateway.stale = map[generation.PreparedInputID]bool{}
	for id := 1; id <= 50; id++ {
		gateway.stale[generation.PreparedInputID(fmt.Sprintf("prepared-%d", id))] = true
	}
	for round := 1; round <= 2; round++ {
		var got Plan
		for tick := 0; tick < 10; tick++ {
			got = advanced(t, service, plan.ID)
		}
		if want := round * (maxRefreezes + 1); got.State != Paused || got.Failure != ReasonPrepareUnavailable || !got.Steps[0].Resumable || len(gateway.prepared) != want {
			t.Fatalf("round %d: plan = %+v, prepared %d times, want %d", round, got, len(gateway.prepared), want)
		}
		if _, err := resumeNow(t, service, frozenAt(got), ""); err != nil {
			t.Fatal(err)
		}
	}
	gateway.stale = nil
	if got := advanced(t, service, plan.ID); len(gateway.commands) != 1 || got.Steps[0].TaskID == "" || got.Steps[0].Refreezes != 0 {
		t.Fatalf("plan = %+v, commands = %+v", got, gateway.commands)
	}
}
