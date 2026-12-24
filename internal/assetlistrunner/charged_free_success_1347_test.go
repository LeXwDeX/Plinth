package assetlistrunner_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/assetlistrunner"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// addTask adds a Task created the given seconds into the session's newest turn.
func (chatService *fakeChat) addTask(sessionID string, second int, metered bool, state generation.TaskState, failure *generation.Failure) {
	turn, _ := chatService.latest(sessionID)
	chatService.nextID++
	chatService.tasks[sessionID] = append(chatService.tasks[sessionID], generation.Task{
		ID: generation.TaskID("task_1347_" + string(rune('a'+chatService.nextID))), State: state,
		CreatedAt: turn.CreatedAt.Add(time.Duration(second) * time.Second), Failure: failure,
		Offering: generation.Offering{ID: "meshy/meshy-7.1/text-to-3d", CreditsMetered: metered},
	})
}

// #1347: after a step that may have been charged, a step that bills nothing does
// not mean the Agent recovered: the item fails and the list waits for a person,
// who continues it in one step. A paid success and the free refetch of a lost
// result do answer it, and so does a new picture after one of an unmetered
// provider whose outcome was unknown.
func TestAdvanceFreeSuccessDoesNotAnswerAPossibleCharge1347(t *testing.T) {
	charged := &generation.Failure{Class: generation.FailureUpstreamUnavailable, Charged: true}
	timedOut := &generation.Failure{Class: generation.FailureTimedOut, ChargeUnconfirmed: true}
	unstored := &generation.Failure{Class: generation.FailureIntegrity}
	refused := &generation.Failure{Class: generation.FailureInvalidInput}
	for name, test := range map[string]struct {
		add    func(*fakeChat, string)
		paused bool
	}{
		"charged, free success": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, charged)
			c.addTask(s, 2, false, generation.TaskSucceeded, nil)
		}, true},
		"timed out, free success": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, timedOut)
			c.addTask(s, 2, false, generation.TaskSucceeded, nil)
		}, true},
		"charged, zero-price success": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, charged)
			c.addTask(s, 2, true, generation.TaskSucceeded, nil)
			tasks := c.tasks[s]
			tasks[len(tasks)-1].NativeQuote = &schema.NativeQuote{TotalAmount: "0"}
		}, true},
		"charged, free refusal": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, charged)
			c.addTask(s, 2, false, generation.TaskFailed, refused)
		}, true},
		"charged, paid refusal, free success": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, charged)
			c.addTask(s, 2, true, generation.TaskFailed, refused)
			c.addTask(s, 3, false, generation.TaskSucceeded, nil)
		}, true},
		"charged, paid success": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, charged)
			c.addTask(s, 2, true, generation.TaskSucceeded, nil)
		}, false},
		"lost, refetched": {func(c *fakeChat, s string) {
			c.addTask(s, 1, true, generation.TaskFailed, unstored)
			c.addTask(s, 2, false, generation.TaskSucceeded, nil)
		}, false},
		"unmetered unknown, made again": {func(c *fakeChat, s string) {
			c.addTask(s, 1, false, generation.TaskFailed, &generation.Failure{Class: generation.FailureSubmissionUnknown, Ambiguous: true})
			c.addTask(s, 2, false, generation.TaskSucceeded, nil)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t, 1, 3)
			fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "武器"))
			fixture.advance(t)
			first := fixture.item(t, "aitem_1")
			fixture.chat.finishTurn(first.SessionID, turnDone)
			test.add(fixture.chat, first.SessionID)
			fixture.advance(t)
			fixture.assertPaused1347(t, test.paused, "upstream_capacity")
		})
	}
}

// #1347: a possible charge of an earlier round that no turn end judged (the turn
// waited on a card or at the step cap) still pauses the list when the item runs
// out of rounds.
func TestAdvanceRoundLimitAfterAPossibleChargePausesTheList1347(t *testing.T) {
	for name, metered := range map[string]bool{"paid": true, "free": false} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t, 1, 2)
			fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "武器"))
			fixture.advance(t)
			first := fixture.item(t, "aitem_1")
			fixture.chat.finishTurn(first.SessionID, turnDone)
			fixture.advance(t) // round 2, the last one
			// Created before the last turn.
			fixture.chat.addTask(first.SessionID, -1, metered, generation.TaskFailed,
				&generation.Failure{Class: generation.FailureIntegrity})
			fixture.chat.finishTurn(first.SessionID, turnDone)
			fixture.advance(t)
			fixture.assertPaused1347(t, metered, "round_limit")
			if !metered {
				if first := fixture.item(t, "aitem_1"); first.StateReason != "round_limit" {
					t.Fatalf("first item = %s/%s", first.State, first.StateReason)
				}
			}
		})
	}
}

// #1360: the repeat of a step that may have been charged waits on a card. Once
// the person decided it, an approved repeat may still run (no terminal Task yet):
// the item continues in a new round instead of failing and pausing the list.
func TestAdvanceContinuesAfterTheCardOfAChargedRepeatIsDecided1360(t *testing.T) {
	for name, before := range map[string]func(*fakeChat, string){
		"repeat only": func(*fakeChat, string) {},
		"free success before the card": func(c *fakeChat, s string) {
			c.addTask(s, 2, false, generation.TaskSucceeded, nil)
		},
		"uncharged paid failure before the card": func(c *fakeChat, s string) {
			c.addTask(s, 2, true, generation.TaskFailed, &generation.Failure{Class: generation.FailureUpstreamUnavailable})
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t, 1, 3)
			approvals := &fakeApprovals{pending: map[string]bool{}}
			config := fixture.config
			config.Approvals = approvals
			fixture.runner = assetlistrunner.New(config)
			fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"))
			fixture.advance(t)
			first := fixture.item(t, "aitem_1")
			fixture.chat.finishTurn(first.SessionID, turnDone)
			turns := fixture.chat.turns[first.SessionID]
			turns[len(turns)-1].EndReason = turnAwaitingApproval
			fixture.chat.addTask(first.SessionID, 1, true, generation.TaskFailed,
				&generation.Failure{Class: generation.FailureTimedOut, ChargeUnconfirmed: true})
			before(fixture.chat, first.SessionID)
			approvals.pending[first.SessionID] = true
			fixture.advance(t)
			approvals.pending[first.SessionID] = false
			fixture.advance(t)
			if item, run := fixture.item(t, "aitem_1"), fixture.runState(t); item.State != assetlist.StateWorking ||
				item.WorkRound != 2 || run.Status != assetlist.RunRunning {
				t.Fatalf("item = %s/%s round %d run = %s; want round 2 of a running list",
					item.State, item.StateReason, item.WorkRound, run.Status)
			}
		})
	}
}

// #1360: a repeat approved on its card that then fails without a charge hides no
// earlier possible charge: whichever way the item fails, the list pauses before
// the next item is paid for.
func TestAdvanceUnchargedRepeatDoesNotHideAPossibleCharge1360(t *testing.T) {
	refused := &generation.Failure{Class: generation.FailureUpstreamUnavailable}
	for name, test := range map[string]struct {
		rounds int
		reason string
	}{"fails its round": {3, "upstream_capacity"}, "runs out of rounds": {2, "round_limit"}} {
		t.Run(name, func(t *testing.T) {
			fixture := newFixture(t, 1, test.rounds)
			fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "武器"))
			fixture.advance(t)
			first := fixture.item(t, "aitem_1")
			fixture.chat.addTask(first.SessionID, 1, true, generation.TaskFailed,
				&generation.Failure{Class: generation.FailureTimedOut, ChargeUnconfirmed: true})
			fixture.chat.finishTurn(first.SessionID, turnDone)
			turns := fixture.chat.turns[first.SessionID]
			turns[len(turns)-1].EndReason = turnAwaitingApproval
			fixture.chat.now = fixture.chat.now.Add(time.Minute)
			fixture.advance(t) // the card is decided: round 2
			if item := fixture.item(t, "aitem_1"); item.WorkRound != 2 {
				t.Fatalf("item = %s/%s round %d; want round 2", item.State, item.StateReason, item.WorkRound)
			}
			second := 1
			if test.reason == "round_limit" {
				second = -1 // the repeat was created before the last turn
			}
			fixture.chat.addTask(first.SessionID, second, true, generation.TaskFailed, refused)
			fixture.chat.finishTurn(first.SessionID, turnDone)
			fixture.advance(t)
			fixture.assertPaused1347(t, true, test.reason)
		})
	}
}

// #1347: an item the Agent already reported done only waits for its delivery; a
// charged attempt before the reported result does not fail it.
func TestAdvanceKeepsADoneReportAfterAPossibleCharge1347(t *testing.T) {
	fixture := newFixture(t, 1, 3)
	fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"), newItem("aitem_2", "武器"))
	fixture.advance(t)
	first := fixture.runs.item("aitem_1")
	fixture.chat.finishTurn(first.SessionID, turnDone)
	fixture.chat.addTask(first.SessionID, 1, true, generation.TaskFailed, &generation.Failure{Class: generation.FailureRejected, Charged: true})
	fixture.chat.addTask(first.SessionID, 2, false, generation.TaskSucceeded, nil)
	tasks := fixture.chat.tasks[first.SessionID]
	first.Result, first.DeliveryDeferred = json.RawMessage(`{"task_id":"`+string(tasks[1].ID)+`","assets":[]}`), true
	fixture.advance(t)
	if item, run := fixture.item(t, "aitem_1"), fixture.runState(t); item.State != assetlist.StateReview || run.Status != assetlist.RunRunning {
		t.Fatalf("item = %s/%s run = %s; want the reported item in review", item.State, item.StateReason, run.Status)
	}
}

func (fixture *fixture) assertPaused1347(t *testing.T, paused bool, reason string) {
	t.Helper()
	run, first, second := fixture.runState(t), fixture.item(t, "aitem_1"), fixture.item(t, "aitem_2")
	if !paused {
		if run.Status != assetlist.RunRunning {
			t.Fatalf("run = %s/%s; want running", run.Status, run.PauseReason)
		}
		return
	}
	if run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseFailure ||
		first.State != assetlist.StateFailed || first.StateReason != reason || second.State != assetlist.StateTodo {
		t.Fatalf("run = %s/%s, first = %s/%s, second = %s; want the list paused before the second item",
			run.Status, run.PauseReason, first.State, first.StateReason, second.State)
	}
}
