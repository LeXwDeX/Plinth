package modeldelivery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1337: a conversion that was charged but not delivered keeps saying so after
// its Offering's revision changed. The plan key contains the revision, so the
// key path no longer finds it, and the format used to read as never converted
// at an ordinary price.

const publishedAfter1337 = "revision-after-publish"

func meshyCharge1337() *schema.NativeAmount {
	return &schema.NativeAmount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Amount: "1"}
}

// staleConvert1337 is failedConvert330 with a retryable step, read after the
// Offering got a new revision.
func staleConvert1337(t *testing.T, view generation.RefetchEligibility) (*refetchFixture, processing.Plan) {
	t.Helper()
	f := failedConvert330(t)
	var stale processing.Plan
	for id, plan := range f.store.plans {
		plan.Steps[0].Retryable = true
		f.store.plans[id] = plan
		stale = plan
	}
	view.SourceTaskID = "convert-failed"
	f.eligibility["convert-failed"] = view
	f.revisions[meshyConvert] = publishedAfter1337
	return f, stale
}

func (f *refetchFixture) coverage1337(t *testing.T) Coverage {
	t.Helper()
	coverage, err := f.service.Coverage(context.Background(), generation.OwnTasks("owner"), "meshy-task")
	if err != nil {
		t.Fatal(err)
	}
	return coverage
}

func TestStaleChargedConvertKeepsItsChargeAndFreeRefetch1337(t *testing.T) {
	for name, view := range map[string]generation.RefetchEligibility{
		"legacy credits": {Eligible: true, ChargedCredits: 1},
		"supplier unit":  {Eligible: true, ChargedAmount: meshyCharge1337()},
	} {
		t.Run(name, func(t *testing.T) {
			f, stale := staleConvert1337(t, view)
			coverage := f.coverage1337(t)
			step := convertStep330(t, coverage)
			if step.State != processing.Failed || step.PlanID != stale.ID || step.ResultTaskID != "convert-failed" || step.RetryBlocked ||
				step.ChargedCredits != view.ChargedCredits || (step.ChargedAmount == nil) != (view.ChargedAmount == nil) ||
				step.Refetch == nil || !step.Refetch.Eligible {
				t.Fatalf("step = %#v refetch = %#v", step, step.Refetch)
			}
			for _, id := range []string{"fbx", "obj", "usdz", "stl", "3mf"} {
				if row := formatByID(t, coverage, id); row.Status != StatusObtainable || row.Reason != reasonConversionFailed {
					t.Fatalf("%s = %#v", id, row)
				}
			}
			// 补齐格式 must not pay for it as if it had never run.
			if coverage.CanComplete {
				t.Fatal("completion offered at an ordinary price")
			}
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); !errors.Is(err, ErrNothingToComplete) {
				t.Fatalf("complete = %v", err)
			}
		})
	}
}

// The retry the row offers must be accepted: it names the live revision, which
// the plan's own frozen step no longer has.
func TestStaleChargedConvertRetryIsAccepted1337(t *testing.T) {
	f, stale := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()})
	step := convertStep330(t, f.coverage1337(t))
	if step.ChargedAmount == nil || step.RetryBlocked || step.Refetch == nil || step.Refetch.Eligible {
		t.Fatalf("step = %#v refetch = %#v", step, step.Refetch)
	}
	if _, err := f.plans.Retry(context.Background(), processing.RetryCommand{
		OwnerID: "owner", PlanID: step.PlanID, ExpectedPlanVersion: step.PlanVersion, ExpectedOfferingRevision: step.OfferingRevision,
	}); err != nil {
		t.Fatalf("retry = %v", err)
	}
	// The retried plan is what runs now; the old failure is not shown beside it.
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != processing.Pending || step.PlanID != stale.ID || step.ChargedAmount != nil {
		t.Fatalf("step = %#v", step)
	}
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting {
		t.Fatalf("fbx = %#v", fbx)
	}
}

// Without a charge on record nothing changes: the format can be converted.
func TestStaleUnchargedConvertStaysConvertible1337(t *testing.T) {
	f, _ := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchNotApplicable, ChargedCredits: 1})
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != "" || step.PlanID != "" || step.ChargedCredits != 0 || !coverage.CanComplete {
		t.Fatalf("step = %#v can_complete = %v", step, coverage.CanComplete)
	}
	if fbx := formatByID(t, coverage, "fbx"); fbx.Reason != reasonNotConverted {
		t.Fatalf("fbx = %#v", fbx)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
}

// A charge that cannot be read is not proof of no charge: nothing is offered
// at an ordinary price until it can be read.
func TestStaleConvertWithAnUnreadableChargeIsHeld1337(t *testing.T) {
	f, _ := staleConvert1337(t, generation.RefetchEligibility{Eligible: true, ChargedCredits: 1})
	f.eligibilityErr = errors.New("database is locked")
	coverage := f.coverage1337(t)
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting || coverage.CanComplete {
		t.Fatalf("fbx = %#v can_complete = %v", fbx, coverage.CanComplete)
	}
	if step := convertStep330(t, coverage); step.State != processing.Failed || !step.RetryBlocked {
		t.Fatalf("a retry that names no charge is offered: %#v", step)
	}
}

// A charged run whose failure is also ambiguous keeps holding its formats when
// its own route can no longer show it (#478): no other route pays for them.
func TestAmbiguousStaleChargeOfARetiredRouteStaysHeld1337(t *testing.T) {
	f, stale := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()})
	stale.Steps = append([]processing.Step(nil), stale.Steps...)
	stale.Steps[0].OfferingID, stale.Steps[0].Input = remeshOffering, json.RawMessage(`{"convert_format_only":true}`)
	f.store.plans[stale.ID] = stale
	failed := f.tasks["convert-failed"]
	failed.Failure = &generation.Failure{Class: generation.FailureTimedOut, Ambiguous: true}
	f.tasks[failed.ID] = failed
	coverage := f.coverage1337(t)
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting || coverage.CanComplete {
		t.Fatalf("fbx = %#v can_complete = %v", fbx, coverage.CanComplete)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); !errors.Is(err, ErrNothingToComplete) {
		t.Fatalf("complete = %v", err)
	}
}

// A newer conversion of the same formats wins over the old charged failure,
// whether it is still going or already delivered.
func TestNewerConversionHidesTheStaleCharge1337(t *testing.T) {
	newer := func(f *refetchFixture, stale processing.Plan, state string, task generation.TaskID) {
		plan := stale
		plan.ID, plan.State, plan.Failure = "newer-plan", state, ""
		plan.Steps = append([]processing.Step(nil), stale.Steps...)
		plan.Steps[0].State, plan.Steps[0].TaskID, plan.Steps[0].Revision = state, task, "revision-between"
		plan.CreatedAt = stale.CreatedAt.Add(time.Hour)
		f.store.plans[plan.ID] = plan
	}
	charged := generation.RefetchEligibility{Eligible: true, ChargedAmount: meshyCharge1337()}
	t.Run("running plan", func(t *testing.T) {
		f, stale := staleConvert1337(t, charged)
		newer(f, stale, processing.Running, "")
		coverage := f.coverage1337(t)
		if step := convertStep330(t, coverage); step.PlanID != "newer-plan" || step.ChargedAmount != nil || step.Refetch != nil {
			t.Fatalf("step = %#v", step)
		}
		if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting {
			t.Fatalf("fbx = %#v", fbx)
		}
	})
	t.Run("running direct conversion", func(t *testing.T) {
		f, _ := staleConvert1337(t, charged)
		f.addConversionTask("agent-convert", "owner", "session-owner", meshyConvert, `{"source_asset":"meshy-task-a0"}`, generation.TaskRunning, conversionAt(1))
		coverage := f.coverage1337(t)
		if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting || len(coverage.Steps) != 0 {
			t.Fatalf("fbx = %#v steps = %#v", fbx, coverage.Steps)
		}
	})
	t.Run("delivered", func(t *testing.T) {
		f, stale := staleConvert1337(t, charged)
		var specs []assetSpec
		for _, variant := range []string{"glb", "fbx", "obj", "usdz", "stl", "3mf"} {
			specs = append(specs, assetSpec{role: "model", variant: variant})
		}
		f.addTask("convert-newer", "owner", "meshy", generation.FormatConversion, specs...)
		newer(f, stale, processing.Succeeded, "convert-newer")
		coverage := f.coverage1337(t)
		if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusAvailable || fbx.TaskID != "convert-newer" {
			t.Fatalf("fbx = %#v", fbx)
		}
		for _, step := range coverage.Steps {
			if step.OfferingID == meshyConvert {
				t.Fatalf("the old failure is still shown: %#v", step)
			}
		}
	})
}

// Of two charged failures the one that can still be fetched for free is shown,
// though the other is newer: paying again must not be the only thing offered.
func TestStaleChargeThatCanBeFetchedComesFirst1337(t *testing.T) {
	f, stale := staleConvert1337(t, generation.RefetchEligibility{Eligible: true, ChargedAmount: meshyCharge1337()})
	second := f.tasks["convert-failed"]
	second.ID = "convert-failed-2"
	f.tasks[second.ID] = second
	f.eligibility[second.ID] = generation.RefetchEligibility{SourceTaskID: second.ID, Reason: generation.RefetchNotSupported, ChargedAmount: meshyCharge1337()}
	plan := stale
	plan.ID, plan.CreatedAt = "0-newer-plan", stale.CreatedAt.Add(time.Hour)
	plan.Steps = append([]processing.Step(nil), stale.Steps...)
	plan.Steps[0].TaskID = second.ID
	f.store.plans[plan.ID] = plan
	if step := convertStep330(t, f.coverage1337(t)); step.PlanID != stale.ID || step.Refetch == nil || !step.Refetch.Eligible {
		t.Fatalf("step = %#v refetch = %#v", step, step.Refetch)
	}
}

// A charged run that can neither be retried nor fetched holds nothing (#330):
// it is offered as a new run that still names the earlier charge.
func TestGivenUpStaleChargeIsNamedOnTheNewRun1337(t *testing.T) {
	f, _ := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()})
	failNotRetryable(f.fixture, processing.ReasonSourceExpired)
	coverage := f.coverage1337(t)
	step := convertStep330(t, coverage)
	if step.State != "" || step.PlanID != "" || step.PreviousFailure != processing.ReasonSourceExpired || step.ChargedAmount == nil || !coverage.CanComplete {
		t.Fatalf("step = %#v can_complete = %v", step, coverage.CanComplete)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
}

// A refetch that delivered the old result leaves no undelivered charge: a
// format the provider did not produce can be converted, as before.
func TestStaleChargeDeliveredByItsRefetchIsNotShown1337(t *testing.T) {
	f, _ := staleConvert1337(t, generation.RefetchEligibility{
		Reason: generation.RefetchDelivered, ChargedAmount: meshyCharge1337(), RefetchTaskID: "convert-refetch", RefetchState: generation.TaskSucceeded})
	f.addTask("convert-refetch", "owner", "meshy", generation.FormatConversion, assetSpec{role: "model", variant: "fbx"})
	coverage := f.coverage1337(t)
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusAvailable || fbx.TaskID != "convert-refetch" {
		t.Fatalf("fbx = %#v", fbx)
	}
	if step := convertStep330(t, coverage); step.State != "" || step.ChargedAmount != nil || !coverage.CanComplete {
		t.Fatalf("step = %#v", step)
	}
}

// reconcileOnce1337 runs one automatic completion round over the source Task
// and requires that it started no other plan.
func (f *refetchFixture) reconcileOnce1337(t *testing.T) {
	t.Helper()
	clock := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	store := newMemoryAutoCompletions()
	store.prime(clock.Add(-time.Minute))
	task := f.tasks["meshy-task"]
	store.cached[task.ID] = AutoCompletionCandidate{TaskID: task.ID, OwnerID: task.OwnerID, SessionID: task.SessionID}
	f.service.WithAutoCompletions(store).WithClock(func() time.Time { return clock })
	if _, err := f.service.ReconcileAutoCompletions(context.Background(), 100); err != nil {
		t.Fatal(err)
	}
	if _, exists, _ := store.AutoCompletionRecord(context.Background(), task.ID); !exists {
		t.Fatal("the candidate was not looked at")
	}
	if len(f.store.plans) != 1 {
		t.Fatalf("plans = %d, want only the charged one", len(f.store.plans))
	}
}

// The platform never pays again for it by itself, though the first run was
// started by the person and is not on the automatic completion's own record.
func TestAutoCompletionNeverPaysForAStaleCharge1337(t *testing.T) {
	f, _ := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()})
	f.reconcileOnce1337(t)
}

// savingConvert1337 is the stale run as the current Convert Offering ends it
// (#462): its Task succeeded at once and its files are post-success resources
// in the given state.
func savingConvert1337(t *testing.T, state generation.ResourceStateCode, view generation.RefetchEligibility) *refetchFixture {
	t.Helper()
	view.Reason = generation.RefetchNotApplicable
	f, stale := staleConvert1337(t, view)
	stale.State, stale.Failure = processing.Succeeded, ""
	stale.Steps = append([]processing.Step(nil), stale.Steps...)
	stale.Steps[0].State, stale.Steps[0].Failure, stale.Steps[0].Retryable = processing.Succeeded, "", false
	f.store.plans[stale.ID] = stale
	task := f.addConversionTask("convert-failed", "owner", "session-owner", meshyConvert, `{"source_asset":"meshy-task-a0"}`, generation.TaskSucceeded, conversionAt(1))
	task.Resources = map[string]generation.ResourceState{}
	for _, format := range []string{"glb", "fbx", "obj", "usdz", "stl", "3mf"} {
		task.Resources["model|"+format+"|"] = generation.ResourceState{State: state}
	}
	f.tasks[task.ID] = task
	return f
}

// A paid run that is still saving its files keeps the formats converting, for
// the person and for the automatic completion.
func TestStaleConvertStillSavingIsNotPaidForAgain1337(t *testing.T) {
	f := savingConvert1337(t, generation.ResourcePending, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	coverage := f.coverage1337(t)
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting || coverage.CanComplete {
		t.Fatalf("fbx = %#v can_complete = %v", fbx, coverage.CanComplete)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); !errors.Is(err, ErrNothingToComplete) {
		t.Fatalf("complete = %v", err)
	}
	f.reconcileOnce1337(t)
}

// A paid run whose files could not be saved is offered again in one step, and
// says what was charged; the platform does not pay for it by itself.
func TestStaleConvertThatSavedNothingNamesItsCharge1337(t *testing.T) {
	f := savingConvert1337(t, generation.ResourceFailed, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	f.reconcileOnce1337(t)
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != "" || step.PlanID != "" || step.ChargedAmount == nil || !coverage.CanComplete {
		t.Fatalf("step = %#v can_complete = %v", step, coverage.CanComplete)
	}
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusObtainable || fbx.Reason != reasonConversionFailed {
		t.Fatalf("fbx = %#v", fbx)
	}
	f.eligibilityErr = errors.New("database is locked")
	if coverage := f.coverage1337(t); coverage.CanComplete || formatByID(t, coverage, "fbx").Status != StatusConverting {
		t.Fatalf("offered while the charge cannot be read: %#v", coverage)
	}
	f.eligibilityErr = nil
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
}
