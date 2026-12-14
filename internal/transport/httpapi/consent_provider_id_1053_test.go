package httpapi_test

import (
	"strings"
	"testing"
)

// #1053: the in-turn consent projection carries the Offering's stable provider
// id beside the localized display names, so the card never has to look the
// Provider up by display name (which differs with the conversation language).
func TestInTurnConsentProjectionCarriesProviderID(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	_, card := w.inTurnApproval(t, "call-provider-id-1053", "chair")
	consent := w.consentBody(t)
	if consent["consent_request_id"] != card.RequestID {
		t.Fatalf("consent read shows %v, want %s: %v", consent["consent_request_id"], card.RequestID, consent)
	}
	pending, _ := consent["consent_pending"].(map[string]any)
	if pending["provider_id"] != "meshy" {
		t.Fatalf("provider_id = %v, want the Offering's stable provider id: %v", pending["provider_id"], pending)
	}
}

// #1053: the three-view card (the SkillRun projection of the same consent read)
// carries the stable provider id too.
func TestThreeViewConsentProjectionCarriesProviderID(t *testing.T) {
	t.Parallel()
	w := pendingApprovalBrowsers(t, nil)
	runtime := w.skillRuntime(t)
	asset := uploadSkillSource(t, w.handler, w.cookie)
	turn := w.startChatTurn(t, "three views of a knight")
	run, request := w.threeViewCard(t, runtime, asset, "card-provider-id-1053", turn)
	consent := w.consentBody(t)
	if consent["consent_request_id"] != request {
		t.Fatalf("consent read shows %v, want %s: %v", consent["consent_request_id"], request, consent)
	}
	pending, _ := consent["consent_pending"].(map[string]any)
	if pending["run_id"] != run {
		t.Fatalf("consent projection = %v, want run %s", pending, run)
	}
	offeringID, _ := pending["offering_id"].(string)
	provider, _, _ := strings.Cut(offeringID, "/")
	if provider == "" || pending["provider_id"] != provider {
		t.Fatalf("provider_id = %v, want the Offering's stable provider id %q: %v", pending["provider_id"], provider, pending)
	}
}
