package generation_test

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The tests of this file count the paid creates the fake received: whatever
// happens around the resend of #1215, there is never one more than declared.

// waitForResend runs the Task until the failed job is scheduled to be sent again.
func (h *failedJobHarness) waitForResend(t *testing.T, id generation.TaskID) generation.Task {
	t.Helper()
	for range 20 {
		if task := h.failedJobTaskNow(t, id); task.SystemRetry != nil {
			return task
		}
		h.reconcile(t)
	}
	t.Fatal("the failed job was not scheduled again")
	return generation.Task{}
}

// approvalRows counts what an approval leaves behind.
func approvalRows(t *testing.T, h *failedJobHarness) (counts [3]int) {
	t.Helper()
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for index, table := range []string{"execution_grants", "execution_grant_audit", "generation_prepared_inputs"} {
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&counts[index]); err != nil {
			t.Fatal(err)
		}
	}
	return counts
}

// A failed job that says itself it was charged is never sent again.
func TestFailedTripoJobThatReportsAChargeIsNotSentAgain(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	upstream.answer = func(w http.ResponseWriter, r *http.Request) bool {
		_, remote, polled := strings.Cut(r.URL.Path, "/tasks/")
		if r.Method != http.MethodGet || !polled {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"task_id":"` + remote + `","status":"failed","progress":100,"output":{},"error_code":1001,"credits_consumed":20}}`))
		return true
	}
	task := h.runUntilTerminal(t, "owner-a", id)
	for range 5 {
		h.reconcile(t)
	}
	if upstream.creates.Load() != 1 || task.State != generation.TaskFailed || task.Failure.UpstreamCode != "1001" || task.SystemRetry != nil {
		t.Fatalf("creates = %d state = %s failure = %+v retry = %+v", upstream.creates.Load(), task.State, task.Failure, task.SystemRetry)
	}
}

// The resend belongs to the approved Task: no new grant, approval record or
// prepared input appears.
func TestFailedTripoJobResendAsksForNoNewApproval(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	before := approvalRows(t, h)
	h.runUntilTerminal(t, "owner-a", id)
	if after := approvalRows(t, h); upstream.creates.Load() != 2 || after != before || before[0] != 1 {
		t.Fatalf("creates = %d approvals = %v, were %v", upstream.creates.Load(), after, before)
	}
}

// Canceled while the resend waits: it is never sent.
func TestCancelBeforeTheFailedJobIsSentAgainStopsIt(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	if task := h.waitForResend(t, id); task.State != generation.TaskQueued {
		t.Fatalf("state = %s, want the resend waiting", task.State)
	}
	if _, err := h.module.Cancel(context.Background(), "owner-a", id); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		h.reconcile(t)
	}
	if task := h.failedJobTaskNow(t, id); upstream.creates.Load() != 1 || task.State != generation.TaskCanceled {
		t.Fatalf("creates = %d state = %s", upstream.creates.Load(), task.State)
	}
}

// Canceled while the second create is on the wire: the cancellation stands and
// nothing is sent after it.
func TestCancelDuringTheSecondCreateSendsNothingMore(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	var canceled error
	upstream.answer = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && upstream.creates.Load() == 2 {
			_, canceled = h.module.Cancel(context.Background(), "owner-a", id)
		}
		return false
	}
	h.waitForResend(t, id)
	for range 8 {
		// The coordinator's own commit loses against the cancellation.
		_, _ = h.module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: "test-worker", LeaseFor: time.Minute, BatchSize: 10})
		h.clock.Advance(2 * time.Minute)
	}
	if task := h.failedJobTaskNow(t, id); canceled != nil || upstream.creates.Load() != 2 || task.State != generation.TaskCanceled {
		t.Fatalf("cancel = %v creates = %d state = %s", canceled, upstream.creates.Load(), task.State)
	}
}

// The answer to the second create is lost, or the process dies before it is
// recorded: whether that one is charged is unknown, so nothing is sent again by
// the system, and a repeat by the Agent or MCP waits for a person (#1321).
func TestUnknownOutcomeOfTheSecondCreateIsNeverSentAgain(t *testing.T) {
	t.Parallel()
	for name, dies := range map[string]bool{"lost answer": false, "process dies": true} {
		t.Run(name, func(t *testing.T) {
			h, upstream, id := failedJobTask(t, func(create int32) string {
				if create == 2 && !dies {
					return "lost-response"
				}
				return "task-failed"
			}, nil)
			h.waitForResend(t, id)
			if dies {
				ctx, stop := context.WithCancel(context.Background())
				upstream.answer = func(_ http.ResponseWriter, r *http.Request) bool {
					if r.Method == http.MethodPost {
						stop()
					}
					return false
				}
				_, _ = h.module.ReconcileOnce(ctx, generation.CoordinatorConfig{WorkerID: "test-worker", LeaseFor: time.Minute, BatchSize: 10})
				stop()
				h.restart(t)
				h.clock.Advance(2 * time.Minute) // the dead worker's lease runs out
			}
			task := h.runUntilTerminal(t, "owner-a", id)
			for range 5 {
				h.reconcile(t)
			}
			if upstream.creates.Load() != 2 || task.State != generation.TaskFailed || !task.Failure.Ambiguous ||
				task.Failure.Class != generation.FailureSubmissionUnknown || generation.UserRetryable(task.Failure) {
				t.Fatalf("creates = %d state = %s failure = %+v", upstream.creates.Load(), task.State, task.Failure)
			}
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			held, err := generationtool.UnstoredChargedTasks(context.Background(), h.module, product.Application().Chat,
				"owner-a", task.SessionID, []generation.Capability{generation.TextTo3D})
			if err != nil || !slices.Contains(held, id) {
				t.Fatalf("held = %v err = %v, want the repeat held for a person", held, err)
			}
		})
	}
}

// Two processes on one database, with leases that keep running out between
// their passes, still send the failed job again once.
func TestConcurrentCoordinatorsSendTheFailedJobAgainOnce(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	other, err := generation.New(h.dependencies)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		var group sync.WaitGroup
		for worker, module := range map[string]*generation.Module{"worker-a": h.module, "worker-b": other} {
			group.Go(func() {
				// A pass that loses the race reports a conflict; only the creates count.
				_, _ = module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: worker, LeaseFor: time.Second, BatchSize: 10})
			})
		}
		group.Wait()
		h.clock.Advance(31 * time.Second)
	}
	if task := h.failedJobTaskNow(t, id); upstream.creates.Load() != 2 || task.State != generation.TaskFailed || len(storedAttempts(t, h, id)) != 2 {
		t.Fatalf("creates = %d state = %s attempts = %+v", upstream.creates.Load(), task.State, storedAttempts(t, h, id))
	}
}

// #1309: waiting out an upstream rate limit is not an attempt: the notice keeps
// its number and its reason, and the wait spends neither budget.
func TestRateLimitedResendIsNotCountedAsAnAttempt(t *testing.T) {
	t.Parallel()
	h, upstream, id := failedJobTask(t, always("task-failed"), nil)
	refused := 0
	upstream.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || upstream.creates.Load() < 2 || refused == 2 {
			return false
		}
		refused++
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":2000,"message":"You have exceeded the limit of generation"}`))
		return true
	}
	h.waitForResend(t, id)
	h.reconcile(t)
	task := h.failedJobTaskNow(t, id)
	if refused != 1 || !task.RateLimitQueued || task.SystemRetry.Attempt != 2 || task.SystemRetry.LastFailure.UpstreamCode != "1001" {
		t.Fatalf("refused = %d queued = %v retry = %+v", refused, task.RateLimitQueued, task.SystemRetry)
	}
	h.runUntilTerminal(t, "owner-a", id)
	task = h.failedJobTaskNow(t, id)
	if accepted := int(upstream.creates.Load()) - refused; refused != 2 || accepted != 2 || task.SystemRetry.Attempt != 2 {
		t.Fatalf("refused = %d accepted = %d retry = %+v", refused, accepted, task.SystemRetry)
	}
}

// Whether the first job was charged is not proven, and that stays true when the
// resend ends for a reason that charged nothing: the Task still says a repeat
// may be charged again and the Agent leaves it to the person. A Task whose job
// was never accepted keeps the ordinary "retry later".
func TestUnreachableResendStillWarnsOfASecondCharge(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for name, accepted := range map[string]bool{"after an accepted job": true, "never accepted": false} {
		t.Run(name, func(t *testing.T) {
			h, upstream, id := failedJobTask(t, always("task-failed"), nil)
			if accepted {
				h.waitForResend(t, id)
			}
			upstream.refuse.Store(1000)
			task := h.runUntilTerminal(t, "owner-a", id)
			report, _ := generationtool.TaskFailureReport(product.Application().Chat, task)
			if task.Failure.Class != generation.FailureTransport || !generation.UserRetryable(task.Failure) ||
				task.Failure.Retryable == accepted || report.UserDecisionRequired != accepted {
				t.Fatalf("failure = %+v report = %+v", task.Failure, report)
			}
		})
	}
}
