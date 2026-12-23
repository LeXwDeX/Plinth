package httpapi_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type refetchFailureBody struct {
	ID      string `json:"id"`
	Failure struct {
		UserRetryable bool `json:"user_retryable"`
		Outlook       *struct {
			SourceTaskID string `json:"source_task_id"`
			Retry        string `json:"retry"`
			ChargesAgain bool   `json:"charges_again"`
			PlanID       string `json:"plan_id"`
			ResultTaskID string `json:"result_task_id"`
		} `json:"retry_outlook"`
	} `json:"failure"`
}

// A failed refetch is published with what the person can do, the same on the
// detail and the list; the retry route agrees with it and creates no task
// outside the plan. failed-vendor stands for the refetch of failed-final.
func TestFailedRefetchIsPublishedAndRetriedByItsSourcesRules1348(t *testing.T) {
	for name, tc := range map[string]struct {
		planStep string
		source   string
		want     string
		status   int
	}{
		"plan step":  {planStep: "0:0", source: "FAILED", want: "plan_step", status: http.StatusConflict},
		"standalone": {source: "FAILED", want: "allowed", status: http.StatusAccepted},
		"completed":  {source: "SUCCEEDED", want: "delivered", status: http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			var database *sql.DB
			handler, cookie := retryBrowserSeeded(t, func(t *testing.T, path string) {
				seedFailedTasks(t, path)
				var err error
				if database, err = sql.Open("sqlite", path); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Close() })
				for _, statement := range []string{
					`INSERT INTO generation_upstream_refetches(task_id,owner_id,session_id,source_task_id,source_attempt_id,ordinal,requested_by,created_at)
					 VALUES ('failed-vendor','owner-a','retry-session','failed-final','failed-final-attempt-1',1,'owner','2026-01-01T00:00:00Z')`,
					`INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,
					 idempotency_key,operation_id,plan_step_id,status,task_id,source,request_version,created_at,updated_at)
					 VALUES ('source-grant','owner-a','retry-session','meshy/meshy-7.1/text-to-3d','1','','hash','processing:plan-1:0:0','plan-1','` + tc.planStep + `',
					 'bound','failed-final','human_browser',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
					`UPDATE generation_tasks SET state='` + tc.source + `' WHERE id='failed-final'`,
				} {
					if _, err := database.Exec(statement); err != nil {
						t.Fatal(err)
					}
				}
			})
			detail := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/tasks/failed-vendor", "", "")
			list := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/tasks?limit=50", "", "")
			var one refetchFailureBody
			if err := json.Unmarshal(detail.Body.Bytes(), &one); err != nil || detail.Code != http.StatusOK {
				t.Fatalf("detail=%d %s", detail.Code, detail.Body.String())
			}
			var page map[string]json.RawMessage
			if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil {
				t.Fatalf("list=%d %s", list.Code, list.Body.String())
			}
			var listed []refetchFailureBody
			for _, raw := range page {
				var items []refetchFailureBody
				if json.Unmarshal(raw, &items) == nil && len(items) > 0 {
					listed = items
				}
			}
			found := 0
			for _, body := range append(listed, one) {
				if body.ID != "failed-vendor" {
					// failed-final is no failure the person may retry; the others belong to no flow and prove no charge.
					if body.Failure.Outlook != nil {
						t.Fatalf("%s has an outlook: %+v", body.ID, body.Failure)
					}
					continue
				}
				found++
				refetch := body.Failure.Outlook
				if refetch == nil || refetch.Retry != tc.want || refetch.SourceTaskID != "failed-final" ||
					body.Failure.UserRetryable != (tc.want == "allowed") || refetch.ChargesAgain != (tc.want == "allowed") ||
					(refetch.PlanID == "plan-1") != (tc.want == "plan_step") || (refetch.ResultTaskID == "failed-final") != (tc.want == "delivered") {
					t.Fatalf("failure = %+v refetch=%+v", body.Failure, refetch)
				}
			}
			if found != 2 {
				t.Fatalf("refetch found %d times: %s", found, list.Body.String())
			}
			before := taskCount1348(t, database)
			retry := grantTestRequest(t, handler, cookie, http.MethodPost, retryRoute("failed-vendor"), "", "")
			if retry.Code != tc.status || tc.status == http.StatusConflict && !strings.Contains(retry.Body.String(), "task_not_retryable") {
				t.Fatalf("retry=%d %s", retry.Code, retry.Body.String())
			}
			if after := taskCount1348(t, database); after != before {
				t.Fatalf("tasks %d -> %d", before, after)
			}
		})
	}
}

func taskCount1348(t *testing.T, database *sql.DB) (count int) {
	t.Helper()
	if err := database.QueryRow(`SELECT COUNT(*) FROM generation_tasks`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// The failed step's own card agrees with the retry route: a plan's step offers
// no retry, a standalone Task that was charged says so, any other is as before.
func TestFailedStepIsPublishedByTheRulesOfItsRetry1348(t *testing.T) {
	for name, tc := range map[string]struct {
		statements []string
		want       string
		retryable  bool
		status     int
	}{
		"plan step": {statements: []string{grantOf1348("0:0")}, want: "plan_step", status: http.StatusConflict},
		"charged standalone": {statements: []string{grantOf1348(""),
			`UPDATE generation_tasks SET failure_json=json_set(failure_json,'$.charged',json('true')) WHERE id='failed-vendor'`},
			want: "allowed", retryable: true, status: http.StatusAccepted},
		"uncharged standalone": {statements: []string{grantOf1348("")}, retryable: true, status: http.StatusAccepted},
	} {
		t.Run(name, func(t *testing.T) {
			handler, cookie := retryBrowserSeeded(t, func(t *testing.T, path string) {
				seedFailedTasks(t, path)
				database, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				defer database.Close()
				for _, statement := range tc.statements {
					if _, err := database.Exec(statement); err != nil {
						t.Fatal(err)
					}
				}
			})
			detail := grantTestRequest(t, handler, cookie, http.MethodGet, "/api/v1/tasks/failed-vendor", "", "")
			var body refetchFailureBody
			if err := json.Unmarshal(detail.Body.Bytes(), &body); err != nil || detail.Code != http.StatusOK {
				t.Fatalf("detail=%d %s", detail.Code, detail.Body.String())
			}
			got := ""
			if body.Failure.Outlook != nil {
				got = body.Failure.Outlook.Retry
			}
			if got != tc.want || body.Failure.UserRetryable != tc.retryable {
				t.Fatalf("failure = %s", detail.Body.String())
			}
			if retry := grantTestRequest(t, handler, cookie, http.MethodPost, retryRoute("failed-vendor"), "", ""); retry.Code != tc.status {
				t.Fatalf("retry=%d %s", retry.Code, retry.Body.String())
			}
		})
	}
}

func grantOf1348(planStep string) string {
	return `INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,
	 idempotency_key,operation_id,plan_step_id,status,task_id,source,request_version,created_at,updated_at)
	 VALUES ('own-grant','owner-a','retry-session','meshy/meshy-7.1/text-to-3d','1','','hash','processing:plan-1:0:0','plan-1','` + planStep + `',
	 'bound','failed-vendor','human_browser',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`
}
