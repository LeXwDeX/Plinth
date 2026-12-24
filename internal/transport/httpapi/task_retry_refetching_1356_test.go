package httpapi_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// seedRunningRefetch1356 makes failed-final a refetch of failed-vendor that has
// not ended.
func seedRunningRefetch1356(t *testing.T, path string) *sql.DB {
	t.Helper()
	seedFailedTasks(t, path)
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	for _, statement := range []string{
		`INSERT INTO generation_upstream_refetches(task_id,owner_id,session_id,source_task_id,source_attempt_id,ordinal,requested_by,created_at)
		 VALUES ('failed-final','owner-a','retry-session','failed-vendor','failed-vendor-attempt-1',1,'owner','2026-01-01T00:00:00Z')`,
		`UPDATE generation_tasks SET state='QUEUED', failure_json=NULL, next_action_at='2999-01-01T00:00:00Z' WHERE id='failed-final'`,
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return database
}

// While the free refetch runs, the retry route answers 409 with the reason and
// starts no paid task; once it ended the retry works again.
func TestRetryIsRefusedWhileTheRefetchRuns1356(t *testing.T) {
	var database *sql.DB
	handler, cookie := retryBrowserSeeded(t, func(t *testing.T, path string) { database = seedRunningRefetch1356(t, path) })
	read := func() string {
		t.Helper()
		detail := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/tasks/failed-vendor", "", "")
		if detail.Code != http.StatusOK {
			t.Fatalf("detail=%d %s", detail.Code, detail.Body.String())
		}
		return detail.Body.String()
	}
	body := read()
	if !strings.Contains(body, `"retry":"refetching"`) || !strings.Contains(body, `"refetch_task_id":"failed-final"`) || strings.Contains(body, `"user_retryable":true`) {
		t.Fatalf("detail = %s", body)
	}
	before := taskCount1348(t, database)
	retry := grantTestRequest(t, handler, cookie, http.MethodPost, retryRoute("failed-vendor"), "", "")
	var problem struct{ Code, Detail string }
	if err := json.Unmarshal(retry.Body.Bytes(), &problem); err != nil || retry.Code != http.StatusConflict ||
		problem.Code != "task_not_retryable" || problem.Detail != "正在重新取回这次结果。" {
		t.Fatalf("retry=%d %s", retry.Code, retry.Body.String())
	}
	if after := taskCount1348(t, database); after != before {
		t.Fatalf("tasks %d -> %d", before, after)
	}
	if _, err := database.Exec(`UPDATE generation_tasks SET state='CANCELED' WHERE id='failed-final'`); err != nil {
		t.Fatal(err)
	}
	if body := read(); strings.Contains(body, "refetching") || !strings.Contains(body, `"user_retryable":true`) {
		t.Fatalf("detail after the refetch ended = %s", body)
	}
	if retry := grantTestRequest(t, handler, cookie, http.MethodPost, retryRoute("failed-vendor"), "", ""); retry.Code != http.StatusAccepted {
		t.Fatalf("retry after the refetch ended=%d %s", retry.Code, retry.Body.String())
	}
}

// An administrator reads that the result is being fetched again, not by which
// task (#1363).
func TestRunningRefetchIsNamedToTheOwnerOnly1356(t *testing.T) {
	_, handler, _, _ := newHTTPHarnessWithServices(t, []string{"admin"}, nil, nil, nil, nil, func(t *testing.T, path string) { seedRunningRefetch1356(t, path) })
	owner := serveScopedRequest(handler, "/api/v1/tasks/failed-vendor", "owner-a").Body.String()
	if !strings.Contains(owner, `"refetch_task_id":"failed-final"`) {
		t.Fatalf("owner = %s", owner)
	}
	other := serveScopedRequest(handler, "/api/v1/tasks/failed-vendor", "administrator").Body.String()
	if !strings.Contains(other, `"retry":"refetching"`) || strings.Contains(other, "refetch_task_id") || strings.Contains(other, "failed-final") {
		t.Fatalf("administrator = %s", other)
	}
}
