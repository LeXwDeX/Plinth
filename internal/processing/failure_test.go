package processing

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #518: a failed step's Task is attributed through the caller's port, so the
// plan view matches the task view; plan reasons still come first.
func TestStepFailureUsesTheCallersTaskAttribution(t *testing.T) {
	task := &generation.Task{ID: "task-1", Failure: &generation.Failure{Class: generation.FailureIntegrity, Retryable: true}}
	attributed := generation.FailureReport{Category: generation.CategoryInternal, Action: generation.ActionAskUser,
		UserDecisionRequired: true}
	var seen generation.TaskID
	attribute := func(task generation.Task) generation.FailureReport {
		seen = task.ID
		return attributed
	}
	for _, reason := range []string{ReasonTaskFailed, ""} {
		seen = ""
		if got := ClassifyStepFailure(reason, task, attribute); got != attributed || seen != "task-1" {
			t.Fatalf("reason %q: report = %+v (attributed %q), want the caller's attribution", reason, got, seen)
		}
	}
	// Without a wired attribution the bare class report remains.
	if got := ClassifyStepFailure(ReasonTaskFailed, task, nil); got != generation.ClassifyFailure(generation.FailureIntegrity, true, false) {
		t.Fatalf("unwired report = %+v", got)
	}
	// A plan reason describes the plan's own rule and is not re-attributed.
	called := false
	got := ClassifyStepFailure(ReasonSubmitRejected, task, func(generation.Task) generation.FailureReport {
		called = true
		return attributed
	})
	if called || got.Action != generation.ActionFixParameters {
		t.Fatalf("plan reason report = %+v (attribution called %v)", got, called)
	}
	// A missing Task failure never reaches the port.
	called = false
	ClassifyStepFailure(ReasonTaskFailed, &generation.Task{ID: "task-2"}, func(generation.Task) generation.FailureReport {
		called = true
		return attributed
	})
	if called {
		t.Fatal("attribution called for a Task without a failure")
	}
}
