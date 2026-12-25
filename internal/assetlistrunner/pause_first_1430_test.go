package assetlistrunner_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/assetlistrunner"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// interruptedRuns refuses the next pause or the next item result once, the way
// a database error or a process that stops between the two writes does.
type interruptedRuns struct {
	*fakeRuns
	pause, finish error
}

func (runs *interruptedRuns) UpdateRunStatus(ctx context.Context, ownerID, listID, from, to, reason string, at time.Time) (assetlist.Run, error) {
	if err := runs.pause; err != nil && to == assetlist.RunPaused {
		runs.pause = nil
		return assetlist.Run{}, err
	}
	return runs.fakeRuns.UpdateRunStatus(ctx, ownerID, listID, from, to, reason, at)
}

func (runs *interruptedRuns) FinishItem(ctx context.Context, input assetlist.FinishItemInput) (assetlist.Item, error) {
	if err := runs.finish; err != nil {
		runs.finish = nil
		return assetlist.Item{}, err
	}
	return runs.fakeRuns.FinishItem(ctx, input)
}

// #1430: a failure the person must decide on pauses the list before the item is
// recorded failed, so an interruption between the two writes never lets the list
// pay for the next item, and the item still ends failed with its reason.
func TestAdvanceInterruptedFailureNeverPaysForTheNextItem1430(t *testing.T) {
	broken := errors.New("database is locked")
	for name, arrange := range map[string]func(*interruptedRuns){
		"pause not written":  func(runs *interruptedRuns) { runs.pause = broken },
		"result not written": func(runs *interruptedRuns) { runs.finish = broken },
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t, 1, 3)
			runs := &interruptedRuns{fakeRuns: fixture.runs}
			restart := func() {
				fixture.buildRunner(func(config *assetlistrunner.Config) { config.Runs = runs })
			}
			restart()
			fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "武器"))
			fixture.advance(t)
			first := fixture.item(t, "aitem_1")
			fixture.chat.addTask(first.SessionID, 1, true, generation.TaskFailed,
				&generation.Failure{Class: generation.FailureUpstreamUnavailable, Charged: true})
			fixture.chat.finishTurn(first.SessionID, turnDone)

			arrange(runs)
			if err := fixture.runner.Advance(context.Background()); !errors.Is(err, broken) {
				t.Fatalf("interrupted tick = %v; want the write error", err)
			}
			restart()
			fixture.advance(t)
			if second := fixture.item(t, "aitem_2"); second.State != assetlist.StateTodo || len(fixture.scheduler.calls) != 1 {
				t.Fatalf("second item = %s with %d turns; want nothing started after the interruption", second.State, len(fixture.scheduler.calls))
			}
			if run := fixture.runs.run(testOwner, testList); fixture.item(t, "aitem_1").State == assetlist.StateWorking {
				// Paused with the result still open: one resume records it.
				if run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseFailure {
					t.Fatalf("run = %s/%s; want paused by the failure", run.Status, run.PauseReason)
				}
				run.Status, run.PauseReason = assetlist.RunRunning, assetlist.PauseNone
				fixture.advance(t)
			}
			fixture.assertPaused1347(t, true, "upstream_capacity")
			if len(fixture.scheduler.calls) != 1 {
				t.Fatalf("turns = %d; want the failed item not made again", len(fixture.scheduler.calls))
			}
		})
	}
}

// #1430: the second failure in a row with one cause keeps its pause when that
// write is refused once.
func TestAdvanceInterruptedStreakPauseIsRetried1430(t *testing.T) {
	fixture := newFixture(t, 1, 3)
	runs := &interruptedRuns{fakeRuns: fixture.runs}
	fixture.buildRunner(func(config *assetlistrunner.Config) { config.Runs = runs })
	fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "a"), newItem("aitem_2", "b"), newItem("aitem_3", "c"))
	fixture.advance(t)
	for _, id := range []string{"aitem_1", "aitem_2"} {
		item := fixture.item(t, id)
		fixture.chat.failTask(item.SessionID, generation.FailureInvalidInput, false, false)
		fixture.chat.finishTurn(item.SessionID, turnDone)
		if id == "aitem_2" {
			runs.pause = errors.New("database is locked")
			_ = fixture.runner.Advance(context.Background())
		}
		fixture.advance(t)
	}
	if run := fixture.runState(t); run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseFailure ||
		fixture.item(t, "aitem_2").State != assetlist.StateFailed || fixture.item(t, "aitem_3").State != assetlist.StateTodo {
		t.Fatalf("run = %s/%s, items = %s, %s; want paused before the third item", run.Status, run.PauseReason,
			fixture.item(t, "aitem_2").State, fixture.item(t, "aitem_3").State)
	}
}

// #1430: an item at its 3D step cap that may have been charged pauses the list
// at once. The item keeps its step-cap block; one resume goes on, and the same
// charge does not stop the list a second time.
func TestAdvanceStepCapAfterAPossibleChargePausesTheList1430(t *testing.T) {
	for name, second := range map[string]int{"this round": 1, "an earlier round": -1} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t, 1, 5)
			fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "武器"))
			fixture.advance(t)
			first := fixture.item(t, "aitem_1")
			fixture.chat.addTask(first.SessionID, second, true, generation.TaskFailed,
				&generation.Failure{Class: generation.FailureTimedOut, ChargeUnconfirmed: true})
			fixture.chat.finishTurn(first.SessionID, turnDone)
			fixture.stepCaps.reached[first.SessionID] = true
			fixture.advance(t)
			fixture.advance(t)

			run := fixture.runs.run(testOwner, testList)
			item := fixture.item(t, "aitem_1")
			if run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseFailure ||
				item.State != assetlist.StateWorking || item.Block != assetlist.BlockStepCap ||
				fixture.item(t, "aitem_2").State != assetlist.StateTodo {
				t.Fatalf("run = %s/%s, first = %s/%q, second = %s; want the list paused before the second item",
					run.Status, run.PauseReason, item.State, item.Block, fixture.item(t, "aitem_2").State)
			}

			// The person continues, which clears the block (Service.ControlRun).
			run.Status, run.PauseReason = assetlist.RunRunning, assetlist.PauseNone
			fixture.runs.item("aitem_1").Block = assetlist.BlockNone
			fixture.chat.now = fixture.chat.now.Add(time.Minute)
			fixture.advance(t)
			fixture.chat.finishTurn(first.SessionID, turnDone)
			fixture.advance(t)
			if run.Status != assetlist.RunRunning || fixture.item(t, "aitem_1").Block != assetlist.BlockStepCap ||
				fixture.item(t, "aitem_2").State != assetlist.StateWorking {
				t.Fatalf("run = %s/%s, second = %s; want the second item started after one resume",
					run.Status, run.PauseReason, fixture.item(t, "aitem_2").State)
			}
		})
	}
}
