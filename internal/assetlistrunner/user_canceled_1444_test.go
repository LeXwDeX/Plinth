package assetlistrunner_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/assetlistrunner"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1444: the list opens no further paid turn for an item whose Task the person
// stopped: it waits as paused by them, and one continue opens the turn. A Task
// the provider canceled changes nothing.
func TestTheListWaitsAfterThePersonCanceledAnItemsTask1444(t *testing.T) {
	for name, tc := range map[string]struct {
		reason string
		paused bool
	}{
		"person":   {generation.FailureReasonCanceledByUser, true},
		"provider": {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1, 3)
			f.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"))
			f.advance(t)
			item := f.item(t, "aitem_1")
			turn, _ := f.chat.latest(item.SessionID)
			finished := turn.CreatedAt.Add(time.Minute)
			f.now = finished.Add(time.Minute)
			f.chat.tasks[item.SessionID] = []generation.Task{{ID: "task-1", State: generation.TaskCanceled, CreatedAt: turn.CreatedAt, FinishedAt: &finished,
				Failure: &generation.Failure{Class: generation.FailureRejected, Reason: tc.reason}}}
			f.chat.finishTurn(item.SessionID, turnDone)
			f.advance(t)
			f.advance(t)
			run := f.runState(t)
			if !tc.paused {
				if run.Status != assetlist.RunRunning || len(f.scheduler.calls) != 2 {
					t.Fatalf("run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
				}
				return
			}
			if run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseUser || len(f.scheduler.calls) != 1 {
				t.Fatalf("run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
			}
			stored := f.runs.run(testOwner, testList)
			stored.Status, stored.PauseReason, stored.UpdatedAt = assetlist.RunRunning, "", f.now
			f.advance(t)
			if len(f.scheduler.calls) != 2 {
				t.Fatalf("turns after continue = %d", len(f.scheduler.calls))
			}
		})
	}
}

// The stop also holds when a Task that was already running ended after it, when
// an earlier attempt of the turn had failed, or when the platform went on by
// itself, as a processing plan does; what the person approved since answers it.
func TestTheListWaitsWhateverRanBesideTheCanceledTask1444(t *testing.T) {
	refused := &generation.Failure{Class: generation.FailureInvalidInput}
	metered := generation.Offering{CreditsMetered: true}
	for name, tc := range map[string]struct {
		state          generation.TaskState
		failure        *generation.Failure
		offering       generation.Offering
		created, ended time.Duration
		approved       bool
		paused         bool
	}{
		"parallel success ended later": {generation.TaskSucceeded, nil, metered, 1, 90, false, true},
		"failed attempt before":        {generation.TaskFailed, refused, metered, 1, 2, false, true},
		"plan step after":              {generation.TaskSucceeded, nil, metered, 70, 90, false, true},
		"approved after":               {generation.TaskSucceeded, nil, metered, 70, 90, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1, 3)
			f.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"))
			f.advance(t)
			item := f.item(t, "aitem_1")
			turn, _ := f.chat.latest(item.SessionID)
			at := func(second time.Duration) *time.Time {
				value := turn.CreatedAt.Add(second * time.Second)
				return &value
			}
			f.now = *at(120)
			f.buildRunner(func(config *assetlistrunner.Config) {
				config.TurnCanceled = func(_ context.Context, owner, session, id string) (bool, error) {
					if owner != testOwner || session != item.SessionID || id != turn.AssistantMessageID {
						t.Errorf("asked for %s/%s/%s", owner, session, id)
					}
					return !tc.approved, nil
				}
			})
			f.chat.tasks[item.SessionID] = []generation.Task{
				{ID: "task-stopped", State: generation.TaskCanceled, CreatedAt: *at(5), FinishedAt: at(60), Offering: generation.Offering{CreditsMetered: true},
					Failure: &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}},
				{ID: "task-other", State: tc.state, CreatedAt: *at(tc.created), FinishedAt: at(tc.ended), Offering: tc.offering, Failure: tc.failure},
			}
			f.chat.finishTurn(item.SessionID, turnDone)
			f.advance(t)
			run, item := f.runState(t), f.item(t, "aitem_1")
			if paused := run.Status == assetlist.RunPaused && run.PauseReason == assetlist.PauseUser; paused != tc.paused || item.State != assetlist.StateWorking {
				t.Fatalf("run = %s/%s, item = %s", run.Status, run.PauseReason, item.State)
			}
		})
	}
}

// The person cancels and leaves, or cancels while away: the presence pause and
// its automatic end do not hide the stop, and the list then waits for them.
func TestLeavingDoesNotHideTheCanceledTask1444(t *testing.T) {
	for name, tc := range map[string]struct {
		stopped *generation.Failure
		away    bool
		reason  string
	}{
		"canceled, then left":  {&generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}, false, assetlist.PauseUser},
		"canceled while away":  {&generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}, true, assetlist.PauseUser},
		"provider canceled it": {&generation.Failure{Class: generation.FailureRejected}, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1, 3)
			f.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"))
			f.advance(t)
			item := f.item(t, "aitem_1")
			turn, _ := f.chat.latest(item.SessionID)
			cancel := func(at time.Time) {
				f.chat.tasks[item.SessionID] = []generation.Task{{ID: "task-1", State: generation.TaskCanceled,
					CreatedAt: turn.CreatedAt, FinishedAt: &at, Failure: tc.stopped}}
			}
			if !tc.away {
				cancel(turn.CreatedAt.Add(time.Minute))
			}
			f.now = turn.CreatedAt.Add(3 * time.Minute)
			f.presence.states[testOwner+"|"+testProject] = false
			f.advance(t)
			if tc.away {
				cancel(f.now.Add(time.Minute))
			}
			f.now = f.now.Add(2 * time.Minute)
			f.chat.finishTurn(item.SessionID, turnDone)
			f.presence.states[testOwner+"|"+testProject] = true
			f.advance(t)
			f.advance(t)
			turns := 1
			if tc.reason == "" {
				turns = 2
			}
			if run := f.runState(t); run.PauseReason != tc.reason || len(f.scheduler.calls) != turns {
				t.Fatalf("run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
			}
		})
	}
}

// A Task that ran beside the canceled one and failed ends the item, but the next
// item is not paid for before the person continues.
func TestAFailureBesideTheCanceledTaskStartsNoOtherItem1444(t *testing.T) {
	for name, tc := range map[string]struct {
		canceledBy string
		reason     string
		turns      int
	}{
		"person":   {generation.FailureReasonCanceledByUser, assetlist.PauseUser, 1},
		"provider": {"", "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1, 3)
			f.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "道具"))
			f.advance(t)
			item := f.item(t, "aitem_1")
			turn, _ := f.chat.latest(item.SessionID)
			at := func(second time.Duration) *time.Time {
				value := turn.CreatedAt.Add(second * time.Second)
				return &value
			}
			f.now = *at(120)
			f.chat.tasks[item.SessionID] = []generation.Task{
				{ID: "task-stopped", State: generation.TaskCanceled, CreatedAt: *at(5), FinishedAt: at(60),
					Failure: &generation.Failure{Class: generation.FailureRejected, Reason: tc.canceledBy}},
				{ID: "task-failed", State: generation.TaskFailed, CreatedAt: *at(10), FinishedAt: at(20),
					Failure: &generation.Failure{Class: generation.FailureInvalidInput}},
			}
			f.chat.finishTurn(item.SessionID, turnDone)
			f.advance(t)
			f.advance(t)
			run := f.runState(t)
			if run.PauseReason != tc.reason || f.item(t, "aitem_1").State != assetlist.StateFailed || len(f.scheduler.calls) != tc.turns {
				t.Fatalf("run = %s/%s, item = %s, %d turns", run.Status, run.PauseReason, f.item(t, "aitem_1").State, len(f.scheduler.calls))
			}
		})
	}
}

// Leaving while a card waits beside the canceled Task does not hide the stop:
// once the card is refused the list waits for the person, and one continue is
// enough. An approved card, or a continue of theirs meanwhile, answers it.
func TestLeavingWithACardOpenDoesNotHideTheCanceledTask1444(t *testing.T) {
	for name, tc := range map[string]struct{ approved, continued, paused bool }{
		"card refused":              {paused: true},
		"card approved":             {approved: true},
		"continued by them earlier": {continued: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1, 5)
			approvals := &fakeApprovals{pending: map[string]bool{}}
			f.buildRunner(func(config *assetlistrunner.Config) {
				config.Approvals = approvals
				config.TurnCanceled = func(context.Context, string, string, string) (bool, error) { return !tc.approved, nil }
			})
			f.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"))
			f.advance(t)
			item := f.item(t, "aitem_1")
			step := func() { f.now = f.now.Add(time.Minute); f.advance(t) }
			present := func(value bool) { f.presence.states[testOwner+"|"+testProject] = value }
			byPerson := func(status, reason string) {
				f.now = f.now.Add(time.Minute)
				stored := f.runs.run(testOwner, testList)
				stored.Status, stored.PauseReason, stored.UpdatedAt = status, reason, f.now
			}

			approvals.pending[item.SessionID] = true
			f.chat.finishTurn(item.SessionID, turnDone)
			turns := f.chat.turns[item.SessionID]
			turns[len(turns)-1].EndReason = turnAwaitingApproval
			step()
			finished := f.now.Add(time.Second)
			f.chat.tasks[item.SessionID] = []generation.Task{{ID: "task-1", State: generation.TaskCanceled, CreatedAt: testNow, FinishedAt: &finished,
				Failure: &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}}}
			for range 2 {
				present(false)
				step()
				if run := f.runState(t); run.PauseReason != assetlist.PausePresence {
					t.Fatalf("away: run = %s/%s", run.Status, run.PauseReason)
				}
				present(true)
				step()
			}
			if tc.continued {
				byPerson(assetlist.RunPaused, assetlist.PauseUser)
				byPerson(assetlist.RunRunning, "")
			}
			approvals.pending[item.SessionID] = false
			step()
			step()
			run := f.runState(t)
			if tc.paused {
				if run.PauseReason != assetlist.PauseUser || len(f.scheduler.calls) != 1 {
					t.Fatalf("run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
				}
				byPerson(assetlist.RunRunning, "")
				step()
				run = f.runState(t)
			}
			if run.Status != assetlist.RunRunning || len(f.scheduler.calls) != 2 {
				t.Fatalf("run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
			}
		})
	}
}

// An item that stops at an approval card or at the step cap gives its slot back,
// but the next item is not paid for while the person's cancellation in it is
// unanswered. A card keeps the list running, or its step could not be approved;
// at the cap one continue goes on.
func TestABlockedItemWithACanceledTaskStartsNoOtherItem1444(t *testing.T) {
	for name, tc := range map[string]struct {
		capped, provider bool
		reason           string
	}{
		"card":              {},
		"cap":               {capped: true, reason: assetlist.PauseUser},
		"provider, at card": {provider: true},
		"provider, at cap":  {capped: true, provider: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, 1, 5)
			approvals, answered := &fakeApprovals{pending: map[string]bool{}}, false
			f.buildRunner(func(config *assetlistrunner.Config) {
				config.Approvals = approvals
				config.TurnCanceled = func(context.Context, string, string, string) (bool, error) { return !answered, nil }
			})
			f.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "道具"))
			f.advance(t)
			item := f.item(t, "aitem_1")
			step := func() { f.now = f.now.Add(time.Minute); f.advance(t) }
			finished := f.now.Add(time.Second)
			failure := &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}
			if tc.provider {
				failure.Reason = ""
			}
			f.chat.tasks[item.SessionID] = []generation.Task{{ID: "task-1", State: generation.TaskCanceled, CreatedAt: f.now, FinishedAt: &finished, Failure: failure}}
			f.chat.finishTurn(item.SessionID, turnDone)
			if tc.capped {
				f.stepCaps.reached[item.SessionID] = true
			} else {
				approvals.pending[item.SessionID] = true
				turns := f.chat.turns[item.SessionID]
				turns[len(turns)-1].EndReason = turnAwaitingApproval
			}
			step()
			step()
			want := 1
			if tc.provider {
				want = 2
			}
			if run := f.runState(t); run.PauseReason != tc.reason || len(f.scheduler.calls) != want {
				t.Fatalf("run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
			}
			if tc.provider {
				return
			}
			if tc.capped {
				f.now = f.now.Add(time.Minute)
				stored := f.runs.run(testOwner, testList)
				stored.Status, stored.PauseReason, stored.UpdatedAt = assetlist.RunRunning, "", f.now
			} else {
				answered, approvals.pending[item.SessionID] = true, false
			}
			step()
			if run := f.runState(t); run.Status != assetlist.RunRunning || len(f.scheduler.calls) != 2 {
				t.Fatalf("answered: run = %s/%s with %d turns", run.Status, run.PauseReason, len(f.scheduler.calls))
			}
		})
	}
}
