package sqlite

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// The continuation redraws no rejected view while a free refetch holds it, and
// goes on once that ended without a result.
func TestContinuationPaysNothingWhileARefetchHoldsTheView1421(t *testing.T) {
	ctx := context.Background()
	for name, refetch := range map[string]generation.RefetchEligibility{
		"running":   {Eligible: true, RefetchTaskID: "refetch", RefetchState: generation.TaskRunning},
		"delivered": {Reason: generation.RefetchDelivered, RefetchTaskID: "refetch", RefetchState: generation.TaskSucceeded},
	} {
		t.Run(name, func(t *testing.T) {
			f := newContinuationFixtureWithMode(t, false, "auto")
			held := true
			backTask, _ := f.rejectBackByGuard(t, &held)
			held = false
			// The projection reads a delivered refetch's picture: any finished Task does.
			refetch.RefetchTaskID = f.step(t, "front").TaskID
			f.gateway.refetches = map[generation.TaskID]generation.RefetchEligibility{generation.TaskID(backTask): refetch}
			submits := f.gateway.submits
			next := func() (threeview.ContinuationResult, error) {
				return f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", false)
			}
			result, err := next()
			if back := f.step(t, "back"); err != nil || !result.Paused || result.Reason != threeview.ReasonViewRefetchHeld ||
				back.Attempt != 0 || back.Review != skillrun.Rejected || f.gateway.submits != submits {
				t.Fatalf("held = %+v err=%v back=%+v submits %d->%d", result, err, back, submits, f.gateway.submits)
			}
			// The card says so too, instead of a retry the server refuses.
			for where, group := range map[string]threeview.Group{"result": result.Group, "listing": f.group(t)} {
				if slot := slotOf(group, "back"); slot.Status != threeview.Rejected || slot.Retryable || slot.Refetch != name {
					t.Errorf("%s slot = %+v", where, slot)
				}
			}
			// Nor does a stop that comes first (no automatic redraw) name the retry.
			held = true
			if result, err = next(); err != nil || result.Reason != threeview.ReasonViewRefetchHeld {
				t.Errorf("held for the person too = %+v err=%v", result, err)
			}
			held = false
			f.gateway.refetches = nil
			if result, err = next(); err != nil || !result.Retried || result.TaskID == "" {
				t.Fatalf("after the refetch = %+v err=%v", result, err)
			}
		})
	}
}
