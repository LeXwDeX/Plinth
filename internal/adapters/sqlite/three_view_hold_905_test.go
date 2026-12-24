package sqlite

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #905: a view the session would not start by itself is left unstarted (no
// grant) and the person continues it with one click on its card. These tests
// hold the left view with the #294 guard or an unpriced step, which the
// continuation foresees before it asks for any grant.

var cardPerson = executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}

func (f *continuationFixture) grantCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.repo.db.QueryRow(`SELECT count(*) FROM execution_grants WHERE session_id='session-a'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// holdLeft starts and finishes the front view by the policy and returns the
// continuation's stop at the left view, with the #294 guard holding it.
func (f *continuationFixture) holdLeftByGuard(t *testing.T, held *bool) (frontTask string, result threeview.ContinuationResult) {
	t.Helper()
	frontTask = f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-905")
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		if *held {
			return "task-charged-unstored", nil
		}
		return "", nil
	}
	result, err := f.views.ContinueWith(context.Background(), "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil {
		t.Fatal(err)
	}
	return frontTask, result
}

// The continuation leaves the held view unstarted, without a grant, and does so
// again on every replay without preparing or asking for anything new; the
// person's click then starts it once (a repeat is the same Task, no second
// charge) under the policy as a person's own start (HumanBrowser, not an Agent step).
func TestHeldViewIsContinuedByOneClickOnItsCard(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	frontTask, result := f.holdLeftByGuard(t, &held)
	if !result.Paused || result.Reason != threeview.ReasonViewNotStartedContinue || result.View != "left" || result.TaskID != "" {
		t.Fatalf("continuation = %+v, want the left view held unstarted", result)
	}
	grants, prepares, submits := f.grantCount(t), f.gateway.prepares, f.gateway.submits
	again, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || again.Reason != threeview.ReasonViewNotStartedContinue || again.View != "left" ||
		f.grantCount(t) != grants || f.gateway.prepares != prepares || f.gateway.submits != submits {
		t.Fatalf("replay = %+v err=%v grants %d->%d prepares %d->%d", again, err, grants, f.grantCount(t), prepares, f.gateway.prepares)
	}
	if left := f.step(t, "left"); left.Phase != skillrun.Prepared || left.GrantRequestID != "" {
		t.Fatalf("left = %+v, want prepared with no grant", left)
	}
	groups, err := f.views.List(ctx, "owner-a", "session-a")
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}
	if left := slotOf(groups[0], "left"); left.Status != threeview.NotStarted || !left.Startable || left.RequestID != "" {
		t.Fatalf("left slot = %+v, want not started and startable", left)
	}
	if !groups[0].RechargeHint {
		t.Fatal("the group does not carry the #294 hint for the person's click the guard does not hold")
	}

	// One click: the person's own start of the view, approved by the policy.
	group, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil {
		t.Fatal(err)
	}
	slot := slotOf(group, "left")
	if slot.TaskID == "" || slot.Status == threeview.NotStarted || f.gateway.submits != submits+1 {
		t.Fatalf("left slot after the click = %+v submits %d->%d", slot, submits, f.gateway.submits)
	}
	grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", f.step(t, "left").GrantRequestID)
	if err != nil || grant.Source != executiongrant.HumanBrowser || grant.AgentOriginated() || grant.TriggerTurnID != "" ||
		grant.Status != executiongrant.Bound || grant.DecidedBy != executiongrant.PolicyActorPrefix+"auto" {
		t.Fatalf("left grant = %+v err=%v, want the person's own start approved by the auto policy", grant, err)
	}
	// A second click is the same Task and charges nothing more.
	repeated, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil || slotOf(repeated, "left").TaskID != slot.TaskID || f.gateway.submits != submits+1 {
		t.Fatalf("repeated click = %+v err=%v submits %d", slotOf(repeated, "left"), err, f.gateway.submits)
	}
	// #1321: the hint says whether the earlier Task's charge is confirmed.
	for failure, unconfirmed := range map[string]bool{
		`{"class":"integrity_failure"}`:                       false,
		`{"class":"submission_unknown","ambiguous":true}`:     true,
		`{"class":"upstream_queue_timeout","ambiguous":true}`: true,
		`{"class":"rejected","charged":true}`:                 true, // #1329
		`{"class":"timed_out","charge_unconfirmed":true}`:     true, // #1360
	} {
		if _, err := f.repo.db.Exec(`UPDATE generation_tasks SET failure_json=? WHERE id=?`, failure, frontTask); err != nil {
			t.Fatal(err)
		}
		// The guard names a failed Task. The front view stands in for it only while
		// the guard is asked: the left view starts from a finished front view.
		setState := func(state generation.TaskState) error {
			_, err := f.repo.db.Exec(`UPDATE generation_tasks SET state=? WHERE id=?`, state, frontTask)
			return err
		}
		f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
			return frontTask, setState(generation.TaskFailed)
		}
		groups, err = f.views.List(ctx, "owner-a", "session-a")
		if err := setState(generation.TaskSucceeded); err != nil {
			t.Fatal(err)
		}
		if err != nil || !groups[0].RechargeHint || groups[0].RechargeUnconfirmed != unconfirmed {
			t.Fatalf("%s: hint=%v unconfirmed=%v err=%v", failure, groups[0].RechargeHint, groups[0].RechargeUnconfirmed, err)
		}
	}
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		if held {
			return "task-charged-unstored", nil
		}
		return "", nil
	}
	// The hint is read from the guard, which clears once the session's guard clears.
	held = false
	groups, err = f.views.List(ctx, "owner-a", "session-a")
	if err != nil || groups[0].RechargeHint {
		t.Fatalf("hint with the guard cleared = %v err=%v", groups[0].RechargeHint, err)
	}
}

// A view an earlier continuation held is taken up again when the turn replays
// and the session would approve it now (the guard cleared): it is a prepared
// view, not an "already started" one.
func TestPreparedViewIsContinuedWhenTheSessionWouldNowApproveIt(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	frontTask, result := f.holdLeftByGuard(t, &held)
	if result.Reason != threeview.ReasonViewNotStartedContinue {
		t.Fatalf("not held: %+v", result)
	}
	held = false
	submits := f.gateway.submits
	result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || result.Paused || result.View != "left" || result.TaskID == "" || f.gateway.submits != submits+1 {
		t.Fatalf("after the guard cleared = %+v err=%v", result, err)
	}
	grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", f.step(t, "left").GrantRequestID)
	if err != nil || grant.Source != executiongrant.AgentPending || !grant.ApprovedByPolicy() {
		t.Fatalf("left grant = %+v err=%v, want the Agent step the policy approved", grant, err)
	}
}

// #905 (open question of the Issue): in the approve mode the person's click is
// not budget eligible, so a plan neither pays for it nor reserves anything; it
// follows the mode's rules for a person's own start and is approved by the
// policy. A step the server cannot price is held in the continuation (an Agent
// step is never approved at an unknown price) and goes on with the click.
func TestApproveModeClickIsNotPaidByThePlanAndStartsTheHeldView(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixture(t, true)
	frontTask := f.startFront(t)
	f.finish(t, frontTask, "asset-front-905")
	f.gateway.unpriced = true
	result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || !result.Paused || result.Reason != threeview.ReasonViewNotStartedContinue || result.View != "left" {
		t.Fatalf("continuation = %+v err=%v, want the unpriced left view held", result, err)
	}
	if left := f.step(t, "left"); left.GrantRequestID != "" {
		t.Fatalf("a grant was made for the held view: %+v", left)
	}
	group, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil || slotOf(group, "left").TaskID == "" {
		t.Fatalf("click = %+v err=%v", slotOf(group, "left"), err)
	}
	grantID := f.step(t, "left").GrantRequestID
	grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", grantID)
	if err != nil || grant.BudgetEligible || grant.ApprovedByBudget() || grant.DecidedBy != executiongrant.PolicyActorPrefix+"budget" {
		t.Fatalf("left grant = %+v err=%v, want the policy's approval of a person's start, not the plan's", grant, err)
	}
	if _, found, err := f.repo.BudgetSummaryForGrant(ctx, "owner-a", grantID); err != nil || found {
		t.Fatalf("the plan holds a reservation for the click: found=%v err=%v", found, err)
	}
}

// The approval window can still fall on the person's click (it counts every
// approved step of the session and does not spare a click): then the click
// leaves a pending grant on the session's approval card, which a person can
// answer whether or not a turn runs, and one more click submits it.
func TestClickAtTheApprovalWindowPutsOneApprovableCardInTheSession(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	_, _ = f.holdLeftByGuard(t, &held)
	held = false
	f.runtime.Grants.Policy = f.runtime.Grants.Policy.WithCheckpoints(map[string]int{"auto": 100})
	approved := 100
	f.runtime.Grants.SessionPaidSteps = func(context.Context, string, string) (int, error) { return approved, nil }
	submits := f.gateway.submits
	group, err := f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil {
		t.Fatal(err)
	}
	left := slotOf(group, "left")
	if left.Status != threeview.AwaitingApproval || left.TaskID != "" || f.gateway.submits != submits {
		t.Fatalf("left slot at the window = %+v submits %d->%d, want one pending approval and no Task", left, submits, f.gateway.submits)
	}
	pending, err := f.runtime.Runs.PendingGrant(ctx, "owner-a", "session-a")
	if err != nil || pending.GrantRequestID != left.RequestID || pending.StepKey != "left" {
		t.Fatalf("the session's pending approval = %+v err=%v, want the left view's", pending, err)
	}
	grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", pending.GrantRequestID)
	if err != nil || grant.Source != executiongrant.HumanBrowser || grant.TriggerTurnID != "" {
		t.Fatalf("pending grant = %+v err=%v, want a person's start with no turn to end", grant, err)
	}
	if decided, err := f.runtime.Grants.Decide(ctx, cardPerson, pending.GrantRequestID, executiongrant.Approve); err != nil ||
		decided.Status != executiongrant.Approved {
		t.Fatalf("the person's approval = %+v err=%v", decided, err)
	}
	approved = 101
	group, err = f.views.Advance(ctx, cardPerson, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil || slotOf(group, "left").TaskID == "" || f.gateway.submits != submits+1 {
		t.Fatalf("after the approval = %+v err=%v submits %d->%d", slotOf(group, "left"), err, submits, f.gateway.submits)
	}
}

// The fallback of the prediction: the guard clears for the prediction and holds
// again for the request (a failure appeared in between), so the continuation's
// own Agent grant is left pending. It is reported with a reason of its own (#978:
// its approval lapses with the turn), not as a failure, and it is the only grant
// a continuation ever leaves pending; nothing is submitted. (Once the turn is done the sweep closes such a grant, see
// internal/transport/httpapi/skill_grant_orphan_765_test.go.)
func TestGrantLeftPendingAfterAnApprovingPredictionIsStillReportedAsWaiting(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	frontTask := f.startFrontByPolicy(t)
	f.finish(t, frontTask, "asset-front-905")
	calls := 0
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		calls++
		if calls == 1 {
			return "", nil // the prediction reads no failure
		}
		return "task-charged-unstored", nil // the request reads one
	}
	submits := f.gateway.submits
	result, err := f.views.ContinueWith(ctx, "owner-a", "session-a", f.run.ID, frontTask, "turn-a", false)
	if err != nil || !result.Paused || result.Reason != threeview.ReasonViewApprovalMayLapse || result.View != "left" ||
		f.gateway.submits != submits {
		t.Fatalf("continuation = %+v err=%v, want waiting without a submit", result, err)
	}
	left := f.step(t, "left")
	grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", left.GrantRequestID)
	if err != nil || left.Phase != skillrun.GrantPending || grant.Status != executiongrant.Pending ||
		grant.Source != executiongrant.AgentPending || grant.TriggerTurnID != "turn-a" {
		t.Fatalf("left = %+v grant = %+v err=%v, want the continuation's own pending Agent grant", left, grant, err)
	}
}

// The Agent's receipt for a held view is the started wording (not a failure,
// and it sends the person to the card), the call ends and nothing was asked for.
func TestAgentToolReportsAHeldViewWithoutAskingForAGrant(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	f.toolSchema = func(schema *catalog.ChatThreeViewSchema) {
		schema.Messages.AgentPausedStarted = "started-not-failed {run} {view} {reason}"
		schema.Continuation.Reasons["view_not_started_continue"] = "held-for-the-card"
	}
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	ctx := context.Background()
	observe := func(chat.ToolObservation) error { return nil }
	result, err := executor.Execute(ctx, command, observe)
	if err != nil || !result.AwaitTask {
		t.Fatalf("front: %+v err=%v", result, err)
	}
	command.BoundTaskID = result.TaskID
	f.finish(t, command.BoundTaskID, "asset-held-0")
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		return "task-charged-unstored", nil
	}
	grants, submits := f.grantCount(t), f.gateway.submits
	result, err = executor.Execute(ctx, command, observe)
	if err != nil || result.AwaitTask || result.TaskID != "" ||
		!strings.HasPrefix(result.AgentContent, "started-not-failed") || !strings.Contains(result.AgentContent, "held-for-the-card") ||
		!strings.Contains(result.AgentContent, "Left") {
		t.Fatalf("held left view: %+v err=%v", result, err)
	}
	if f.grantCount(t) != grants || f.gateway.submits != submits {
		t.Fatalf("the held view asked for a grant or submitted: grants %d->%d submits %d->%d", grants, f.grantCount(t), submits, f.gateway.submits)
	}
}

// The card puts the group a replacement returns in place of the listed one, so that
// group carries the hint too: replacing a view does not drop the line while a view
// the guard would hold is still there to start.
func TestReplacementKeepsTheRechargeHint(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	held := true
	if _, result := f.holdLeftByGuard(t, &held); result.Reason != threeview.ReasonViewNotStartedContinue {
		t.Fatalf("not held: %+v", result)
	}
	if _, err := f.repo.db.Exec(`INSERT INTO generation_input_assets
		(id,owner_id,storage_key,media_type,size_bytes,sha256,created_at)
		VALUES ('asset-front-upload-905','owner-a','blobs/asset-front-upload-905','image/png',4,'abcd',
		'2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	group, err := f.views.Replace(ctx, cardPerson, "session-a", f.run.ID, "front", "asset-front-upload-905")
	if err != nil {
		t.Fatal(err)
	}
	if front := slotOf(group, "front"); !front.Replaced {
		t.Fatalf("front = %+v, want replaced", front)
	}
	if !group.RechargeHint {
		t.Fatal("the group a replacement returns dropped the #294 hint the listing carries")
	}
}

// The card offers its own start on the optional right view, so the hint reads the
// capability of a startable right view too: a group whose only view left to start is
// the right one carries it, in step with what the card shows.
func TestRechargeHintCoversAGroupWhoseOnlyStartableViewIsTheRightOne(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	if _, last := f.continueAll(t, false, f.startFrontByPolicy(t)); last.Paused || !last.Group.Complete {
		t.Fatalf("the required views did not finish: %+v", last)
	}
	f.runtime.Grants.Recharge = func(context.Context, string, string, string, string) (string, error) {
		return "task-charged-unstored", nil
	}
	groups, err := f.views.List(ctx, "owner-a", "session-a")
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %+v err=%v", groups, err)
	}
	if right := slotOf(groups[0], "right"); right.Status != threeview.NotStarted || !right.Startable {
		t.Fatalf("right slot = %+v, want not started and startable", right)
	}
	if !groups[0].RechargeHint {
		t.Fatal("the hint is missing while the card offers a start on the right view")
	}
}
