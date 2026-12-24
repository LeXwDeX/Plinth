package modeldelivery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1345: a conversion the Agent started directly has no plan, so the format list
// used to offer its formats at an ordinary price although the last run had been
// charged for them.

// failedDirect1345 is a direct FBX conversion that failed.
func failedDirect1345(t *testing.T, failure *generation.Failure, view generation.RefetchEligibility) *refetchFixture {
	t.Helper()
	f := failedConvert330(t)
	clear(f.store.plans)
	delete(f.tasks, "convert-failed")
	task := f.addConversionTask("direct-failed", "owner", "session-owner", meshyConvert,
		`{"source_asset":"meshy-task-a0","target_formats":["fbx"]}`, generation.TaskFailed, conversionAt(1))
	task.Failure = failure
	f.tasks[task.ID] = task
	view.SourceTaskID = task.ID
	if view.Reason == "" && !view.Eligible {
		view.Reason = generation.RefetchNotApplicable
	}
	f.eligibility[task.ID] = view
	return f
}

func TestDirectConversionNamesItsCharge1345(t *testing.T) {
	charge := meshyCharge1337()
	for name, tc := range map[string]struct {
		failure *generation.Failure
		view    generation.RefetchEligibility
	}{
		"reports its charge":      {&generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{ChargedAmount: charge}},
		"legacy credits":          {&generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{ChargedCredits: 1}},
		"finished, not delivered": {&generation.Failure{Class: generation.FailureIntegrity}, generation.RefetchEligibility{Eligible: true, ChargedAmount: charge}},
	} {
		t.Run(name, func(t *testing.T) {
			f := failedDirect1345(t, tc.failure, tc.view)
			// The platform does not pay for the format a second time.
			f.runAuto1337(t, "meshy-task")
			for _, plan := range f.store.plans {
				if formats := f.service.requestedFormats(plan, ""); slices.Contains(formats, "fbx") {
					t.Fatalf("the platform paid again for fbx: %v", formats)
				}
			}
			clear(f.store.plans)
			coverage := f.coverage1337(t)
			step := convertStep330(t, coverage)
			if step.State != "" || step.PlanID != "" || step.PreviousFailure != processing.ReasonTaskFailed ||
				step.ChargedCredits != tc.view.ChargedCredits || (step.ChargedAmount == nil) != (tc.view.ChargedAmount == nil) {
				t.Fatalf("step = %#v", step)
			}
			if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusObtainable || fbx.Reason != reasonConversionFailed {
				t.Fatalf("fbx = %#v", fbx)
			}
			// The person still converts it again in one step.
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A direct conversion that succeeded without saving its file was charged too.
func TestUnsavedDirectConversionNamesItsCharge1345(t *testing.T) {
	f := directConvert1337(t, generation.ResourceFailed)
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != "" || step.ChargedAmount == nil || step.PreviousFailure != "" {
		t.Fatalf("step = %#v", step)
	}
}

// A failure that charged nothing leaves the format at its ordinary price, and a
// format another run delivered shows no earlier charge.
func TestDirectConversionWithoutAChargeStaysOrdinary1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected}, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.ChargedAmount != nil || step.PreviousFailure != "" || !coverage.CanComplete {
		t.Fatalf("step = %#v", step)
	}
	if fbx := formatByID(t, coverage, "fbx"); fbx.Reason != reasonNotConverted {
		t.Fatalf("fbx = %#v", fbx)
	}

	f = failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	f.addConversionTask("direct-second", "owner", "session-owner", meshyConvert,
		`{"source_asset":"meshy-task-a0","target_formats":["fbx"]}`, generation.TaskSucceeded, conversionAt(2), assetSpec{role: "model", variant: "fbx"})
	coverage = f.coverage1337(t)
	if step := convertStep330(t, coverage); step.ChargedAmount != nil {
		t.Fatalf("a delivered format still names the charge: %#v", step)
	}
}

// An unreadable charge is not offered at an ordinary price.
func TestUnreadableDirectChargeOffersNothing1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{})
	f.eligibilityErr = errors.New("database is locked")
	if _, err := f.service.Coverage(context.Background(), generation.OwnTasks("owner"), "meshy-task"); err == nil {
		t.Fatal("offered while the charge cannot be read")
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); err == nil {
		t.Fatal("completed while the charge cannot be read")
	}
}

// A plan that failed before any charge, next to an earlier charged direct run:
// its retry says the format was already charged once.
func TestRetryOfAnUnchargedPlanNamesTheDirectCharge1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
	for id, plan := range f.store.plans {
		plan.State, plan.Failure = processing.Failed, processing.ReasonOfferingUnavailable
		plan.Steps[0].State, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.Failed, processing.ReasonOfferingUnavailable, true
		f.store.plans[id] = plan
	}
	if step := convertStep330(t, f.coverage1337(t)); step.State != processing.Failed || step.ChargedAmount == nil {
		t.Fatalf("step = %#v", step)
	}
}
