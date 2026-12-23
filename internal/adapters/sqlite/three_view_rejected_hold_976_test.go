package sqlite

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #976: a view the consistency check rejected is redrawn by the continuation,
// but when the session would not approve the redraw by itself (#905) the view
// waits for the person's click. It must wait as the rejected view it is, with
// the refused picture and the reasons on its card, not as a blank new attempt.

// rejectBackByGuard finishes the front and left views, finishes the back view
// with a picture the check rejects, and returns the continuation's stop at it
// while the #294 guard holds every Agent redraw.
func (f *continuationFixture) rejectBackByGuard(t *testing.T, held *bool) (backTask string, result threeview.ContinuationResult) {
	t.Helper()
	ctx := context.Background()
	frontTask := f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-976")
	left, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || left.TaskID == "" {
		t.Fatalf("left submit: %+v err=%v", left, err)
	}
	f.finish(t, left.TaskID, "asset-left-976")
	back, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, left.TaskID, "turn-a", false)
	if err != nil || back.TaskID == "" {
		t.Fatalf("back submit: %+v err=%v", back, err)
	}
	backTask = back.TaskID
	f.finish(t, backTask, "asset-back-976")
	f.assets.bad["asset-back-976"] = continuationPicture(t, 64, 64, 28, 20, 8)
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		if *held {
			return "task-charged-unstored", nil
		}
		return "", nil
	}
	result, err = f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", false)
	if err != nil {
		t.Fatal(err)
	}
	return backTask, result
}

// The redraw is foreseen before the step is restarted: the rejected view stays
// the rejected attempt, shows its picture and why, and one click on its card
// redraws it as the next attempt.
func TestRejectedViewHeldForThePersonKeepsItsPictureAndReasons(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	backTask, result := f.rejectBackByGuard(t, &held)
	if !result.Paused || result.Reason != threeview.ReasonViewRejectedContinue || result.View != "back" ||
		result.TaskID != "" || result.Retried {
		t.Fatalf("continuation = %+v, want the rejected back view held for the person", result)
	}
	if result.FailedReasons == "" {
		t.Fatal("the continuation result does not carry why the view was rejected")
	}
	grants, prepares, submits := f.grantCount(t), f.gateway.prepares, f.gateway.submits
	if back := f.step(t, "back"); back.Attempt != 0 || back.Review != skillrun.Rejected || string(back.TaskID) != backTask {
		t.Fatalf("back = %+v, want the rejected attempt left as it was", back)
	}
	for name, group := range map[string]threeview.Group{"result": result.Group, "listing": f.group(t)} {
		slot := slotOf(group, "back")
		if slot.Status != threeview.Rejected || !slot.Retryable || slot.Attempt != 0 || slot.TaskID != backTask ||
			slot.OutputAssetID != "asset-back-976" || slot.ReviewReasons == "" {
			t.Fatalf("%s slot = %+v, want the rejected picture, its reasons and a retry", name, slot)
		}
	}
	// A replay stops at the same place and asks for nothing.
	again, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", false)
	if err != nil || again.Reason != threeview.ReasonViewRejectedContinue || again.View != "back" ||
		f.grantCount(t) != grants || f.gateway.prepares != prepares || f.gateway.submits != submits {
		t.Fatalf("replay = %+v err=%v", again, err)
	}

	// One click on the card's retry redraws this view, as the next attempt.
	group, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "back", threeview.Retry, 0)
	if err != nil {
		t.Fatal(err)
	}
	slot := slotOf(group, "back")
	if slot.Attempt != 1 || slot.TaskID == "" || slot.TaskID == backTask || slot.Status == threeview.Rejected ||
		f.gateway.submits != submits+1 {
		t.Fatalf("back after the click = %+v submits %d->%d, want the redraw as attempt 1", slot, submits, f.gateway.submits)
	}
}

// The person's retry is not held by the #294 guard, so the card still says what
// the redraw repeats (#905), as it did when the continuation restarted the view
// and left it for 「继续生成」; it does even when no other view is left to start.
func TestRejectedViewHeldForThePersonKeepsTheRechargeHint(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	f.rejectBackByGuard(t, &held)
	// The optional right view is started by the person, so the rejected back
	// view is the only one left for the person's click.
	if _, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "right", threeview.Start, 0); err != nil {
		t.Fatal(err)
	}
	groups, err := f.views.List(ctx, "owner-a", "session-a")
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}
	if right := slotOf(groups[0], "right"); right.Status == threeview.NotStarted || right.Startable {
		t.Fatalf("right = %+v, want it started", right)
	}
	if !groups[0].RechargeHint {
		t.Fatal("the group does not carry the #294 hint for the person's retry of the rejected view")
	}
	held = false
	if groups, err = f.views.List(ctx, "owner-a", "session-a"); err != nil || groups[0].RechargeHint {
		t.Fatalf("hint with the guard cleared = %v err=%v", groups[0].RechargeHint, err)
	}
}

// Without the hold the continuation still redraws the rejected view by itself.
func TestRejectedViewIsStillRedrawnWhenTheSessionWouldApproveIt(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := false
	_, result := f.rejectBackByGuard(t, &held)
	if result.Paused || !result.Retried || result.Attempt != 1 || result.TaskID == "" || result.View != "back" {
		t.Fatalf("continuation = %+v, want the back view redrawn as attempt 1", result)
	}
	if back := f.step(t, "back"); back.Attempt != 1 || string(back.TaskID) != result.TaskID {
		t.Fatalf("back = %+v", back)
	}
}
