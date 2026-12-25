package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// #1430: a task the person starts through the page's own request says so on its
// detail and on the version chain, from the moment it is admitted: the page
// that asked may never read the answer. An older task without a grant says
// nothing, and the shared task projection (the list, the MCP results) is
// unchanged.
func TestTheServerSaysThePersonStartedARetry1430(t *testing.T) {
	t.Parallel()
	handler, cookie := retryBrowser(t)
	if put := grantTestRequest(t, handler, cookie, http.MethodPut, approvalPath(retrySessionID), `{"approvalMode":"auto"}`, ""); put.Code != http.StatusOK {
		t.Fatalf("switch status=%d body=%s", put.Code, put.Body.String())
	}
	retry := grantTestRequest(t, handler, cookie, http.MethodPost, retryRoute("failed-retryable"), "", "")
	var started struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(retry.Body.Bytes(), &started); err != nil || started.TaskID == "" {
		t.Fatalf("retry=%d %s", retry.Code, retry.Body.String())
	}
	for task, want := range map[string]bool{started.TaskID: true, "failed-retryable": false} {
		detail := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/tasks/"+task, "", "")
		if detail.Code != http.StatusOK || strings.Contains(detail.Body.String(), `"started_by_person":true`) != want {
			t.Fatalf("detail of %s = %d %s, want the person %v", task, detail.Code, detail.Body.String(), want)
		}
	}
	chain := grantTestRequest(t, handler, cookie, http.MethodGet, lineagePath(retrySessionID)+"?limit=20", "", "")
	var page struct {
		Nodes []struct {
			TaskID string `json:"task_id"`
			Person bool   `json:"started_by_person"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(chain.Body.Bytes(), &page); err != nil || chain.Code != http.StatusOK {
		t.Fatalf("chain=%d %s", chain.Code, chain.Body.String())
	}
	found := false
	for _, node := range page.Nodes {
		found = found || node.TaskID == started.TaskID
		if node.Person != (node.TaskID == started.TaskID) {
			t.Fatalf("chain node %+v; the person started %s only", node, started.TaskID)
		}
	}
	if !found {
		t.Fatalf("the chain does not list %s: %s", started.TaskID, chain.Body.String())
	}
	list := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/tasks?limit=20", "", "")
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), "started_by_person") {
		t.Fatalf("list=%d %s", list.Code, list.Body.String())
	}
}
