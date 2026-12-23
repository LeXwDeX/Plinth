package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #978: what the reviews of #905 and #976 left over.

// A person's click on the card and the continuation's own start of the same
// view are serialized by the view's guard (item 1). The continuation is in the
// middle of freezing the left view's input when the person clicks the same view:
// the click waits for the continuation instead of racing it, and then finds the
// view started.
func TestContinuationHoldsTheViewsGuardWhileAPersonClicksTheSameView(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	frontTask := f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-978")
	submits := f.gateway.submits

	finished := make(chan error, 1)
	early := false
	f.gateway.onPrepare = func() {
		go func() {
			_, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
			finished <- err
		}()
		select {
		case err := <-finished:
			early = true
			finished <- err
		case <-time.After(300 * time.Millisecond):
		}
	}
	result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || result.Paused || result.View != "left" || result.TaskID == "" {
		t.Fatalf("continuation = %+v err=%v, want the left view submitted", result, err)
	}
	if early {
		t.Fatal("the person's click on the same view ran while the continuation was half way through it")
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("the click after the continuation = %v, want the started view and no error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the person's click never returned")
	}
	if f.gateway.submits != submits+1 {
		t.Fatalf("submissions = %d, want the left view submitted once (%d)", f.gateway.submits, submits+1)
	}
}

// The other way round: the person's click holds the view (it is freezing the
// input) and the continuation arrives. It waits for the guard and then reads the
// step again instead of acting on what it saw before: the click at the approval
// window left a pending approval on the card, which is what the continuation
// reports (not that the view started on its own).
func TestContinuationReadsTheViewAgainAfterAPersonsClickFinished(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	frontTask := f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-978")
	f.runtime.Grants.Policy = f.runtime.Grants.Policy.WithCheckpoints(map[string]int{"auto": 100})
	f.runtime.Grants.SessionPaidSteps = func(context.Context, string, string) (int, error) { return 100, nil }
	submits := f.gateway.submits

	entered, release := make(chan struct{}), make(chan struct{})
	f.gateway.onPrepare = func() {
		close(entered)
		<-release
	}
	clicked := make(chan error, 1)
	go func() {
		_, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
		clicked <- err
	}()
	<-entered
	type outcome struct {
		result threeview.ContinuationResult
		err    error
	}
	continued := make(chan outcome, 1)
	go func() {
		result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
		continued <- outcome{result, err}
	}()
	time.Sleep(200 * time.Millisecond)
	close(release)

	if err := <-clicked; err != nil {
		t.Fatalf("the click = %v", err)
	}
	got := <-continued
	if got.err != nil || !got.result.Paused || got.result.Reason != threeview.ReasonViewAwaitingApproval ||
		got.result.View != "left" || got.result.TaskID != "" {
		t.Fatalf("continuation = %+v err=%v, want it stopped at the person's pending approval", got.result, got.err)
	}
	if f.gateway.submits != submits {
		t.Fatalf("submissions = %d, want none: the window holds the click for an approval", f.gateway.submits)
	}
	grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", f.step(t, "left").GrantRequestID)
	if err != nil || grant.Source != executiongrant.HumanBrowser || grant.Status != executiongrant.Pending {
		t.Fatalf("left grant = %+v err=%v, want the person's pending approval and no second grant", grant, err)
	}
}

// snapshotFailures makes the read of one frozen input fail (item 8b).
type snapshotFailures struct {
	executiongrant.PreparedReader
	failures map[string]error
	all      error
}

func (s snapshotFailures) GetExecutionPreparedSnapshot(ctx context.Context, owner, id string) (executiongrant.PreparedSnapshot, error) {
	if s.all != nil {
		return executiongrant.PreparedSnapshot{}, s.all
	}
	if err, failing := s.failures[id]; failing {
		return executiongrant.PreparedSnapshot{}, err
	}
	return s.PreparedReader.GetExecutionPreparedSnapshot(ctx, owner, id)
}

// A prediction that fails for a reason that says nothing about the redraw (a
// busy database) does not send the continuation down the restart path: the
// restart would empty the rejected view (its picture and reasons) and the view
// could then be held by the very rule the prediction failed to read. The error
// is returned and the rejected attempt is untouched; a replay decides again.
func TestRejectedViewIsNotRestartedWhenItsPredictionFailsForAnotherReason(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	backTask, result := f.rejectBackByGuard(t, &held)
	if result.Reason != threeview.ReasonViewRejectedContinue {
		t.Fatalf("not held: %+v", result)
	}
	held = false
	prepares, submits := f.gateway.prepares, f.gateway.submits
	busy := errors.New("database is locked")
	reader := f.runtime.Grants.Prepared
	f.runtime.Grants.Prepared = snapshotFailures{PreparedReader: reader, all: busy}
	_, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", false)
	if !errors.Is(err, busy) {
		t.Fatalf("continuation err = %v, want the prediction's own error", err)
	}
	if back := f.step(t, "back"); back.Attempt != 0 || back.Review != skillrun.Rejected || string(back.TaskID) != backTask ||
		f.gateway.prepares != prepares || f.gateway.submits != submits {
		t.Fatalf("back = %+v prepares %d->%d submits %d->%d, want the rejected attempt left alone",
			back, prepares, f.gateway.prepares, submits, f.gateway.submits)
	}
	// Once the read works again the same call redraws the view.
	f.runtime.Grants.Prepared = reader
	again, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", false)
	if err != nil || !again.Retried || again.Attempt != 1 || again.TaskID == "" {
		t.Fatalf("replay = %+v err=%v, want the back view redrawn as attempt 1", again, err)
	}
}

// A rejected attempt whose frozen input cannot be read as a snapshot (the row is
// gone or no longer matches) is the one case that still falls through to the
// restart: there is nothing to foresee from, and the restart's own submission
// decides as before #976.
func TestRejectedViewWithoutAReadableFrozenInputIsStillRedrawn(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	backTask, result := f.rejectBackByGuard(t, &held)
	if result.Reason != threeview.ReasonViewRejectedContinue {
		t.Fatalf("not held: %+v", result)
	}
	held = false
	rejected := string(f.step(t, "back").PreparedInputID)
	f.runtime.Grants.Prepared = snapshotFailures{PreparedReader: f.runtime.Grants.Prepared,
		failures: map[string]error{rejected: executiongrant.ErrConflict}}
	again, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, backTask, "turn-a", false)
	if err != nil || !again.Retried || again.Attempt != 1 || again.TaskID == "" {
		t.Fatalf("continuation = %+v err=%v, want the back view redrawn as attempt 1", again, err)
	}
}

// The Agent's receipt for a rejected view held for the person carries why the
// check refused it (item 8a), so the Agent can tell the person.
func TestAgentToolReportsWhyARejectedViewIsHeldForThePerson(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	f.toolSchema = func(schema *catalog.ChatThreeViewSchema) {
		schema.Messages.AgentPausedStarted = "started-not-failed {run} {view} {reason}"
		schema.Continuation.Reasons["view_rejected_continue"] = "held-for-retry ({reasons})"
	}
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	ctx := context.Background()
	observe := func(chat.ToolObservation) error { return nil }
	for index, asset := range []string{"asset-t-front", "asset-t-left", "asset-t-back"} {
		result, err := executor.Execute(ctx, command, observe)
		if err != nil || !result.AwaitTask || result.TaskID == "" {
			t.Fatalf("view %d: %+v err=%v", index, result, err)
		}
		command.BoundTaskID = result.TaskID
		f.finish(t, command.BoundTaskID, asset)
	}
	f.assets.bad["asset-t-back"] = continuationPicture(t, 64, 64, 28, 20, 8)
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		return "task-charged-unstored", nil
	}
	result, err := executor.Execute(ctx, command, observe)
	if err != nil || result.AwaitTask || result.TaskID != "" || result.Failed ||
		!strings.HasPrefix(result.AgentContent, "started-not-failed") ||
		!strings.Contains(result.AgentContent, "held-for-retry (") ||
		!strings.Contains(result.AgentContent, "subject_size_delta") {
		t.Fatalf("held rejected view: %+v err=%v", result, err)
	}
}

// The grant a continuation leaves pending after its prediction said "approved"
// (item 2) has a reason of its own: the Agent's approval lapses with the turn,
// so the view then reads refused with a retry, which the words must not hide. A
// person's pending approval (the approval window) keeps the plain reason.
func TestPendingGrantOfTheFallbackHasItsOwnReason(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	frontTask := f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-978")
	calls := 0
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		calls++
		if calls == 1 {
			return "", nil
		}
		return "task-charged-unstored", nil
	}
	result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || !result.Paused || result.Reason != threeview.ReasonViewApprovalMayLapse || result.View != "left" {
		t.Fatalf("continuation = %+v err=%v, want the lapsing-approval reason", result, err)
	}
	// A replay of the same turn finds the same pending grant and says the same.
	again, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || again.Reason != threeview.ReasonViewApprovalMayLapse || again.View != "left" {
		t.Fatalf("replay = %+v err=%v", again, err)
	}
}

// A held view left unfrozen for long can be stale when the person comes back
// (item 3): the kernel refuses the submission for good, and the one click that
// found it stale freezes a fresh input and starts the view, instead of ending in
// a refused view that needs a second click. The refused attempt was never
// charged: it has no Task, and its approval is denied.
func TestClickOnAStaleHeldViewRefreezesAndStartsInOneStep(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	_, _ = f.holdLeftByGuard(t, &held)
	held = false
	f.gateway.refuseOnce = generation.ErrNotSubmitted
	prepares, submits := f.gateway.prepares, f.gateway.submits
	group, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil {
		t.Fatalf("the click = %v, want the view started in one step", err)
	}
	left := slotOf(group, "left")
	if left.TaskID == "" || left.Attempt != 1 || left.Status == threeview.Denied {
		t.Fatalf("left after the click = %+v, want a Task on a fresh attempt", left)
	}
	if f.gateway.submits != submits+2 || f.gateway.prepares != prepares+1 {
		t.Fatalf("submits %d->%d prepares %d->%d, want one refused and one accepted submission, one fresh freeze",
			submits, f.gateway.submits, prepares, f.gateway.prepares)
	}
	var refused int
	if err := f.repo.db.QueryRow(`SELECT count(*) FROM execution_grants WHERE session_id='session-a' AND status='denied'`).
		Scan(&refused); err != nil || refused != 1 {
		t.Fatalf("denied grants = %d err=%v, want the stale attempt's one", refused, err)
	}
	var tasks int
	if err := f.repo.db.QueryRow(`SELECT count(*) FROM generation_tasks WHERE session_id='session-a'`).Scan(&tasks); err != nil || tasks != 2 {
		t.Fatalf("tasks = %d err=%v, want the front and one left Task", tasks, err)
	}
}

// A refusal that does not go away is not retried over and over: the click
// refreezes once and then reports the error.
func TestClickOnAViewTheKernelKeepsRefusingRefreezesOnlyOnce(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	_, _ = f.holdLeftByGuard(t, &held)
	held = false
	f.gateway.refuse = generation.ErrNotSubmitted
	prepares, submits := f.gateway.prepares, f.gateway.submits
	if _, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0); err == nil {
		t.Fatal("a refused view was reported as started")
	}
	if f.gateway.submits != submits+2 || f.gateway.prepares != prepares+1 {
		t.Fatalf("submits %d->%d prepares %d->%d, want exactly one refreeze", submits, f.gateway.submits, prepares, f.gateway.prepares)
	}
}

// The card's reminder (item 4) covers every view a person's click would spend
// on: also the retry of a view whose attempt was canceled or failed, which the
// person's retry is not held by the #294 guard for either.
func TestRechargeHintCoversTheRetryOfACanceledView(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	frontTask := f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-978")
	var tasks []string
	for _, key := range []string{"left", "back", "right"} {
		group, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, key, threeview.Start, 0)
		if err != nil || slotOf(group, key).TaskID == "" {
			t.Fatalf("start %s = %+v err=%v", key, slotOf(group, key), err)
		}
		tasks = append(tasks, slotOf(group, key).TaskID)
	}
	if _, err := f.repo.db.Exec(`UPDATE generation_tasks SET state='CANCELED' WHERE id=?`, tasks[0]); err != nil {
		t.Fatal(err)
	}
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		return "task-charged-unstored", nil
	}
	groups, err := f.views.List(ctx, "owner-a", "session-a")
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}
	left := slotOf(groups[0], "left")
	if left.Status != threeview.Canceled || !left.Retryable || slotOf(groups[0], "back").Startable {
		t.Fatalf("slots = %+v, want only the canceled left view to act on", groups[0].Slots)
	}
	if !groups[0].RechargeHint {
		t.Fatal("the group carries no #294 hint for the person's retry of the canceled view")
	}
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) { return "", nil }
	if groups, err = f.views.List(ctx, "owner-a", "session-a"); err != nil || groups[0].RechargeHint {
		t.Fatalf("hint with the guard cleared = %v err=%v", groups[0].RechargeHint, err)
	}
}
