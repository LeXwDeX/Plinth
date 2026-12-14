package httpapi_test

import "testing"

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
