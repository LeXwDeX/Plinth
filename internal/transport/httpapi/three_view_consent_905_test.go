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

// #905 (known gap, not fixed here): the consent endpoints look at the session's
// latest Agent generation operation first. When that operation's grant was
// refused earlier (it is not bound, so it still counts as the latest) and its
// turn is over, the read answers an empty consent and the approval 409s before
// either reaches the person's pending skill grant, so the card the panel points
// to does not show (#975). The test pins today's behaviour; when the lookup learns to
// skip an operation whose grant is settled, flip the three expectations.
func TestRefusedAgentOperationHidesAPersonsPendingThreeViewCard(t *testing.T) {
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

	if consent := w.consentBody(t); consent["consent_request_id"] == card {
		t.Fatalf("the consent read now shows the person's card (%v): the known gap is fixed, flip this test", consent)
	}
	if response := w.consent(t, card, true); response.Code != http.StatusConflict {
		t.Fatalf("approving the person's card = %d %s, want today's 409 (flip when the gap is fixed)", response.Code, response.Body.String())
	}
	if stored, err := w.state.repository.GetExecutionGrant(ctx, "owner-a", card); err != nil || stored.Status != executiongrant.Pending {
		t.Fatalf("person's card = %+v err=%v, want it still pending", stored, err)
	}
}
