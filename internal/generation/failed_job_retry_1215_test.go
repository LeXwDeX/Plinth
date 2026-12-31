package generation_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

const failedJobOffering = "tripo/tripo-v3.1-full/text-to-3d"

// resendOnce turns the resend of #1215 on. The default Catalog declares zero,
// so every test of the mechanism asks for it (failedJobTask).
func resendOnce(offering *generation.Offering) {
	offering.FailedJobRetry = &schema.FailedJobRetryPolicy{MaxRetries: 1, InitialBackoff: time.Second, MaxBackoff: 32 * time.Second}
}

// failedJobTask submits a text-to-3D Task to the real Tripo Adapter against
// the fake, with a budget of one resend; scenario names the fault of the n-th
// (1-based) task creation, and policy changes the Offering after that.
func failedJobTask(t *testing.T, scenario func(create int32) string, policy func(*generation.Offering)) (*failedJobHarness, *retryUpstream, generation.TaskID) {
	t.Helper()
	upstream, baseURL := newRetryUpstream(t, tripov3.Version(), "/generation/text-to-model")
	upstream.header = func(create int32, request *http.Request) {
		request.Header.Set(fakeupstream.ScenarioHeader, scenario(create))
	}
	connection := defaultConnection(t, "tripo.v3")
	adapter, err := tripo.New(tripo.Config{
		BaseURL: baseURL, APIKey: "tripo-key", HTTPClient: &http.Client{Transport: upstream},
		ErrorMapping: connection.ErrorMapping, StatusMapping: connection.StatusMapping, AllowHTTPAssets: true,
		RetrySubmitServerError: true, // only a 503 with Retry-After reads it
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &failedJobHarness{}
	h.harness = newConfiguredHarness(t, adapter, nil, func(dependencies *generation.Dependencies) {
		dependencies.Catalog = policyCatalog{dependencies.Catalog.(*catalog.Catalog), func(offering *generation.Offering) {
			resendOnce(offering)
			if policy != nil {
				policy(offering)
			}
		}}
		h.dependencies = *dependencies
	})
	return h, upstream, h.submitRetryTask(t, generation.TextTo3D, failedJobOffering,
		`{"prompt":"a carved oak chair","authorize_extra_credits":true}`)
}

type failedJobHarness struct {
	*harness
	dependencies generation.Dependencies
}

// restart replaces the module with a new one over the same database file.
func (h *failedJobHarness) restart(t *testing.T) {
	t.Helper()
	if err := h.module.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err := sqlitetest.Open(h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repository.SetClock(h.clock.Now)
	h.dependencies.Repository = repository
	module, err := generation.New(h.dependencies)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Close() })
	h.repository, h.module = repository, module
}

// policyCatalog is the default Catalog with one Offering changed.
type policyCatalog struct {
	*catalog.Catalog
	change func(*generation.Offering)
}

func (c policyCatalog) Get(id generation.OfferingID) (generation.Offering, bool) {
	offering, ok := c.Catalog.Get(id)
	if ok && id == failedJobOffering {
		c.change(&offering)
	}
	return offering, ok
}

func (c policyCatalog) Normalize(capability generation.Capability, id generation.OfferingID, input json.RawMessage) (generation.Offering, json.RawMessage, error) {
	offering, normalized, err := c.Catalog.Normalize(capability, id, input)
	if err == nil && offering.ID == failedJobOffering {
		c.change(&offering)
	}
	return offering, normalized, err
}

func always(scenario string) func(int32) string { return func(int32) string { return scenario } }

type storedAttempt struct{ state, key, job, retry string }

func storedAttempts(t *testing.T, h *failedJobHarness, id generation.TaskID) []storedAttempt {
	t.Helper()
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT state, submission_key, COALESCE(upstream_job_id,''),
		COALESCE(json_extract(failure_json,'$.system_retry'),'') FROM generation_attempts WHERE task_id=? ORDER BY ordinal`, string(id))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var attempts []storedAttempt
	for rows.Next() {
		var attempt storedAttempt
		if err := rows.Scan(&attempt.state, &attempt.key, &attempt.job, &attempt.retry); err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, attempt)
	}
	return attempts
}

func (h *failedJobHarness) failedJobTaskNow(t *testing.T, id generation.TaskID) generation.Task {
	t.Helper()
	task, err := h.module.Get(context.Background(), "owner-a", id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// #1215: with a budget of one, a Tripo job that ends failed with error_code 1001
// is sent again once in the same Task; the second one is the Task's job, and both
// Attempts keep their own submission key and upstream job. #1309: the Task says
// which attempt it is on and why the last one failed.
func TestFailedTripoJobIsSentAgainOnceInTheSameTask(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed-once"), nil)
	task := h.failedJobTaskNow(t, id)
	if task.SystemRetry != nil {
		t.Fatalf("a new Task reports a retry: %+v", task.SystemRetry)
	}
	approved := task.Admission
	for range 40 {
		h.reconcile(t)
		if task = h.failedJobTaskNow(t, id); task.State.Terminal() || task.State == generation.TaskMaterializing ||
			task.State == generation.TaskRunning && task.SystemRetry != nil && task.Progress > 0 {
			break
		}
	}
	events := h.eventsOf(t, id)
	attempts := storedAttempts(t, h, id)
	if upstream.creates.Load() != 2 || countEvents(events, "attempt.retry_scheduled") != 1 || len(attempts) != 2 ||
		task.State == generation.TaskFailed {
		t.Fatalf("state = %s failure = %+v creates = %d events = %v", task.State, task.Failure, upstream.creates.Load(), eventTypes(events))
	}
	if attempts[0].state != "FAILED" || attempts[0].retry != string(generation.SystemRetryFailedJob) ||
		attempts[0].job == "" || attempts[1].job == "" || attempts[0].job == attempts[1].job || attempts[0].key == attempts[1].key {
		t.Fatalf("attempts = %+v", attempts)
	}
	if task.SystemRetry == nil || task.SystemRetry.Attempt != 2 || task.SystemRetry.LastFailure == nil ||
		task.SystemRetry.LastFailure.Class != generation.FailureUpstreamUnavailable || task.SystemRetry.LastFailure.UpstreamCode != "1001" {
		t.Fatalf("system retry = %+v, last failure = %#v", task.SystemRetry, task.SystemRetry.LastFailure)
	}
	if (task.Admission == nil) != (approved == nil) || approved != nil && !reflect.DeepEqual(*task.Admission, *approved) {
		t.Fatalf("the retry changed the approval: %+v, was %+v", task.Admission, approved)
	}
	page, err := h.module.List(context.Background(), generation.OwnTasks("owner-a"), generation.ListQuery{Limit: 10})
	if err != nil || len(page.Tasks) != 1 || page.Tasks[0].SystemRetry == nil || page.Tasks[0].SystemRetry.Attempt != 2 {
		t.Fatalf("the list lost the retry: %+v %v", page.Tasks, err)
	}
}

// #1215: the second failure ends the Task and gives it back to the person, whose
// one-step retry still says it may be charged again (Retryable stays false).
func TestFailedTripoJobStopsAfterTheDeclaredRetry(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	h.runUntilTerminal(t, "owner-a", id)
	for range 5 {
		h.reconcile(t)
	}
	task := h.failedJobTaskNow(t, id)
	if upstream.creates.Load() != 2 || task.State != generation.TaskFailed || task.Failure == nil ||
		task.Failure.Class != generation.FailureUpstreamUnavailable || task.Failure.Retryable || task.Failure.Ambiguous ||
		task.Failure.SystemRetry != "" || !generation.UserRetryable(task.Failure) {
		t.Fatalf("creates = %d state = %s failure = %+v", upstream.creates.Load(), task.State, task.Failure)
	}
	if task.SystemRetry == nil || task.SystemRetry.Attempt != 2 {
		t.Fatalf("system retry = %+v", task.SystemRetry)
	}
}

// #1215: a budget of zero, a Task frozen before the declaration (both have no
// policy), and a determinate code all end the Task after one upstream job.
func TestFailedTripoJobIsNotSentAgainWithoutBudgetOrTransientCode(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		scenario string
		policy   func(*generation.Offering)
	}{
		"no budget":    {"task-failed", func(offering *generation.Offering) { offering.FailedJobRetry = nil }},
		"zero budget":  {"task-failed", func(offering *generation.Offering) { offering.FailedJobRetry = &schema.FailedJobRetryPolicy{} }},
		"content code": {"task-failed-content-policy", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, upstream, id := failedJobTask(t, always(test.scenario), test.policy)
			h.runUntilTerminal(t, "owner-a", id)
			task := h.failedJobTaskNow(t, id)
			if upstream.creates.Load() != 1 || task.State != generation.TaskFailed || task.Failure.Retryable || task.SystemRetry != nil {
				t.Fatalf("creates = %d state = %s failure = %+v retry = %+v", upstream.creates.Load(), task.State, task.Failure, task.SystemRetry)
			}
		})
	}
}

// #1215: the budgets are separate. A resend of the failed job whose create never
// reached the upstream is sent again under Offering.Retry, but that buys no
// second resend of a failed job; the count is read from the stored Attempts, so
// a new process sees it.
func TestFailedJobBudgetSurvivesOtherRetriesAndARestart(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	refused, restarted := false, false
	for range 60 {
		h.reconcile(t)
		task := h.failedJobTaskNow(t, id)
		if task.State.Terminal() {
			break
		}
		if task.SystemRetry != nil && !refused {
			refused = true
			upstream.refuse.Store(1)
		}
		if refused && !restarted {
			restarted = true
			h.restart(t)
		}
	}
	task := h.failedJobTaskNow(t, id)
	attempts := storedAttempts(t, h, id)
	if task.State != generation.TaskFailed || upstream.refused.Load() != 1 || upstream.creates.Load() != 2 || len(attempts) != 3 ||
		attempts[0].retry != string(generation.SystemRetryFailedJob) || attempts[1].retry != string(generation.SystemRetryAttempt) || attempts[2].retry != "" {
		t.Fatalf("state = %s creates = %d refused = %d attempts = %+v", task.State, upstream.creates.Load(), upstream.refused.Load(), attempts)
	}
	if task.SystemRetry == nil || task.SystemRetry.Attempt != 3 || task.SystemRetry.LastFailure.Class != generation.FailureTransport {
		t.Fatalf("system retry = %+v", task.SystemRetry)
	}
}

// #1215: a resend of the failed job does not use up max_attempts where a
// declared submit refusal (503 with Retry-After) is judged either: with one
// class retry left it is sent again, not ended as an unknown submission.
func TestDeclaredSubmitRefusalAfterAFailedJobKeepsItsRetry(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), func(offering *generation.Offering) { offering.Retry.MaxAttempts = 2 })
	refusals := 0
	upstream.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || upstream.creates.Load() != 2 {
			return false
		}
		refusals++
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}
	h.runUntilTerminal(t, "owner-a", id)
	task := h.failedJobTaskNow(t, id)
	attempts := storedAttempts(t, h, id)
	if refusals != 1 || upstream.creates.Load() != 3 || len(attempts) != 3 || attempts[1].retry != string(generation.SystemRetryAttempt) ||
		task.Failure.Class != generation.FailureUpstreamUnavailable || task.Failure.Ambiguous {
		t.Fatalf("refusals = %d creates = %d failure = %+v attempts = %+v", refusals, upstream.creates.Load(), task.Failure, attempts)
	}
}
