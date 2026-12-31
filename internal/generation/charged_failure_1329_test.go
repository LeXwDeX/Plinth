package generation_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// heldRepeat says whether a repeat of the Task's kind waits for a person.
func heldRepeat(t *testing.T, h *failedJobHarness, task generation.Task) bool {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	held, err := generationtool.UnstoredChargedTasks(context.Background(), h.module, product.Application().Chat,
		"owner-a", task.SessionID, []generation.Capability{generation.TextTo3D})
	if err != nil {
		t.Fatal(err)
	}
	return slices.Contains(held, task.ID)
}

// #1329: a Tripo job that ended failed and reports a charge is stored as
// charged. A repeat by the Agent or MCP waits for a person, also after a
// restart, while the person can still retry it in one step. With the system's
// own resend (#1215) no upstream task is made after the one that charged.
func TestChargedTripoFailureHoldsTheRepeatAcrossARestart(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		scenario func(int32) string
		creates  int32
		held     bool
	}{
		"charged at once": {always("task-failed-charged"), 1, true},
		"charged on the resend": {func(create int32) string {
			return map[bool]string{true: "task-failed", false: "task-failed-charged"}[create == 1]
		}, 2, true},
		"never reported a charge": {always("task-failed"), 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			h, upstream, id := failedJobTask(t, test.scenario, nil)
			h.runUntilTerminal(t, "owner-a", id)
			h.restart(t)
			for range 5 {
				h.reconcile(t)
			}
			task := h.failedJobTaskNow(t, id)
			if upstream.creates.Load() != test.creates || task.State != generation.TaskFailed || !generation.UserRetryable(task.Failure) || task.Failure.Retryable {
				t.Fatalf("creates = %d state = %s failure = %+v", upstream.creates.Load(), task.State, task.Failure)
			}
			if held := heldRepeat(t, h, task); held != test.held {
				t.Fatalf("held = %v, want %v; failure = %+v", held, test.held, task.Failure)
			}
		})
	}
}

// The generation succeeded and was charged, then its required conversion
// failed: the Task has no result, so the repeat waits for a person too. One
// charged conversion is sent again once, and the generation never is.
func TestFailedConversionOfAPaidModelHoldsTheRepeat(t *testing.T) {
	t.Parallel()
	for scenario, wantConverts := range map[string]int32{"convert-task-failed-charged": 2, "convert-task-failed": 6} {
		t.Run(scenario, func(t *testing.T) {
			h, upstream, id := failedJobTask(t, always(""), nil)
			var converts int32
			upstream.answer = func(_ http.ResponseWriter, r *http.Request) bool {
				if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/models/convert") {
					converts++
					r.Header.Set(fakeupstream.ScenarioHeader, scenario)
				}
				return false
			}
			for range 60 {
				if h.failedJobTaskNow(t, id).State == generation.TaskFailed {
					break
				}
				h.reconcile(t)
			}
			task := h.failedJobTaskNow(t, id)
			if task.State != generation.TaskFailed || upstream.creates.Load() != 1 || converts != wantConverts {
				t.Fatalf("state = %s creates = %d converts = %d, want %d", task.State, upstream.creates.Load(), converts, wantConverts)
			}
			if !heldRepeat(t, h, task) || !generation.UserRetryable(task.Failure) {
				t.Fatalf("held = %v user retryable = %v failure = %+v", heldRepeat(t, h, task), generation.UserRetryable(task.Failure), task.Failure)
			}
		})
	}
}
