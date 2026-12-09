package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// #978: a three-view card of a turn that ended (not stopped) stays the session's
// oldest pending skill grant until the sweep denies it, which used to hide the
// next card for up to one sweep interval: the read found nothing and the
// approval answered 409. The oldest card whose turn can still answer is the one
// the consent endpoints serve.
func TestEndedTurnThreeViewCardDoesNotHideTheNextOneBeforeTheSweep(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	runtime := w.skillRuntime(t)
	asset := uploadSkillSource(t, w.handler, w.cookie)
	ctx := context.Background()

	firstTurn := w.startChatTurn(t, "three views of a knight")
	_, first := w.threeViewCard(t, runtime, asset, "card-first-978", firstTurn)
	if err := w.state.chat.FinishTurn(ctx, firstTurn, false); err != nil {
		t.Fatal(err)
	}
	secondTurn := w.startChatTurn(t, "three views again")
	secondRun, second := w.threeViewCard(t, runtime, asset, "card-second-978", secondTurn)

	consent := w.consentBody(t)
	if consent["consent_request_id"] != second {
		t.Fatalf("the consent read shows %v, want the new card %s: %v", consent["consent_request_id"], second, consent)
	}
	if pending, _ := consent["consent_pending"].(map[string]any); pending["run_id"] != secondRun {
		t.Fatalf("consent projection = %v, want run %s", pending, secondRun)
	}
	if response := w.consent(t, first, true); response.Code != http.StatusConflict {
		t.Fatalf("approving the ended turn's card: %d %s, want 409", response.Code, response.Body.String())
	}
	approved := w.consent(t, second, true)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"approved":true`) {
		t.Fatalf("approving the new card: %d %s", approved.Code, approved.Body.String())
	}
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", second); err != nil || stored.Status != executiongrant.Approved {
		t.Fatalf("new card = %+v err=%v", stored, err)
	}
	// The ended turn's card is left to the sweep, not decided here.
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", first); err != nil || stored.Status != executiongrant.Pending {
		t.Fatalf("ended turn's card = %+v err=%v, want it left pending for the sweep", stored, err)
	}
}

// #978 (from #981): a running turn's Agent approval that a person already
// answered (approved, not yet bound to a Task: a short window) no longer takes a
// decision, so it must not hide a person's pending skill card behind it: the
// read serves the card and the approval lands instead of answering 409.
func TestApprovedAgentOperationDoesNotHideAPersonsPendingThreeViewCard(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	ctx := context.Background()
	_, agentCard := w.inTurnApproval(t, "call-approved-978", "chair")
	if approved := w.consent(t, agentCard.RequestID, true); approved.Code != http.StatusOK {
		t.Fatalf("approving the Agent card: %d %s", approved.Code, approved.Body.String())
	}
	card := w.humanCard(t)

	if consent := w.consentBody(t); consent["consent_request_id"] != card || consent["consent_decision"] != "pending" {
		t.Fatalf("consent read = %v, want the person's card %s", consent, card)
	}
	approved := w.consent(t, card, true)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"approved":true`) {
		t.Fatalf("approving the person's card: %d %s", approved.Code, approved.Body.String())
	}
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", card); err != nil || stored.Status != executiongrant.Approved {
		t.Fatalf("person's card = %+v err=%v, want it approved", stored, err)
	}
}

// Without a person's card pending, the approved Agent operation is still what the
// read reports: the panel collapses its dialog on that projection.
func TestApprovedAgentOperationIsStillReportedWhenNoCardWaits(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	_, agentCard := w.inTurnApproval(t, "call-approved-alone-978", "chair")
	if approved := w.consent(t, agentCard.RequestID, true); approved.Code != http.StatusOK {
		t.Fatalf("approving the Agent card: %d %s", approved.Code, approved.Body.String())
	}
	consent := w.consentBody(t)
	if consent["consent_request_id"] != agentCard.RequestID || consent["consent_decision"] != "approved" ||
		consent["consent_approved"] != true {
		t.Fatalf("consent read = %v, want the approved Agent operation", consent)
	}
}
