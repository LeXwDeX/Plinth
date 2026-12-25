package assetlistrunner_test

import (
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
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

// The stop also holds when a Task that was already running ended after it, or
// when an earlier attempt of the turn had failed; a paid step approved since
// answers it.
func TestTheListWaitsWhateverRanBesideTheCanceledTask1444(t *testing.T) {
	refused := &generation.Failure{Class: generation.FailureInvalidInput}
	metered, free := generation.Offering{CreditsMetered: true}, generation.Offering{Cost: &schema.CostDeclaration{}}
	for name, tc := range map[string]struct {
		state          generation.TaskState
		failure        *generation.Failure
		offering       generation.Offering
		created, ended time.Duration
		paused         bool
	}{
		"parallel success ended later": {generation.TaskSucceeded, nil, metered, 1, 90, true},
		"free step after":              {generation.TaskSucceeded, nil, free, 70, 90, true},
		"failed attempt before":        {generation.TaskFailed, refused, metered, 1, 2, true},
		"paid step approved after":     {generation.TaskSucceeded, nil, metered, 70, 90, false},
		"paid picture approved after":  {generation.TaskSucceeded, nil, generation.Offering{EstimatedCredits: 6}, 70, 90, false},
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
