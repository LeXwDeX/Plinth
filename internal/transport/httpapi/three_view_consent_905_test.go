package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// humanCard prepares the run's front view and leaves it as a person's own start
// that the policy did not approve (the approval window point): a pending
// HumanBrowser skill grant, which has no turn of its own.
func (w threeViewWorld) humanCard(t *testing.T) string {
	t.Helper()
	prepare := grantTestRequest(t, w.handler, w.cookie, http.MethodPost,
		"/api/v1/skill-runs/"+w.runID+"/steps/front", `{"action":"prepare"}`, "")
	if prepare.Code != http.StatusOK {
		t.Fatalf("prepare: %d %s", prepare.Code, prepare.Body.String())
	}
	person := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	_, grant, err := w.skillRuntime(t).RequestGrant(context.Background(), person, w.runID, "front")
	if err != nil || grant.Status != executiongrant.Pending || grant.AgentOriginated() {
		t.Fatalf("person's card = %+v err=%v", grant, err)
	}
	return grant.RequestID
}

// #905: the panel's wording for a view a person started that waits on the window
// point sends the person to the approval card in the chat. The consent endpoints
// serve that card without a live turn, so a person's pending skill grant can be
// read and approved after the turn has ended.
func TestPersonsPendingThreeViewCardIsServedByTheConsentEndpointsWithoutATurn(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	card := w.humanCard(t)
	if front := w.groups(t, w.sessionID)[0].slot(t, "front"); front.Status != "awaiting_approval" || front.RequestID != card {
		t.Fatalf("front slot = %+v, want awaiting approval on %s", front, card)
	}
	if consent := w.consentBody(t); consent["consent_request_id"] != card || consent["consent_decision"] != "pending" {
		t.Fatalf("consent read = %v, want the person's card %s", consent, card)
	}
	approved := w.consent(t, card, true)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"approved":true`) {
		t.Fatalf("approving the person's card: %d %s", approved.Code, approved.Body.String())
	}
	stored, err := w.state.repository.GetExecutionGrant(context.Background(), "owner-a", card)
	if err != nil || stored.Status != executiongrant.Approved {
		t.Fatalf("person's card = %+v err=%v", stored, err)
	}
}

// #975: the consent endpoints look at the session's latest Agent generation
// operation first. An operation whose grant was refused earlier (denied, so
// settled) is skipped, so it does not hide the person's pending skill grant
// behind it: after that turn is over, the read still serves the card the panel
// points to and the approval still lands.
func TestRefusedAgentOperationDoesNotHideAPersonsPendingThreeViewCard(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	ctx := context.Background()
	operation, agentCard := w.inTurnApproval(t, "call-refused", "chair")
	if refused := w.consent(t, agentCard.RequestID, false); refused.Code != http.StatusOK {
		t.Fatalf("refusing the Agent card: %d %s", refused.Code, refused.Body.String())
	}
	if err := w.state.chat.FinishTurn(ctx, operation.AssistantMessageID, false); err != nil {
		t.Fatal(err)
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
	// The refused Agent grant stays refused: skipping it does not reopen it.
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", agentCard.RequestID); err != nil || stored.Status != executiongrant.Denied {
		t.Fatalf("refused Agent grant = %+v err=%v, want it still denied", stored, err)
	}
}

// #975: an Agent operation that is not denied but can no longer take a decision
// here (its card was detached to the pending-approvals list and its turn is
// over) does not hide the person's pending skill grant either.
func TestDetachedAgentOperationDoesNotHideAPersonsPendingThreeViewCard(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	ctx := context.Background()
	operation, agentCard := w.inTurnApproval(t, "call-detached", "chair")
	if _, detached, err := w.state.repository.DetachAgentOperation(ctx, operation); err != nil || !detached {
		t.Fatalf("detach: %v %v", detached, err)
	}
	if err := w.state.chat.FinishTurn(ctx, operation.AssistantMessageID, false); err != nil {
		t.Fatal(err)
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
	// The detached Agent card is left to the pending-approvals list.
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", agentCard.RequestID); err != nil || stored.Status != executiongrant.Pending {
		t.Fatalf("detached Agent grant = %+v err=%v, want it still pending", stored, err)
	}
}

// #975: an Agent operation that is neither denied nor detached, whose turn is
// over before the sweep settles its grant, takes no decision here and does not
// hide the person's pending skill grant either: the read serves the person's
// card and the approval lands instead of answering 409.
func TestEndedTurnAgentOperationDoesNotHideAPersonsPendingThreeViewCard(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	ctx := context.Background()
	operation, agentCard := w.inTurnApproval(t, "call-ended", "chair")
	if err := w.state.chat.FinishTurn(ctx, operation.AssistantMessageID, false); err != nil {
		t.Fatal(err)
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
	// The ended turn's Agent grant is left for the sweep, not decided here.
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", agentCard.RequestID); err != nil || stored.Status != executiongrant.Pending {
		t.Fatalf("ended-turn Agent grant = %+v err=%v, want it still pending", stored, err)
	}
}

// #975: while a detached Agent card's turn still streams its closing text, the
// read and the approval agree: the read serves the person's pending card, and
// approving that card lands instead of answering 409 against the detached one.
func TestDetachedAgentOperationInARunningTurnDoesNotHideAPersonsPendingThreeViewCard(t *testing.T) {
	t.Parallel()
	w := newThreeViewWorld(t)
	ctx := context.Background()
	_, agentCard := w.detachedApprovalInRunningTurn(t, "call-detached-running", "chair")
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
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", agentCard.RequestID); err != nil || stored.Status != executiongrant.Pending {
		t.Fatalf("detached Agent grant = %+v err=%v, want it still pending", stored, err)
	}
}
