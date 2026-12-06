package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// #909: a three-view card is a pending Agent grant of a turn that is suspended
// waiting for it. Deciding it through the task API (not the Agent consent
// route) has to wake that turn at once, or it only resumes when the consent
// wait times out (about two minutes) and the approved step is submitted then.
func TestTaskGrantDecisionWakesTheTurnSuspendedOnAThreeViewCard(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		decision, status string
	}{
		{"approve", string(executiongrant.Approved)},
		{"deny", string(executiongrant.Denied)},
	} {
		t.Run(test.decision, func(t *testing.T) {
			t.Parallel()
			scheduler := &recordingChatScheduler{}
			w := pendingApprovalBrowsersWithScheduler(t, nil, nil, scheduler)
			asset := uploadSkillSource(t, w.handler, w.cookie)
			turn := w.startChatTurn(t, "three views of a knight")
			_, card := w.threeViewCard(t, w.skillRuntime(t), asset, "card-"+test.decision, turn)
			if len(scheduler.resumed) != 0 {
				t.Fatalf("raising the card woke the turn: %v", scheduler.resumed)
			}

			response := w.decide(t, w.cookie, card, test.decision)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"`+test.status+`"`) {
				t.Fatalf("%s: %d %s", test.decision, response.Code, response.Body.String())
			}
			if want := "owner-a/" + w.sessionID; len(scheduler.resumed) != 1 || scheduler.resumed[0] != want {
				t.Fatalf("woken turns after %s = %v, want [%s]", test.decision, scheduler.resumed, want)
			}
		})
	}
}

// #909: an Agent operation's own card (a model step the turn waits for) is the
// same kind of grant and is woken the same way.
func TestTaskGrantDecisionWakesTheTurnSuspendedOnAnAgentStep(t *testing.T) {
	t.Parallel()
	scheduler := &recordingChatScheduler{}
	w := pendingApprovalBrowsersWithScheduler(t, nil, nil, scheduler)
	_, grant := w.inTurnApproval(t, "call-wake", "chair")

	response := w.decide(t, w.cookie, grant.RequestID, "approve")
	if response.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", response.Code, response.Body.String())
	}
	if want := "owner-a/" + w.sessionID; len(scheduler.resumed) != 1 || scheduler.resumed[0] != want {
		t.Fatalf("woken turns = %v, want [%s]", scheduler.resumed, want)
	}
}

// #909: a card whose turn already ended has no turn waiting for it. Deciding it
// must not wake the session's later turn, which may be suspended on a card of
// its own (or leave that turn a wake token that fires its next wait at once).
func TestTaskGrantDecisionDoesNotWakeALaterTurnForAnEndedTurnsCard(t *testing.T) {
	t.Parallel()
	scheduler := &recordingChatScheduler{}
	w := pendingApprovalBrowsersWithScheduler(t, nil, nil, scheduler)
	runtime := w.skillRuntime(t)
	asset := uploadSkillSource(t, w.handler, w.cookie)
	firstTurn := w.startChatTurn(t, "three views of a knight")
	_, card := w.threeViewCard(t, runtime, asset, "card-ended", firstTurn)
	if err := w.state.chat.FinishTurn(context.Background(), firstTurn, false); err != nil {
		t.Fatal(err)
	}
	w.startChatTurn(t, "something else")

	if response := w.decide(t, w.cookie, card, "deny"); response.Code != http.StatusOK {
		t.Fatalf("deny the ended turn's card: %d %s", response.Code, response.Body.String())
	}
	if len(scheduler.resumed) != 0 {
		t.Fatalf("deciding an ended turn's card woke %v", scheduler.resumed)
	}
}

// #909: a refused decision (another owner's card) changes nothing, so it wakes
// nobody; and an approval whose turn already ended is submitted by the
// pending-approval service, with no turn left to wake.
func TestTaskGrantDecisionWakesOnlyWhenADecisionWasWritten(t *testing.T) {
	t.Parallel()
	scheduler := &recordingChatScheduler{}
	w := pendingApprovalBrowsersWithScheduler(t, nil, nil, scheduler)
	asset := uploadSkillSource(t, w.handler, w.cookie)
	turn := w.startChatTurn(t, "three views of a knight")
	_, card := w.threeViewCard(t, w.skillRuntime(t), asset, "card-foreign", turn)

	foreign := w.decide(t, w.other, card, "approve")
	if foreign.Code == http.StatusOK {
		t.Fatalf("another owner decided the card: %d %s", foreign.Code, foreign.Body.String())
	}
	if len(scheduler.resumed) != 0 {
		t.Fatalf("a refused decision woke %v", scheduler.resumed)
	}
	stored, err := w.state.repository.GetExecutionGrant(context.Background(), "owner-a", card)
	if err != nil || stored.Status != executiongrant.Pending {
		t.Fatalf("card = %+v err=%v, want still pending", stored, err)
	}

	// The session is busy with the card's turn, so the detached approval lives
	// in a world of its own.
	detachedWorld := pendingApprovalBrowsersWithScheduler(t, nil, nil, scheduler)
	_, detachedGrant := detachedWorld.detachedApproval(t, "call-detached", "lamp")
	if response := detachedWorld.decide(t, detachedWorld.cookie, detachedGrant.RequestID, "approve"); response.Code != http.StatusOK {
		t.Fatalf("detached approve: %d %s", response.Code, response.Body.String())
	}
	if len(scheduler.resumed) != 0 {
		t.Fatalf("a detached approval woke %v", scheduler.resumed)
	}
}
