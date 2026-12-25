package sqlite

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

func (f *continuationFixture) cancel1444(t *testing.T, taskID, failure, finished string) {
	t.Helper()
	if _, err := f.repo.db.Exec(`UPDATE generation_tasks SET state='CANCELED', failure_json=?, finished_at=? WHERE id=?`, failure, finished, taskID); err != nil {
		t.Fatal(err)
	}
}

const personStopped1444 = `{"class":"rejected","reason":"failure.reason.canceled_by_user_may_charge","user_cancellation":"possible"}`

// #1444: the hold begins with the person's own cancellation in the turn and ends
// with their next decision. The turn of the fixture began at 2026-01-01.
func TestTurnUserCanceled1444(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	ctx := context.Background()
	task := f.startFrontByPolicy(t)
	check := func(name, turn string, want bool) {
		t.Helper()
		if got, err := f.repo.TurnUserCanceled(ctx, "owner-a", "session-a", turn); err != nil || got != want {
			t.Fatalf("%s = %t, %v", name, got, err)
		}
	}
	check("running Task", "turn-a", false)
	f.cancel1444(t, task, `{"class":"rejected"}`, "2026-01-01T00:00:05Z")
	check("provider canceled", "turn-a", false)
	f.cancel1444(t, task, personStopped1444, "2025-12-31T23:59:59Z")
	check("canceled before the turn", "turn-a", false)
	// 0.5 s after a time without a fraction: the text order is the other way.
	f.cancel1444(t, task, personStopped1444, "2026-01-01T00:00:00.5Z")
	check("person canceled", "turn-a", true)
	check("unknown turn", "turn-none", false)
	if got, err := f.repo.TurnUserCanceled(ctx, "owner-b", "session-a", "turn-a"); err != nil || got {
		t.Fatalf("other owner = %t, %v", got, err)
	}
	// The policy's own approval is no decision of the person; a card is.
	if _, err := f.repo.db.Exec(`UPDATE execution_grants SET decided_at='2026-01-01T00:00:09Z'`); err != nil {
		t.Fatal(err)
	}
	check("after a policy approval", "turn-a", true)
	if _, err := f.repo.db.Exec(`UPDATE execution_grants SET decided_by='person'`); err != nil {
		t.Fatal(err)
	}
	check("after an approved card", "turn-a", false)
	if _, err := f.repo.db.Exec(`UPDATE execution_grants SET decided_by='policy:auto'`); err != nil {
		t.Fatal(err)
	}
	// So is a production plan approved while the turn runs, not one that waits.
	if _, err := f.repo.db.Exec(`INSERT INTO production_budgets
 (id, owner_id, session_id, plan_json, limits_json, state, created_at, decided_by)
 VALUES ('pb-1444', 'owner-a', 'session-a', '{}', '[{"unit":"u","unit_label":"U","amount":"1"}]', 'pending', '2026-01-01T00:00:08Z', '')`); err != nil {
		t.Fatal(err)
	}
	check("a plan that waits", "turn-a", true)
	if _, err := f.repo.db.Exec(`UPDATE production_budgets SET state='active', decided_by='person', decided_at='2026-01-01T00:00:09Z'`); err != nil {
		t.Fatal(err)
	}
	check("after an approved plan", "turn-a", false)
	insertGrantTurn(t, f.repo, "turn-b", "owner-a", "session-a")
	if _, err := f.repo.db.Exec(`UPDATE go_chat_turns SET created_at='2026-01-01T00:01:00Z' WHERE assistant_message_id='turn-b'`); err != nil {
		t.Fatal(err)
	}
	check("the next message", "turn-b", false)
}

// #1444: a view the person stopped ends the automatic series under its own
// name, one the provider ended does not; and a cancellation elsewhere in the
// turn keeps the next view from being submitted, until the next message.
func TestThreeViewSeriesStopsAfterThePersonCanceled1444(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct{ failure, reason string }{
		"person":   {personStopped1444, threeview.ReasonViewCanceledByUser},
		"provider": {`{"class":"rejected"}`, threeview.ReasonViewNotFinished},
	} {
		t.Run(name, func(t *testing.T) {
			f := newContinuationFixtureWithMode(t, false, "auto")
			front := f.startFrontByPolicy(t)
			f.cancel1444(t, front, tc.failure, "2026-01-01T00:00:05Z")
			submits := f.gateway.submits
			result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", nil, 10)
			if err != nil || !result.Paused || result.Reason != tc.reason || f.gateway.submits != submits ||
				(result.CanceledTask != nil) != (name == "person") {
				t.Fatalf("result = %+v, %v", result, err)
			}
		})
	}
	t.Run("another Task of the turn", func(t *testing.T) {
		f := newContinuationFixtureWithMode(t, false, "auto")
		f.runtime.Grants.CanceledTurn = generationtool.CanceledTurnGuard(f.repo.TurnUserCanceled,
			func(generation.OfferingID) (generation.Offering, bool) { return generation.Offering{}, false })
		front := f.startFrontByPolicy(t)
		f.finish(t, front, "asset-front")
		if _, err := f.repo.db.Exec(`INSERT INTO generation_tasks
 (id, owner_id, capability, offering_json, input_json, request_hash, idempotency_key,
 state, progress, materialize_failures, version, created_at, updated_at, session_id)
 VALUES ('task-other', 'owner-a', 'text-to-image', '{}', '{}', 'h', 'other', 'QUEUED', 0, 0, 1,
 '2026-01-01T00:00:01Z', '2026-01-01T00:00:01Z', 'session-a')`); err != nil {
			t.Fatal(err)
		}
		f.cancel1444(t, "task-other", personStopped1444, "2026-01-01T00:00:05Z")
		submits := f.gateway.submits
		result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", nil, 10)
		if err != nil || !result.Paused || result.Reason != threeview.ReasonTurnCanceled || f.gateway.submits != submits {
			t.Fatalf("result = %+v, %v; submits %d -> %d", result, err, submits, f.gateway.submits)
		}
		insertGrantTurn(t, f.repo, "turn-b", "owner-a", "session-a")
		if _, err := f.repo.db.Exec(`UPDATE go_chat_turns SET created_at='2026-01-01T00:01:00Z' WHERE assistant_message_id='turn-b'`); err != nil {
			t.Fatal(err)
		}
		result, err = f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-b", nil, 10)
		if err != nil || result.TaskID == "" || f.gateway.submits != submits+1 {
			t.Fatalf("after the next message = %+v, %v", result, err)
		}
	})
}
