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
				return f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", nil)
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

// A four-view request that left its continuation mode stops at the right view
// (#665); a free refetch that holds that view is the reason it gives.
func TestDroppedRightViewSaysItsRefetchHoldsIt1421(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	modes := &switchModes{mode: "auto"}
	f.runtime.Grants.Modes = modes
	task := f.startFrontByPolicy(t)
	for _, want := range []string{"left", "back"} {
		f.finish(t, task, "asset-1421-"+want)
		result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, task, "turn-a", nil)
		if err != nil || result.TaskID == "" || result.View != want {
			t.Fatalf("continue = %+v err=%v, want %s submitted", result, err, want)
		}
		task = result.TaskID
	}
	f.finish(t, task, "asset-1421-done")
	right := f.startByPerson(t, "right")
	if _, err := f.repo.db.Exec(`UPDATE generation_tasks SET state='FAILED' WHERE id=?`, right); err != nil {
		t.Fatal(err)
	}
	f.gateway.refetches = map[generation.TaskID]generation.RefetchEligibility{
		generation.TaskID(right): {Eligible: true, RefetchTaskID: "refetch", RefetchState: generation.TaskRunning}}
	modes.mode = "manual"
	result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, task, "turn-a", []string{"right"})
	if err != nil || !result.Paused || result.View != "right" || result.Reason != threeview.ReasonViewRefetchHeld {
		t.Fatalf("result = %+v err=%v, want the right view held by its refetch", result, err)
	}
}
