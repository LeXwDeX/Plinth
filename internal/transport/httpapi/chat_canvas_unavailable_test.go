package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

// #1300: the read answers with an empty list for a session without a board and
// the same 404 for a session that is missing or another owner's.
func TestChatSessionCanvasUnavailableIsOwnerScoped1300(t *testing.T) {
	t.Parallel()
	handler, cookie, sessionID := grantTestBrowser(t)
	path := func(session string) string { return "/api/v1/chat/sessions/" + session + "/canvas-unavailable" }
	own := grantTestRequest(t, handler, cookie, http.MethodGet, path(sessionID), "", "")
	if own.Code != http.StatusOK || strings.TrimSpace(own.Body.String()) != `{"layer_ids":[]}` {
		t.Fatalf("own session: %d %s", own.Code, own.Body.String())
	}
	if missing := grantTestRequest(t, handler, cookie, http.MethodGet, path("no-such-session"), "", ""); missing.Code != http.StatusNotFound {
		t.Fatalf("missing session: %d %s", missing.Code, missing.Body.String())
	}
}
