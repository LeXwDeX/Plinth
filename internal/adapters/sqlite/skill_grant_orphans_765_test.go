package sqlite

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// The turn states the Schema names as ended; the repository takes them as
// arguments and never spells them (#765).
var endedTurnStatesForTest = []string{"DONE", "ERROR"}

// skillCard is a three-view card: a pending Agent grant on a SkillRun step that
// waits on it, raised by a running turn.
func skillCard(t *testing.T, r *Repository, key string) executiongrant.Grant {
	t.Helper()
	ctx := context.Background()
	turn := "turn-" + key
	insertGrantTurn(t, r, turn, "owner-a", "session-a")
	i := grantIdentity()
	i.PreparedInputID, i.PreparedInputHash = "prepared-"+key, "hash-"+key
	i.IdempotencyKey, i.OperationID, i.PlanStepID = "key-"+key, "operation-"+key, "step-"+key
	createGrantPrepared(t, r, i, []byte(`{}`))
	grant, err := r.PreparePending(ctx, i, executiongrant.AgentPending, turn)
	if err != nil {
		t.Fatal(err)
	}
	const stamp = "2026-10-22T00:00:00Z"
	run := "run-" + key
	if _, err := r.db.Exec(`INSERT INTO skill_runs (id, owner_id, session_id, recipe_id, recipe_revision, recipe_hash,
		selected_offering_id, source_asset_id, idempotency_key, request_hash, created_at, updated_at)
		VALUES (?, 'owner-a', 'session-a', 'recipe', 'rev', 'hash', 'offering', 'asset', ?, 'request', ?, ?)`,
		run, "run-key-"+key, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(`INSERT INTO skill_run_steps (run_id, ordinal, step_key, spec_json, phase, operation_id,
		idempotency_key, plan_step_id, prepared_input_id, prepared_input_hash, grant_request_id, review)
		VALUES (?, 0, 'front', '{}', 'grant_pending', ?, ?, ?, ?, ?, ?, 'unreviewed')`,
		run, i.OperationID, i.IdempotencyKey, i.PlanStepID, i.PreparedInputID, i.PreparedInputHash, grant.RequestID); err != nil {
		t.Fatal(err)
	}
	return grant
}

func unanswered(t *testing.T, r *Repository, expiredBefore time.Time) map[string]bool {
	t.Helper()
	listed, err := r.ListUnansweredSkillGrants(context.Background(), "", 50, endedTurnStatesForTest, expiredBefore)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, grant := range listed {
		ids[grant.RequestID] = true
	}
	return ids
}

func auditCount(t *testing.T, r *Repository, requestID, event, actor string) int {
	t.Helper()
	var count int
	if err := r.db.QueryRow(`SELECT count(*) FROM execution_grant_audit WHERE request_id=? AND event=? AND actor_id=?`,
		requestID, event, actor).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// Only a grant nothing can finish any more is listed and cancelled: a pending
// card of a stopped turn, an ended one (either way) or a turn that no longer
// exists, a stopped turn's approved and unclaimed grant, and a grant its step
// never recorded. A running turn's card, a claimed or bound grant, a person's
// panel grant and a step that moved on are not.
func TestUnansweredSkillGrantsAreOnlyThoseNoTurnCanAnswer(t *testing.T) {
	ctx := context.Background()
	r := openGrantTestRepo(t)
	type card struct {
		grant        executiongrant.Grant
		wantListed   bool
		wantStatus   executiongrant.Status
		wantDecidedB string
	}
	cards := map[string]*card{}
	add := func(key string, listed bool, status executiongrant.Status, decidedBy string, change func(executiongrant.Grant)) {
		t.Helper()
		grant := skillCard(t, r, key)
		if change != nil {
			change(grant)
		}
		cards[key] = &card{grant: grant, wantListed: listed, wantStatus: status, wantDecidedB: decidedBy}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := r.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	add("running", false, executiongrant.Pending, "", nil)
	add("stopped", true, executiongrant.Denied, executiongrant.StoppedActor, func(executiongrant.Grant) {
		stopTurn(t, r, "stopped")
	})
	add("stopped-then-ended", true, executiongrant.Denied, executiongrant.StoppedActor, func(executiongrant.Grant) {
		// A stop wins the label over the state the stopped turn ended in.
		stopTurn(t, r, "stopped-then-ended")
		exec(`UPDATE go_chat_turns SET state='DONE' WHERE assistant_message_id='turn-stopped-then-ended'`)
	})
	add("done", true, executiongrant.Denied, executiongrant.TurnEndedActor, func(executiongrant.Grant) {
		exec(`UPDATE go_chat_turns SET state='DONE' WHERE assistant_message_id='turn-done'`)
	})
	add("error", true, executiongrant.Denied, executiongrant.TurnEndedActor, func(executiongrant.Grant) {
		exec(`UPDATE go_chat_turns SET state='ERROR' WHERE assistant_message_id='turn-error'`)
	})
	add("waiting-task", false, executiongrant.Pending, "", func(executiongrant.Grant) {
		exec(`UPDATE go_chat_turns SET state='WAITING_TASK' WHERE assistant_message_id='turn-waiting-task'`)
	})
	add("gone", true, executiongrant.Denied, executiongrant.TurnEndedActor, func(executiongrant.Grant) {
		exec(`PRAGMA foreign_keys=OFF`)
		exec(`DELETE FROM go_chat_turns WHERE assistant_message_id='turn-gone'`)
	})
	approve := func(grant executiongrant.Grant) {
		t.Helper()
		if _, err := r.DecideExecutionGrant(ctx, "owner-a", grant.RequestID, "human-a", executiongrant.Approve); err != nil {
			t.Fatal(err)
		}
	}
	// #1478: a stopped turn's approved grant can no longer be claimed; one of a
	// turn that ended without a stop can still be continued from the panel.
	add("approved-stopped", true, executiongrant.Denied, executiongrant.StoppedActor, func(grant executiongrant.Grant) {
		approve(grant)
		exec(`UPDATE go_chat_turns SET state='DONE', stop_requested=1 WHERE assistant_message_id='turn-approved-stopped'`)
	})
	add("approved-ended", false, executiongrant.Approved, "human-a", func(grant executiongrant.Grant) {
		approve(grant)
		exec(`UPDATE go_chat_turns SET state='DONE' WHERE assistant_message_id='turn-approved-ended'`)
	})
	add("approved-running", false, executiongrant.Approved, "human-a", approve)
	for _, status := range []executiongrant.Status{executiongrant.Claimed, executiongrant.Bound} {
		key := string(status)
		add(key, false, status, "human-a", func(grant executiongrant.Grant) {
			approve(grant)
			exec(`UPDATE execution_grants SET status=?, task_id=CASE WHEN ?='bound' THEN 'task-a' END WHERE request_id=?`, status, status, grant.RequestID)
			exec(`UPDATE go_chat_turns SET state='DONE', stop_requested=1 WHERE assistant_message_id=?`, "turn-"+key)
		})
	}
	// #1478: a grant no step names is closed the same way once its turn is over.
	unname := func(key string) {
		exec(`UPDATE skill_run_steps SET phase='prepared', grant_request_id=NULL WHERE run_id=?`, "run-"+key)
	}
	add("unnamed-running", false, executiongrant.Pending, "", func(executiongrant.Grant) { unname("unnamed-running") })
	add("unnamed-stopped", true, executiongrant.Denied, executiongrant.StoppedActor, func(grant executiongrant.Grant) {
		approve(grant)
		unname("unnamed-stopped")
		stopTurn(t, r, "unnamed-stopped")
	})
	add("unnamed-ended", true, executiongrant.Denied, executiongrant.TurnEndedActor, func(executiongrant.Grant) {
		unname("unnamed-ended")
		exec(`UPDATE go_chat_turns SET state='ERROR' WHERE assistant_message_id='turn-unnamed-ended'`)
	})
	add("unnamed-claimed", false, executiongrant.Claimed, "human-a", func(grant executiongrant.Grant) {
		approve(grant)
		unname("unnamed-claimed")
		exec(`UPDATE execution_grants SET status='claimed' WHERE request_id=?`, grant.RequestID)
		stopTurn(t, r, "unnamed-claimed")
	})
	add("panel", false, executiongrant.Pending, "", func(grant executiongrant.Grant) {
		// A person's own grant from the panel: no turn owns it.
		exec(`UPDATE execution_grants SET source='human_browser', trigger_turn_id='' WHERE request_id=?`, grant.RequestID)
	})
	add("moved-on", false, executiongrant.Pending, "", func(grant executiongrant.Grant) {
		exec(`UPDATE go_chat_turns SET state='DONE' WHERE assistant_message_id='turn-moved-on'`)
		exec(`UPDATE skill_run_steps SET phase='planned', grant_request_id=NULL,
			prepared_input_id=NULL, prepared_input_hash=NULL, operation_id='next', idempotency_key='next', plan_step_id='next' WHERE run_id='run-moved-on'`)
	})

	listed := unanswered(t, r, time.Time{})
	for key, c := range cards {
		if listed[c.grant.RequestID] != c.wantListed {
			t.Errorf("%s: listed=%v, want %v", key, listed[c.grant.RequestID], c.wantListed)
		}
	}
	for key, c := range cards {
		cancelled, err := r.CancelUnansweredSkillGrant(ctx, c.grant, endedTurnStatesForTest)
		if err != nil || cancelled != c.wantListed {
			t.Errorf("%s: cancelled=%v err=%v, want %v", key, cancelled, err, c.wantListed)
		}
		got, err := r.GetExecutionGrant(ctx, "owner-a", c.grant.RequestID)
		if err != nil || got.Status != c.wantStatus || got.DecidedBy != c.wantDecidedB {
			t.Errorf("%s: grant = %s decided by %q err=%v, want %s by %q", key, got.Status, got.DecidedBy, err, c.wantStatus, c.wantDecidedB)
		}
		// One denial audit row, by the same system actor as the grant.
		for _, actor := range []string{executiongrant.StoppedActor, executiongrant.TurnEndedActor} {
			want := 0
			if c.wantListed && actor == c.wantDecidedB {
				want = 1
			}
			if n := auditCount(t, r, c.grant.RequestID, string(executiongrant.Denied), actor); n != want {
				t.Errorf("%s: denial audit rows by %s = %d, want %d", key, actor, n, want)
			}
		}
	}
	// A second pass changes and audits nothing more.
	for key, c := range cards {
		if again, err := r.CancelUnansweredSkillGrant(ctx, c.grant, endedTurnStatesForTest); err != nil || again {
			t.Errorf("%s: a second cancel = %v err=%v", key, again, err)
		}
	}
	if rest := unanswered(t, r, time.Time{}); len(rest) != 0 {
		t.Errorf("still listed after the cancel: %v", rest)
	}
	// The step stays on its denied grant, for the restart.
	for _, key := range []string{"stopped", "approved-stopped", "unnamed-stopped", "unnamed-ended"} {
		var phase, grantID string
		if err := r.db.QueryRow(`SELECT phase, grant_request_id FROM skill_run_steps WHERE run_id=?`, "run-"+key).Scan(&phase, &grantID); err != nil ||
			phase != string(skillrun.GrantPending) || grantID != cards[key].grant.RequestID {
			t.Errorf("%s: step = %s %s err=%v, want it on the denied grant", key, phase, grantID, err)
		}
	}
}

// An approval that commits between the listing and the cancel wins: the cancel
// is one conditional statement and changes nothing.
func TestCancelUnansweredSkillGrantLosesToAnApprovalThatCommittedFirst(t *testing.T) {
	ctx := context.Background()
	r := openGrantTestRepo(t)
	grant := skillCard(t, r, "race")
	// The turn ended without a stop, so the card is listed, and the person can
	// still approve it until the cancel runs.
	if _, err := r.db.Exec(`UPDATE go_chat_turns SET state='DONE' WHERE assistant_message_id='turn-race'`); err != nil {
		t.Fatal(err)
	}
	if !unanswered(t, r, time.Time{})[grant.RequestID] {
		t.Fatal("the card of an ended turn was not listed")
	}
	if _, err := r.DecideExecutionGrant(ctx, "owner-a", grant.RequestID, "human-a", executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	if cancelled, err := r.CancelUnansweredSkillGrant(ctx, grant, endedTurnStatesForTest); err != nil || cancelled {
		t.Fatalf("a committed approval was cancelled: %v %v", cancelled, err)
	}
	got, err := r.GetExecutionGrant(ctx, "owner-a", grant.RequestID)
	if err != nil || got.Status != executiongrant.Approved || got.DecidedBy != "human-a" {
		t.Fatalf("grant = %+v err=%v, want the approval kept", got, err)
	}
	if n := auditCount(t, r, grant.RequestID, string(executiongrant.Denied), executiongrant.TurnEndedActor); n != 0 {
		t.Fatalf("a refused cancel was audited: %d", n)
	}
}

// An approval by the session policy (auto mode) that commits before the cancel
// wins the same way as a person's.
func TestCancelUnansweredSkillGrantLosesToAPolicyApprovalThatCommittedFirst(t *testing.T) {
	ctx := context.Background()
	r := openGrantTestRepo(t)
	grant := skillCard(t, r, "policy-race")
	if _, err := r.db.Exec(`UPDATE go_chat_turns SET state='DONE' WHERE assistant_message_id='turn-policy-race'`); err != nil {
		t.Fatal(err)
	}
	if !unanswered(t, r, time.Time{})[grant.RequestID] {
		t.Fatal("the card of an ended turn was not listed")
	}
	if _, err := r.ApproveExecutionGrantByPolicy(ctx, "owner-a", grant.RequestID, executiongrant.PolicyActorPrefix+"auto"); err != nil {
		t.Fatal(err)
	}
	if cancelled, err := r.CancelUnansweredSkillGrant(ctx, grant, endedTurnStatesForTest); err != nil || cancelled {
		t.Fatalf("a committed policy approval was cancelled: %v %v", cancelled, err)
	}
	got, err := r.GetExecutionGrant(ctx, "owner-a", grant.RequestID)
	if err != nil || got.Status != executiongrant.Approved || !got.ApprovedByPolicy() {
		t.Fatalf("grant = %+v err=%v, want the policy approval kept", got, err)
	}
}

// #1478: a Stop, the sweep and the submission of an approved view race. Exactly
// one of the claim and the cancel gets the grant, whichever commits first.
func TestAnApprovedSkillGrantIsClaimedOrCancelledNeverBoth1478(t *testing.T) {
	ctx := context.Background()
	r := openGrantTestRepo(t)
	outcomes := map[bool]int{}
	for index := range 40 {
		key := fmt.Sprintf("race-%d", index)
		grant := skillCard(t, r, key)
		if _, err := r.ApproveExecutionGrantByPolicy(ctx, "owner-a", grant.RequestID, executiongrant.PolicyActorPrefix+"auto"); err != nil {
			t.Fatal(err)
		}
		claimed := make(chan error, 1)
		go func() {
			conn, err := r.grantWriteConn(ctx)
			if err == nil {
				defer conn.Close()
				if _, err = r.ClaimExecutionGrantOnConn(ctx, conn, grant.RequestID, grant.Identity); err == nil {
					err = commitGrantConn(ctx, conn)
				} else {
					_, _ = conn.ExecContext(ctx, "ROLLBACK")
				}
			}
			claimed <- err
		}()
		if index%2 == 0 {
			time.Sleep(time.Millisecond)
		}
		stopTurn(t, r, key)
		cancelled, err := r.CancelUnansweredSkillGrant(ctx, grant, endedTurnStatesForTest)
		if err != nil {
			t.Fatal(err)
		}
		claimErr := <-claimed
		got, err := r.GetExecutionGrant(ctx, "owner-a", grant.RequestID)
		want := executiongrant.Claimed
		if cancelled {
			want = executiongrant.Denied
		}
		if err != nil || cancelled == (claimErr == nil) || got.Status != want {
			t.Fatalf("cancelled=%v claim=%v grant=%s err=%v", cancelled, claimErr, got.Status, err)
		}
		outcomes[cancelled]++
	}
	t.Logf("cancelled %d, claimed %d", outcomes[true], outcomes[false])
}

// A card that waited past the expiry is listed for the expiry even while its
// turn runs; an unexpired one, an approved one and a store told that approvals
// never expire (zero cutoff) are not.
func TestUnansweredSkillGrantsIncludeTheExpiredOnes(t *testing.T) {
	ctx := context.Background()
	r := openGrantTestRepo(t)
	old := skillCard(t, r, "old")
	fresh := skillCard(t, r, "fresh")
	approved := skillCard(t, r, "approved")
	if _, err := r.DecideExecutionGrant(ctx, "owner-a", approved.RequestID, "human-a", executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	hourAgo := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano)
	for _, grant := range []executiongrant.Grant{old, approved} {
		if _, err := r.db.Exec(`UPDATE execution_grants SET updated_at=? WHERE request_id=?`, hourAgo, grant.RequestID); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := time.Now().Add(-30 * time.Minute)
	listed := unanswered(t, r, cutoff)
	if len(listed) != 1 || !listed[old.RequestID] || listed[fresh.RequestID] {
		t.Fatalf("expired listing = %v, want only %s", listed, old.RequestID)
	}
	if none := unanswered(t, r, time.Time{}); len(none) != 0 {
		t.Fatalf("without a cutoff nothing expires: %v", none)
	}
}

// The listing pages by request ID, so a sweep with a small batch reaches every
// card.
func TestUnansweredSkillGrantsPageByRequestID(t *testing.T) {
	ctx := context.Background()
	r := openGrantTestRepo(t)
	want := map[string]bool{}
	for index := range 5 {
		key := fmt.Sprintf("page-%d", index)
		grant := skillCard(t, r, key)
		stopTurn(t, r, key)
		want[grant.RequestID] = true
	}
	after, seen := "", map[string]bool{}
	for range 10 {
		page, err := r.ListUnansweredSkillGrants(ctx, after, 2, endedTurnStatesForTest, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, grant := range page {
			seen[grant.RequestID] = true
		}
		after = page[len(page)-1].RequestID
	}
	if len(seen) != len(want) {
		t.Fatalf("paged %d of %d cards", len(seen), len(want))
	}
}

// The sweep's SQL and the HTTP consent check (httpapi agentGrantTurnActive:
// not stopped and queued, running or waiting_task) must agree, for every turn
// state the Schema names, on which turn can still answer a card; the SQL only
// knows the ended states. A new turn state must be added to both (#765).
func TestSkillCardTurnCanAnswerAgreesWithTheConsentCheckOnEveryTurnState(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	state := product.Application().Chat.State
	active := map[string]bool{state.TurnQueued: true, state.TurnRunning: true, state.TurnWaitingTask: true}
	ended := []string{state.TurnDone, state.TurnError}
	all := []string{state.TurnQueued, state.TurnRunning, state.TurnWaitingTask, state.TurnDone, state.TurnError}
	// The list above is written out by hand, so a turn state added to the
	// Schema would pass unnoticed: every Turn* string field of the Schema must
	// be one of these five.
	known := map[string]bool{}
	for _, name := range all {
		known[name] = true
	}
	stateValue := reflect.ValueOf(state)
	for index := range stateValue.NumField() {
		field := stateValue.Type().Field(index)
		if strings.HasPrefix(field.Name, "Turn") && field.Type.Kind() == reflect.String &&
			!known[stateValue.Field(index).String()] {
			t.Errorf("turn state %s=%q is not covered: add it to the sweep's SQL (skillCardTurnCanAnswer), "+
				"the HTTP consent check (agentGrantTurnActive) and this test", field.Name, stateValue.Field(index).String())
		}
	}
	r := openGrantTestRepo(t)
	for _, name := range all {
		for _, stopped := range []bool{false, true} {
			key := fmt.Sprintf("state-%s-%v", name, stopped)
			grant := skillCard(t, r, key)
			if _, err := r.db.Exec(`UPDATE go_chat_turns SET state=?, stop_requested=? WHERE assistant_message_id=?`,
				name, stopped, "turn-"+key); err != nil {
				t.Fatal(err)
			}
			listed, err := r.ListUnansweredSkillGrants(context.Background(), "", 50, ended, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			canAnswer := true
			for _, item := range listed {
				if item.RequestID == grant.RequestID {
					canAnswer = false
				}
			}
			if want := active[name] && !stopped; canAnswer != want {
				t.Errorf("turn %s stopped=%v: the sweep reads it as able to answer=%v, the consent check as %v",
					name, stopped, canAnswer, want)
			}
		}
	}
}
