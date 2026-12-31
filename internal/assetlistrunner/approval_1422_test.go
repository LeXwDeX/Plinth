package assetlistrunner_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/assetlistrunner"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// approvalFixture is a running two-item list whose first item waits on the
// approval card its first turn ended on. It returns the item and that turn.
func approvalFixture(t *testing.T) (*fixture, *fakeApprovals, assetlist.Item) {
	t.Helper()
	fixture := newFixture(t, 1, 3)
	approvals := &fakeApprovals{pending: map[string]bool{}, running: map[string]bool{},
		refused: map[string]assetlist.ApprovalRefusal{}}
	fixture.lists.sourceSessionID = "ses_list"
	fixture.chat.sessions["ses_list"] = chat.Session{ID: "ses_list", OwnerID: testOwner}
	fixture.config.Approvals = approvals
	fixture.config.Schema.Messages.RunPausedApprovalDenied = "refused {name} of {title}"
	fixture.config.Schema.Messages.RunPausedApprovalExpired = "expired {name} of {title}"
	fixture.buildRunner(nil)
	fixture.seedRun(assetlist.RunRunning, newItem("aitem_1", "角色"))
	fixture.advance(t)
	item := fixture.item(t, "aitem_1")
	fixture.chat.finishTurn(item.SessionID, turnDone)
	turns := fixture.chat.turns[item.SessionID]
	turns[len(turns)-1].EndReason = turnAwaitingApproval
	approvals.pending[item.SessionID] = true
	fixture.advance(t)
	return fixture, approvals, fixture.item(t, "aitem_1")
}

// #1422: after the person approved the step, the item opens no turn until that
// step is over, so nothing can submit it a second time beside it.
func TestAnApprovedStepHoldsItsItemUntilItIsOver1422(t *testing.T) {
	fixture, approvals, item := approvalFixture(t)
	approvals.pending[item.SessionID], approvals.running[item.SessionID] = false, true
	for range 3 {
		fixture.now = fixture.now.Add(time.Minute)
		fixture.advance(t)
	}
	if turns := len(fixture.chat.turns[item.SessionID]); turns != 1 {
		t.Fatalf("turns beside the running approved step = %d; want 1", turns)
	}
	if run := fixture.runs.runs[0]; run.Status != assetlist.RunRunning {
		t.Fatalf("run = %+v; want still running", run)
	}
	approvals.running[item.SessionID] = false
	fixture.advance(t)
	if turns := len(fixture.chat.turns[item.SessionID]); turns != 2 {
		t.Fatalf("turns after the approved step = %d; want the next round", turns)
	}
}

// #1422: a refused or expired card pauses the list with its reason instead of
// asking again, and one resume goes on with the same item, even across a restart
// and in the item's last round.
func TestARefusedApprovalPausesTheListUntilItIsResumed1422(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		refusal assetlist.ApprovalRefusal
		want    string
	}{
		{"denied", assetlist.ApprovalRefusal{}, "refused 角色 of List"},
		{"expired", assetlist.ApprovalRefusal{Expired: true}, "expired 角色 of List"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, approvals, item := approvalFixture(t)
			fixture.runs.items[0].WorkRound = 3
			fixture.now = fixture.now.Add(time.Minute)
			scenario.refusal.At = fixture.now
			approvals.pending[item.SessionID] = false
			approvals.refused[item.LastTurnMessageID] = scenario.refusal
			fixture.now = fixture.now.Add(time.Second)
			for range 2 {
				fixture.advance(t)
			}
			run := fixture.runs.run(testOwner, testList)
			if run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseUser {
				t.Fatalf("run = %+v; want paused as the person's", run)
			}
			if turns := len(fixture.chat.turns[item.SessionID]); turns != 1 {
				t.Fatalf("turns = %d; want no new one", turns)
			}
			if len(fixture.chat.messages) != 1 {
				t.Fatalf("messages = %+v; want one", fixture.chat.messages)
			}
			for _, message := range fixture.chat.messages {
				if message.SessionID != "ses_list" || strings.TrimSpace(message.Content) != scenario.want {
					t.Fatalf("message = %+v; want %q in the list's session", message, scenario.want)
				}
			}
			fixture.now = fixture.now.Add(time.Minute)
			run.Status, run.PauseReason, run.UpdatedAt = assetlist.RunRunning, "", fixture.now
			fixture.runner = assetlistrunner.New(fixture.config)
			fixture.advance(t)
			if run := fixture.runs.runs[0]; run.Status != assetlist.RunRunning || len(fixture.chat.turns[item.SessionID]) != 2 {
				t.Fatalf("run = %+v, turns = %d; want one resume to open the next turn", run, len(fixture.chat.turns[item.SessionID]))
			}
		})
	}
}

// #1422: a person who refused the card while the list was paused and then
// resumed it is not asked to resume twice.
func TestResumingAfterARefusalNeedsOneStep1422(t *testing.T) {
	fixture, approvals, item := approvalFixture(t)
	approvals.pending[item.SessionID] = false
	approvals.refused[item.LastTurnMessageID] = assetlist.ApprovalRefusal{At: fixture.now.Add(time.Minute)}
	fixture.now = fixture.now.Add(2 * time.Minute)
	fixture.runs.runs[0].UpdatedAt = fixture.now
	fixture.advance(t)
	if run := fixture.runs.runs[0]; run.Status != assetlist.RunRunning || len(fixture.chat.turns[item.SessionID]) != 2 {
		t.Fatalf("run = %+v, turns = %d; want the item continued", run, len(fixture.chat.turns[item.SessionID]))
	}
}

// approvedMeanwhile approves the card right before the runner asks for it.
type approvedMeanwhile struct{ *fakeApprovals }

func (approvals approvedMeanwhile) PendingApproval(_ context.Context, _, sessionID string) (bool, error) {
	approvals.running[sessionID] = true
	return false, nil
}

// #1422: a card approved while the runner judges its turn holds the item too.
func TestAnApprovalDuringTheTickOpensNoTurn1422(t *testing.T) {
	fixture, approvals, item := approvalFixture(t)
	fixture.runs.items[0].Block = assetlist.BlockNone
	fixture.config.Approvals = approvedMeanwhile{approvals}
	fixture.runner = assetlistrunner.New(fixture.config)
	fixture.advance(t)
	if turns := len(fixture.chat.turns[item.SessionID]); turns != 1 {
		t.Fatalf("turns beside the step just approved = %d; want 1", turns)
	}
}

// #1422: an item that already reported done needs no other turn, so refusing a
// card of its last turn neither pauses the list nor makes the item again.
func TestARefusedCardOfAReportedItemPausesNothing1422(t *testing.T) {
	fixture, approvals, item := approvalFixture(t)
	fixture.chat.tasks[item.SessionID] = []generation.Task{{ID: "task_done", State: generation.TaskSucceeded}}
	fixture.runs.items[0].Result = json.RawMessage(`{"task_id":"task_done"}`)
	fixture.runs.items[0].DeliveryDeferred = true
	approvals.pending[item.SessionID] = false
	approvals.refused[item.LastTurnMessageID] = assetlist.ApprovalRefusal{At: fixture.now.Add(time.Second)}
	fixture.now = fixture.now.Add(time.Minute)
	fixture.advance(t)
	if run := fixture.runs.runs[0]; run.Status == assetlist.RunPaused || len(fixture.chat.turns[item.SessionID]) != 1 {
		t.Fatalf("run = %+v, turns = %d; want no pause and no turn", run, len(fixture.chat.turns[item.SessionID]))
	}
	if got := fixture.item(t, "aitem_1"); got.State != assetlist.StateReview {
		t.Fatalf("item = %+v; want it in review", got)
	}
}
