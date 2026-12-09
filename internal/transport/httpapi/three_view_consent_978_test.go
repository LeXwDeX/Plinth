package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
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

// raceDeniesOnFirstRead decides the card first as the sweep would (denied as
// expired) the first time the API reads it: after the consent endpoint listed
// the session's pending cards, before it read this one (#978).
func (w pendingApprovalWorld) raceDeniesOnFirstRead(t *testing.T, first string) {
	t.Helper()
	var denied sync.Once
	hook := func(requestID string) {
		if requestID != first {
			return
		}
		denied.Do(func() {
			if _, err := w.state.repository.DecideExecutionGrant(context.Background(), "owner-a", first,
				executiongrant.ExpiredActor, executiongrant.Deny); err != nil {
				t.Errorf("deny the first card: %v", err)
			}
		})
	}
	w.state.beforeGrantRead.Store(&hook)
	t.Cleanup(func() { w.state.beforeGrantRead.Store(nil) })
}

// twoCardsFirstEnded is an ended turn's three-view card followed by a running
// turn's card, both pending.
func (w pendingApprovalWorld) twoCardsFirstEnded(t *testing.T, key string) (string, string) {
	t.Helper()
	runtime := w.skillRuntime(t)
	asset := uploadSkillSource(t, w.handler, w.cookie)
	firstTurn := w.startChatTurn(t, "three views of a knight")
	_, first := w.threeViewCard(t, runtime, asset, "card-first-"+key, firstTurn)
	if err := w.state.chat.FinishTurn(context.Background(), firstTurn, false); err != nil {
		t.Fatal(err)
	}
	secondTurn := w.startChatTurn(t, "three views again")
	_, second := w.threeViewCard(t, runtime, asset, "card-second-"+key, secondTurn)
	return first, second
}

// #978: a card the consent endpoint listed as pending can be decided before the
// endpoint reads it (the sweep denying an ended turn's card, or a decision on
// another page). That card is no longer a candidate: the read passes over it
// instead of answering 500, and serves the next card.
func TestConsentReadPassesOverACardDecidedAfterTheListIsRead(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	ctx := context.Background()
	first, second := w.twoCardsFirstEnded(t, "race-get-978")
	w.raceDeniesOnFirstRead(t, first)

	consent := w.consentBody(t)
	if consent["consent_request_id"] != second {
		t.Fatalf("the consent read shows %v, want the next card %s: %v", consent["consent_request_id"], second, consent)
	}
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", first); err != nil || stored.Status != executiongrant.Denied {
		t.Fatalf("first card = %+v err=%v, want it denied during the read", stored, err)
	}
}

// The same race on the approval: the card is decided between the list and the
// read inside PUT, and the person's answer to the next card still lands.
func TestConsentApprovalPassesOverACardDecidedAfterTheListIsRead(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	ctx := context.Background()
	first, second := w.twoCardsFirstEnded(t, "race-put-978")
	w.raceDeniesOnFirstRead(t, first)

	approved := w.consent(t, second, true)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"approved":true`) {
		t.Fatalf("approving the next card: %d %s", approved.Code, approved.Body.String())
	}
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", second); err != nil || stored.Status != executiongrant.Approved {
		t.Fatalf("next card = %+v err=%v", stored, err)
	}
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", first); err != nil || stored.Status != executiongrant.Denied {
		t.Fatalf("first card = %+v err=%v, want it denied during the approval", stored, err)
	}
}

// breaksCard makes the API read the card as an Agent card with no trigger turn,
// an identity the consent endpoint cannot trust (#978).
func (w pendingApprovalWorld) breaksCard(t *testing.T, requestID string) {
	t.Helper()
	hook := func(grant *executiongrant.Grant) {
		if grant.RequestID == requestID {
			grant.TriggerTurnID = ""
		}
	}
	w.state.afterGrantRead.Store(&hook)
	t.Cleanup(func() { w.state.afterGrantRead.Store(nil) })
}

// #978: as PendingGrants reads it, only the oldest card's broken identity is a
// conflict. A broken card behind an ended turn's card the read passes over ends
// the search: the session's consent answers no card instead of 500.
func TestConsentReadStopsAtABrokenCardBehindAnEndedTurnsCard(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	first, second := w.twoCardsFirstEnded(t, "broken-later-978")
	w.breaksCard(t, second)

	consent := w.consentBody(t)
	if consent["consent_request_id"] == second || consent["consent_request_id"] == first {
		t.Fatalf("the consent read shows %v, want no card: %v", consent["consent_request_id"], consent)
	}
}

// The oldest card's broken identity is still a conflict.
func TestConsentReadReportsABrokenOldestCard(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	first, _ := w.twoCardsFirstEnded(t, "broken-oldest-978")
	w.breaksCard(t, first)

	response := grantTestRequest(t, w.handler, w.cookie, http.MethodGet, "/api/v1/agent/consent?scope="+w.sessionID, "", "")
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("consent read with a broken oldest card: %d %s, want 500", response.Code, response.Body.String())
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
