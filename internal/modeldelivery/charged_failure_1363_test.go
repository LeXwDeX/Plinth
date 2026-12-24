package modeldelivery

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1363: a Meshy Convert whose provider job failed and itself reported a charge
// (Failure.Charged) has no result to fetch, so its refetch view is not
// applicable. The format list must still say what it cost, also after the
// Offering's revision changed, and the platform must not pay for it again.

func selfReportedCharge1363(t *testing.T, view generation.RefetchEligibility) (*refetchFixture, processing.Plan) {
	t.Helper()
	view.Reason = generation.RefetchNotApplicable
	f, stale := staleConvert1337(t, view)
	failed := f.tasks["convert-failed"]
	failed.Failure = &generation.Failure{Class: generation.FailureRejected, Charged: true}
	f.tasks[failed.ID] = failed
	return f, stale
}

func TestSelfReportedChargeIsNamedAcrossRevisions1363(t *testing.T) {
	for name, view := range map[string]generation.RefetchEligibility{
		"legacy credits": {ChargedCredits: 1},
		"supplier unit":  {ChargedAmount: meshyCharge1337()},
	} {
		for _, stale := range []bool{false, true} {
			f, plan := selfReportedCharge1363(t, view)
			if !stale {
				delete(f.revisions, meshyConvert)
			}
			coverage := f.coverage1337(t)
			step := convertStep330(t, coverage)
			// The outcome is known: a failure with a retry that charges again,
			// neither a held format nor a free refetch.
			if step.State != processing.Failed || step.PlanID != plan.ID || step.RetryBlocked || step.Refetch != nil ||
				step.ChargedCredits != view.ChargedCredits || (step.ChargedAmount == nil) != (view.ChargedAmount == nil) {
				t.Fatalf("%s stale=%v: step = %#v", name, stale, step)
			}
			if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusObtainable || fbx.Reason != reasonConversionFailed || fbx.Held {
				t.Fatalf("%s stale=%v: fbx = %#v", name, stale, fbx)
			}
			if coverage.CanComplete {
				t.Fatalf("%s stale=%v: completion offered at an ordinary price", name, stale)
			}
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); !errors.Is(err, ErrNothingToComplete) {
				t.Fatalf("%s stale=%v: complete = %v", name, stale, err)
			}
			f.reconcileOnce1337(t)
			if _, err := f.plans.Retry(context.Background(), processing.RetryCommand{
				OwnerID: "owner", PlanID: step.PlanID, ExpectedPlanVersion: step.PlanVersion, ExpectedOfferingRevision: step.OfferingRevision,
			}); err != nil {
				t.Fatalf("%s stale=%v: retry = %v", name, stale, err)
			}
		}
	}
}

// A run that can no longer be retried is offered as a new one that names the
// earlier charge; the platform still does not start it.
func TestGivenUpSelfReportedChargeIsNamed1363(t *testing.T) {
	f, _ := selfReportedCharge1363(t, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	failNotRetryable(f.fixture, processing.ReasonSourceExpired)
	f.reconcileOnce1337(t)
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != "" || step.PreviousFailure == "" || step.ChargedAmount == nil || !coverage.CanComplete {
		t.Fatalf("step = %#v can_complete = %v", step, coverage.CanComplete)
	}
}

// Without a frozen price there is no amount to name; the run still counts as
// charged, so nothing pays for its formats as if it had never run.
func TestSelfReportedChargeWithoutAPriceIsNotPaidAgain1363(t *testing.T) {
	f, plan := selfReportedCharge1363(t, generation.RefetchEligibility{})
	f.reconcileOnce1337(t)
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != processing.Failed || step.PlanID != plan.ID || step.RetryBlocked || coverage.CanComplete {
		t.Fatalf("step = %#v can_complete = %v", step, coverage.CanComplete)
	}
}
