package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"
)

type unreadListBody struct {
	Sessions []struct {
		ID              string `json:"id"`
		HasUnread       bool   `json:"hasUnread"`
		UnreadTaskCount int    `json:"unreadTaskCount"`
	} `json:"sessions"`
	UnreadSessions int `json:"unread_sessions"`
}

func (w pendingApprovalWorld) unreadList(t *testing.T, query string) unreadListBody {
	t.Helper()
	response := grantTestRequest(t, w.handler, w.cookie, http.MethodGet, "/api/chat/sessions?"+query, "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("list %q status=%d body=%s", query, response.Code, response.Body.String())
	}
	var body unreadListBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("list body=%s err=%v", response.Body.String(), err)
	}
	return body
}

// A request waiting for the person's decision is unread news of its session until the session is opened:
// the list says so on every page and search, the other owner never sees it, and opening clears it (#1174).
func TestChatSessionListMarksPendingApprovalUnreadUntilOpened(t *testing.T) {
	t.Parallel()
	world := pendingApprovalBrowsers(t, nil)
	// The request must come after the session was created for it to be news.
	time.Sleep(20 * time.Millisecond)
	world.detachedApproval(t, "call-unread", "an unread chair")

	list := world.unreadList(t, "limit=10")
	if len(list.Sessions) != 1 || !list.Sessions[0].HasUnread || list.Sessions[0].UnreadTaskCount != 1 || list.UnreadSessions != 1 {
		t.Fatalf("before opening: %+v", list)
	}
	// The same marker comes with a search.
	searched := world.unreadList(t, "limit=10&search="+url.QueryEscape("approvals"))
	if len(searched.Sessions) != 1 || !searched.Sessions[0].HasUnread {
		t.Fatalf("search: %+v", searched)
	}
	// The shown session is left out of "other sessions have news".
	if others := world.unreadList(t, "limit=1&exclude_session="+world.sessionID); others.UnreadSessions != 0 {
		t.Fatalf("excluding the shown session: %+v", others)
	}
	// Another owner's list is not touched, and they cannot open this session.
	foreign := grantTestRequest(t, world.handler, world.other, http.MethodGet, "/api/chat/sessions?limit=10", "", "")
	if foreign.Code != http.StatusOK {
		t.Fatalf("foreign list status=%d", foreign.Code)
	}
	var foreignBody unreadListBody
	if err := json.Unmarshal(foreign.Body.Bytes(), &foreignBody); err != nil || len(foreignBody.Sessions) != 0 || foreignBody.UnreadSessions != 0 {
		t.Fatalf("foreign list = %s err=%v", foreign.Body.String(), err)
	}
	path := "/api/v1/chat/sessions/" + world.sessionID + "/viewed"
	if status := grantTestRequest(t, world.handler, world.other, http.MethodPost, path, "", "").Code; status != http.StatusNotFound {
		t.Fatalf("foreign viewed status=%d", status)
	}
	if status := grantTestRequest(t, world.handler, nil, http.MethodPost, path, "", "").Code; status == http.StatusNoContent {
		t.Fatalf("anonymous viewed accepted")
	}
	if still := world.unreadList(t, "limit=10"); !still.Sessions[0].HasUnread {
		t.Fatalf("a refused viewed cleared the marker: %+v", still)
	}

	opened := grantTestRequest(t, world.handler, world.cookie, http.MethodPost, path, "", "")
	if opened.Code != http.StatusNoContent || opened.Body.Len() != 0 {
		t.Fatalf("viewed status=%d body=%s", opened.Code, opened.Body.String())
	}
	after := world.unreadList(t, "limit=10")
	if len(after.Sessions) != 1 || after.Sessions[0].HasUnread || after.Sessions[0].UnreadTaskCount != 0 || after.UnreadSessions != 0 {
		t.Fatalf("after opening: %+v", after)
	}
	// Opening the approval itself is not a state change: it is still pending.
	if status, items := world.pendingList(t, world.cookie, world.sessionID); status != http.StatusOK || len(items) != 1 {
		t.Fatalf("pending after viewed: %d %v", status, items)
	}
	missing := grantTestRequest(t, world.handler, world.cookie, http.MethodPost, "/api/v1/chat/sessions/no-such/viewed", "", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing session viewed status=%d", missing.Code)
	}
}
