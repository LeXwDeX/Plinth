package httpapi_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The kernel refuses a confirmed retry whose free refetch the check before the
// submission did not see (#1430): the answer is the one of that check, nothing is
// submitted, and the same confirmation goes through once the refetch failed. The
// refetch is kept out of the session the check reads, as one that starts late is.
func TestAConfirmedRetryRefusedByTheKernelSaysWhy1430(t *testing.T) {
	var database *sql.DB
	handler, cookie := retryBrowserSeeded(t, func(t *testing.T, path string) { database = seedRunningRefetch1356(t, path) })
	set := func(statement string, args ...any) {
		t.Helper()
		if _, err := database.Exec(statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	set(`UPDATE generation_tasks SET state='CANCELED' WHERE id='failed-final'`)
	var waiting struct {
		Prepared string `json:"prepared_input_id"`
		Request  string `json:"request_id"`
		Key      string `json:"idempotency_key"`
	}
	retry := grantTestRequest(t, handler, cookie, http.MethodPost, retryRoute("failed-vendor"), "", "")
	if err := json.Unmarshal(retry.Body.Bytes(), &waiting); err != nil || waiting.Request == "" {
		t.Fatalf("retry=%d %s", retry.Code, retry.Body.String())
	}
	if decision := grantTestRequest(t, handler, cookie, http.MethodPut, "/api/v1/tasks/grants/"+waiting.Request, `{"decision":"approve"}`, ""); decision.Code != http.StatusOK {
		t.Fatalf("decision=%d %s", decision.Code, decision.Body.String())
	}
	submit := func(status int, detail string) {
		t.Helper()
		answer := grantTestRequest(t, handler, cookie, http.MethodPost, "/api/v1/tasks",
			`{"prepared_input_id":"`+waiting.Prepared+`","authorization_request_id":"`+waiting.Request+`"}`, waiting.Key)
		if answer.Code != status || !strings.Contains(answer.Body.String(), detail) {
			t.Fatalf("submit=%d %s", answer.Code, answer.Body.String())
		}
	}
	before := taskCount1348(t, database)
	set(`UPDATE generation_upstream_refetches SET session_id='elsewhere' WHERE task_id='failed-final'`)
	set(`UPDATE generation_tasks SET state='QUEUED' WHERE id='failed-final'`)
	submit(http.StatusConflict, "正在重新取回这次结果。")
	if after := taskCount1348(t, database); after != before {
		t.Fatalf("tasks %d -> %d", before, after)
	}
	set(`UPDATE generation_tasks SET state='FAILED' WHERE id='failed-final'`)
	submit(http.StatusAccepted, "task_id")
}
