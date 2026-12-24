package httpapi_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// #1363: an administrator may read another person's failed task. What it was
// charged, its plan and the tasks behind it stay with the owner, as
// credits_charged does; the verdict of the retry stays readable.
func TestRetryOutlookKeepsChargeAndIDsToTheOwner1363(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		planStep, source, retry string
		charged                 bool
		// owned are the owner's own facts of the outlook, in its JSON.
		owned []string
	}{
		"plan step": {planStep: "0:0", source: "FAILED", retry: "plan_step", charged: true,
			owned: []string{`"source_task_id":"failed-final"`, `"plan_id":"plan-1"`, `"charged_credits":40`}},
		"delivered": {source: "SUCCEEDED", retry: "delivered",
			owned: []string{`"source_task_id":"failed-final"`, `"result_task_id":"failed-final"`}},
	} {
		t.Run(name, func(t *testing.T) {
			_, handler, _, _ := newHTTPHarnessWithServices(t, []string{"admin"}, nil, nil, nil, nil, func(t *testing.T, path string) {
				seedFailedTasks(t, path)
				database, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				defer database.Close()
				statements := []string{
					`INSERT INTO generation_upstream_refetches(task_id,owner_id,session_id,source_task_id,source_attempt_id,ordinal,requested_by,created_at)
					 VALUES ('failed-vendor','owner-a','retry-session','failed-final','failed-final-attempt-1',1,'owner','2026-01-01T00:00:00Z')`,
					`INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,
					 idempotency_key,operation_id,plan_step_id,status,task_id,source,request_version,created_at,updated_at)
					 VALUES ('source-grant','owner-a','retry-session','meshy/meshy-7.5/text-to-3d','1','','hash','processing:plan-1:0:0','plan-1','` + tc.planStep + `',
					 'bound','failed-final','human_browser',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
					`UPDATE generation_tasks SET state='` + tc.source + `' WHERE id='failed-final'`,
				}
				if tc.charged {
					statements = append(statements,
						`UPDATE generation_tasks SET current_attempt_id='failed-final-attempt-1',
						 offering_json=json_set(offering_json,'$.credits_metered',json('true'),'$.estimated_credits',40) WHERE id='failed-final'`,
						`UPDATE generation_attempts SET last_observation_phase='COMPLETED' WHERE id='failed-final-attempt-1'`)
				}
				for _, statement := range statements {
					if _, err := database.Exec(statement); err != nil {
						t.Fatal(err)
					}
				}
			})
			outlook := func(reader string) string {
				response := serveScopedRequest(handler, "/api/v1/tasks/failed-vendor", reader)
				var body struct {
					Failure struct {
						Outlook json.RawMessage `json:"retry_outlook"`
					} `json:"failure"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK || len(body.Failure.Outlook) == 0 {
					t.Fatalf("%s: %d %s", reader, response.Code, response.Body.String())
				}
				return string(body.Failure.Outlook)
			}
			owner := outlook("owner-a")
			for _, fact := range append(tc.owned, `"retry":"`+tc.retry+`"`) {
				if !strings.Contains(owner, fact) {
					t.Errorf("owner reads no %s: %s", fact, owner)
				}
			}
			other := outlook("administrator")
			if !strings.Contains(other, `"retry":"`+tc.retry+`"`) {
				t.Errorf("the verdict is gone: %s", other)
			}
			for _, field := range []string{"source_task_id", "plan_id", "result_task_id", "charged_credits", "charged_amount", "failed-final", "plan-1"} {
				if strings.Contains(other, field) {
					t.Errorf("another reader sees %s: %s", field, other)
				}
			}
			// The list holds only the reader's own tasks.
			if list := serveScopedRequest(handler, "/api/v1/tasks?limit=50", "administrator"); list.Code != http.StatusOK || strings.Contains(list.Body.String(), "retry_outlook") {
				t.Errorf("list: %d %s", list.Code, list.Body.String())
			}
		})
	}
}
