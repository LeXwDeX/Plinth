package modeldelivery

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1360: the platform's own conversion timed out at the provider without a word
// about its charge. The format says it may have been charged, the platform does
// not pay for it again, and the person can still retry it in one step.
func TestTimedOutCompletionPlanSaysItMayHaveCharged1360(t *testing.T) {
	f := failedConvert330(t)
	task := f.tasks["convert-failed"]
	task.Failure = &generation.Failure{Class: generation.FailureTimedOut, ChargeUnconfirmed: true}
	f.tasks[task.ID] = task
	for id, plan := range f.store.plans { // as processing records a failed step whose Task is not ambiguous
		plan.Failure, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.ReasonTaskFailed, processing.ReasonTaskFailed, true
		f.store.plans[id] = plan
	}
	clear(f.eligibility)
	f.eligibility[task.ID] = generation.RefetchEligibility{SourceTaskID: task.ID, Reason: generation.RefetchNotApplicable}
	coverage := f.coverage1337(t)
	if run := rowRun1398(t, coverage, "fbx"); run == nil || run.Charge != ChargePossible || run.Credits != 0 || run.Amount != nil {
		t.Fatalf("fbx last run = %#v", run)
	}
	before := len(f.store.plans)
	f.runAuto1337(t, "meshy-task")
	if len(f.store.plans) != before {
		t.Fatalf("the platform paid again: %#v", f.store.plans)
	}
	for _, step := range coverage.Steps {
		if step.PlanID != "" && step.RetryBlocked {
			t.Fatalf("the person cannot retry the step: %#v", step)
		}
	}
}
