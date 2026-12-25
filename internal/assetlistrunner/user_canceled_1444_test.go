package assetlistrunner_test

import (
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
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
