package modeldelivery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// The rest of #1398, found while its first part was reviewed. Item numbers are
// those of #1345.

func (f *refetchFixture) onlyPlan1398(t *testing.T) processing.Plan {
	t.Helper()
	if len(f.store.plans) != 1 {
		t.Fatalf("plans = %d, want one", len(f.store.plans))
	}
	for _, plan := range f.store.plans {
		return plan
	}
	return processing.Plan{}
}

// A run that was charged stays named after the person converted again and that
// run failed for free, whether the first plan was given up or is the one that
// was retried.
func TestALaterFreeFailureKeepsTheKnownCharge1398(t *testing.T) {
	freeFailure := func(f *refetchFixture, plan processing.Plan) {
		plan.State, plan.Failure = processing.Failed, processing.ReasonSubmitRejected
		plan.Steps[0].State, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.Failed, processing.ReasonSubmitRejected, false
		f.store.plans[plan.ID] = plan
	}
	check := func(t *testing.T, f *refetchFixture) {
		t.Helper()
		if run := rowRun1398(t, f.coverage1337(t), "fbx"); run == nil || run.Charge != ChargeConfirmed || run.Amount == nil {
			t.Fatalf("last run = %#v", run)
		}
		if f.paidFor1345(t, "fbx") {
			t.Fatal("the platform paid again")
		}
	}
	charged := generation.RefetchEligibility{SourceTaskID: "convert-failed", Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()}
	t.Run("a new plan", func(t *testing.T) {
		f := failedConvert330(t)
		first := f.onlyPlan1398(t)
		f.eligibility["convert-failed"] = charged
		failNotRetryable(f.fixture, processing.ReasonSourceExpired)
		if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
			t.Fatal(err)
		}
		for id, plan := range f.store.plans {
			if id != first.ID {
				freeFailure(f, plan)
			}
		}
		check(t, f)
	})
	t.Run("a retry of the plan", func(t *testing.T) {
		f := failedConvert330(t)
		task := f.addConversionTask("convert-failed", "owner", "session-owner", meshyConvert, `{"source_asset":"meshy-task-a0"}`, generation.TaskFailed, conversionAt(1))
		task.Failure = &generation.Failure{Class: generation.FailureRejected, Charged: true}
		f.tasks[task.ID] = task
		f.eligibility[task.ID] = charged
		plan := f.onlyPlan1398(t)
		plan.Steps[0].TaskID = "" // Retry forgets the Task of the attempt before.
		freeFailure(f, plan)
		check(t, f)
	})
}

// savedPart1398 is a run of the live revision that finished; only some of its
// files were saved.
func savedPart1398(t *testing.T, state generation.ResourceStateCode, view generation.RefetchEligibility) *refetchFixture {
	t.Helper()
	f := failedConvert330(t)
	plan := f.onlyPlan1398(t)
	plan.State, plan.Failure = processing.Succeeded, ""
	plan.Steps[0].State, plan.Steps[0].Failure = processing.Succeeded, ""
	f.store.plans[plan.ID] = plan
	task := f.addConversionTask("convert-failed", "owner", "session-owner", meshyConvert, `{"source_asset":"meshy-task-a0"}`, generation.TaskSucceeded, conversionAt(1),
		assetSpec{role: "model", variant: "fbx"}, assetSpec{role: "model", variant: "obj"}, assetSpec{role: "model", variant: "stl"}, assetSpec{role: "model", variant: "3mf"})
	task.Resources = map[string]generation.ResourceState{"model|fbx|": {State: generation.ResourceReady}, "model|usdz|": {State: state}}
	f.tasks[task.ID] = task
	view.SourceTaskID, view.Reason = task.ID, generation.RefetchNotApplicable
	f.eligibility[task.ID] = view
	return f
}

// #1345 items 2, 4 and 9: a run of the live revision finished without one of
// its files. The format names the charge and is converted again in one step;
// the platform does not pay for it.
func TestAFinishedRunWithoutAFileIsOfferedAgain1398(t *testing.T) {
	f := savedPart1398(t, generation.ResourceFailed, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	first := f.onlyPlan1398(t)
	coverage := f.coverage1337(t)
	if run := rowRun1398(t, coverage, "usdz"); run == nil || run.Charge != ChargeConfirmed || run.Amount == nil || run.fetchable() {
		t.Fatalf("last run = %#v", run)
	}
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusAvailable || fbx.TaskID != "convert-failed" {
		t.Fatalf("fbx = %#v", fbx)
	}
	if !coverage.CanComplete || coverage.CompletionCharge != ChargeConfirmed {
		t.Fatalf("can complete = %v, charge = %q", coverage.CanComplete, coverage.CompletionCharge)
	}
	if f.paidFor1345(t, "usdz") {
		t.Fatal("the platform paid again")
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "usdz"); err != nil || len(f.store.plans) != 2 {
		t.Fatalf("err = %v, plans = %d", err, len(f.store.plans))
	}
	if usdz := formatByID(t, f.coverage1337(t), "usdz"); usdz.Status != StatusConverting {
		t.Fatalf("usdz = %#v", usdz)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "usdz"); !errors.Is(err, ErrNothingToComplete) {
		t.Fatalf("a second request = %v", err)
	}
	// The second run failed for free: the first one's charge is still named.
	for id, plan := range f.store.plans {
		if id != first.ID {
			plan.State, plan.Failure = processing.Failed, processing.ReasonTaskFailed
			plan.Steps[0].State, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.Failed, processing.ReasonTaskFailed, true
			f.store.plans[id] = plan
		}
	}
	if run := rowRun1398(t, f.coverage1337(t), "usdz"); run == nil || run.Charge != ChargeConfirmed {
		t.Fatalf("after a free failure: last run = %#v", run)
	}
}

// A result that can still be fetched for free comes before the charged retry.
func TestAFinishedRunWithoutAFileOffersAFreeRefetchFirst1398(t *testing.T) {
	f := savedPart1398(t, generation.ResourceFailed, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
	f.addDirect1345("direct-open", `"usdz"`, 2, generation.RefetchEligibility{Eligible: true})
	if run := rowRun1398(t, f.coverage1337(t), "usdz"); run == nil || run.RefetchTaskID != "direct-open" {
		t.Fatalf("last run = %#v", run)
	}
}

func TestAFinishedRunIsNotGivenUpTooEarly1398(t *testing.T) {
	t.Run("still saving", func(t *testing.T) {
		f := savedPart1398(t, generation.ResourcePending, generation.RefetchEligibility{ChargedAmount: meshyCharge1337()})
		if usdz := formatByID(t, f.coverage1337(t), "usdz"); usdz.Status != StatusConverting {
			t.Fatalf("usdz = %#v", usdz)
		}
		if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "usdz"); !errors.Is(err, ErrNothingToComplete) {
			t.Fatalf("complete = %v", err)
		}
	})
	t.Run("charge unreadable", func(t *testing.T) {
		f := savedPart1398(t, generation.ResourceFailed, generation.RefetchEligibility{})
		f.eligibilityErr = errors.New("database is locked")
		if coverage := f.coverage1337(t); coverage.CanComplete || formatByID(t, coverage, "usdz").Status != StatusConverting {
			t.Fatalf("offered while the charge cannot be read: %#v", coverage)
		}
	})
	t.Run("task unreadable", func(t *testing.T) {
		f := savedPart1398(t, generation.ResourceFailed, generation.RefetchEligibility{})
		f.getErrs["convert-failed"] = errors.New("database is locked")
		if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "usdz"); err == nil {
			t.Fatal("offered while the run cannot be read")
		}
	})
}

// A free run that finished without its file is offered again and names no
// charge; the platform does not repeat it.
func TestAFinishedFreeRunWithoutAFileNamesNoCharge1398(t *testing.T) {
	f := untouched1345(t)
	f.unavailable[generatedGltf] = false
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "gltf"); err != nil {
		t.Fatal(err)
	}
	plan := f.onlyPlan1398(t)
	f.addConversionTask("gltf-empty", "owner", "session-owner", generatedGltf, `{"source_asset":"meshy-task-a0"}`, generation.TaskSucceeded, conversionAt(1))
	plan.State, plan.Steps[0].State, plan.Steps[0].TaskID = processing.Succeeded, processing.Succeeded, "gltf-empty"
	f.store.plans[plan.ID] = plan
	if run := rowRun1398(t, f.coverage1337(t), "gltf"); run == nil || run.Charge != "" {
		t.Fatalf("last run = %#v", run)
	}
	if f.paidFor1345(t, "gltf") {
		t.Fatal("the platform repeated a run that delivers nothing")
	}
}

// The live revision's own plan of another route was charged and not delivered:
// the platform pays no other route for its format. A free refetch that
// delivered it leaves nothing to hold.
func TestALiveChargeOfAnotherRouteIsNotPaidAgain1398(t *testing.T) {
	const task = "tripo-task"
	for name, change := range map[string]func(*refetchFixture){
		"charged": func(*refetchFixture) {},
		"can be fetched": func(f *refetchFixture) {
			f.eligibility["tripo-failed"] = generation.RefetchEligibility{Eligible: true, ChargedCredits: 5}
		},
		"unpriced": func(f *refetchFixture) {
			f.eligibility["tripo-failed"] = generation.RefetchEligibility{Reason: generation.RefetchExpired}
		},
		"given up":       func(f *refetchFixture) { failNotRetryable(f.fixture, processing.ReasonSourceExpired) },
		"cannot be read": func(f *refetchFixture) { f.eligibilityErr = errors.New("database is locked") },
		"reported itself": func(f *refetchFixture) {
			failed := f.tasks["tripo-failed"]
			failed.Failure = &generation.Failure{Class: generation.FailureRejected, Charged: true}
			f.tasks[failed.ID] = failed
			f.eligibility[failed.ID] = generation.RefetchEligibility{Reason: generation.RefetchNotApplicable, ChargedCredits: 5}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := chargedTripo1337(t, false)
			delete(f.revisions, tripoConvert)
			change(f)
			f.reconcileTask1337(t, task)
		})
	}
	t.Run("fetched", func(t *testing.T) {
		f := chargedTripo1337(t, false)
		delete(f.revisions, tripoConvert)
		f.addTask("tripo-refetch", "owner", "tripo", generation.FormatConversion, assetSpec{role: "model", variant: "fbx"})
		f.eligibility["tripo-failed"] = generation.RefetchEligibility{Reason: generation.RefetchDelivered, ChargedCredits: 5, RefetchTaskID: "tripo-refetch", RefetchState: generation.TaskSucceeded}
		f.runAuto1337(t, task)
		if len(f.store.plans) != 2 {
			t.Fatalf("plans = %d, want a run for the other formats", len(f.store.plans))
		}
	})
}

// The platform's plan does not queue behind a plan that waits for a person.
func TestAutomaticStepGivesWayToAPausedPlan1398(t *testing.T) {
	paused := func(steps ...processing.Step) func(*refetchFixture) {
		return func(f *refetchFixture) {
			f.store.plans["person"] = processing.Plan{ID: "person", OwnerID: "owner", SessionID: "session-owner", SourceTaskID: "meshy-task",
				State: processing.Paused, Failure: processing.ReasonConsentRequired, Steps: steps}
		}
	}
	convert := processing.Step{OfferingID: meshyConvert, Input: []byte(`{"target_formats":["fbx"]}`), State: processing.Paused}
	for name, change := range map[string]func(*refetchFixture){
		"one step":  paused(convert),
		"two steps": paused(convert, processing.Step{OfferingID: "meshy/processing/retexture", State: processing.Pending}),
		"beside a running one": func(f *refetchFixture) {
			paused(convert, processing.Step{OfferingID: "meshy/processing/retexture", State: processing.Pending})(f)
			f.addConversionTask("direct", "owner", "session-owner", meshyConvert, fbxInput1345, generation.TaskRunning, conversionAt(1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := untouched1345(t)
			if !f.paidFor1345(t, "fbx") {
				t.Fatal("no automatic plan")
			}
			plan := f.onlyPlan1398(t)
			change(f)
			if got, err := f.service.CheckAutomaticStep(context.Background(), plan); got != processing.DeliveryDrop || err != nil {
				t.Fatalf("verdict = %v, %v", got, err)
			}
		})
	}
}

// The deadline also ends a paid step that could be submitted now. A free one
// is still delivered.
func TestNothingIsPaidAfterTheDeadline1398(t *testing.T) {
	for name, tc := range map[string]struct {
		offering generation.OfferingID
		format   string
		late     processing.DeliveryVerdict
	}{"paid": {meshyConvert, "fbx", processing.DeliveryDrop}, "free": {generatedGltf, "gltf", processing.DeliverySubmit}} {
		t.Run(name, func(t *testing.T) {
			f := untouched1345(t)
			f.unavailable[generatedGltf] = false
			f.unavailable[meshyConvert] = tc.offering != meshyConvert
			f.paidFor1345(t, tc.format)
			var plan processing.Plan
			for _, candidate := range f.store.plans {
				if candidate.Steps[0].OfferingID == tc.offering {
					plan = candidate
				}
			}
			f.service.WithClock(time.Now)
			for age, want := range map[time.Duration]processing.DeliveryVerdict{0: processing.DeliverySubmit, 3 * time.Hour: tc.late} {
				plan.CreatedAt = time.Now().Add(-age)
				if got, err := f.service.CheckAutomaticStep(context.Background(), plan); got != want || err != nil {
					t.Fatalf("after %v: verdict = %v, %v; want %v", age, got, err, want)
				}
			}
		})
	}
}

// The Offering changed while the platform's plan was queued. The ended plan
// gives its formats back to the person, and the platform pays for no second one.
func TestAPlanEndedByANewRevisionHoldsNothing1398(t *testing.T) {
	f := untouched1345(t)
	store := newMemoryAutoCompletions()
	store.cached["meshy-task"] = AutoCompletionCandidate{TaskID: "meshy-task", OwnerID: "owner", SessionID: "session-owner"}
	clock := time.Now()
	store.prime(clock.Add(-time.Minute))
	f.service.WithAutoCompletions(store).WithClock(func() time.Time { return clock })
	round := func() {
		t.Helper()
		if _, err := f.service.ReconcileAutoCompletions(context.Background(), 100); err != nil {
			t.Fatal(err)
		}
	}
	round()
	plan := f.onlyPlan1398(t)
	f.revisions[meshyConvert] = publishedAfter1337
	// One round, then the deadline; a slow machine gets a longer one (#1490).
	for limit := 200 * time.Millisecond; limit < time.Minute && f.store.plans[plan.ID].State != processing.Failed; limit *= 2 {
		advance, stop := context.WithTimeout(context.Background(), limit)
		err := f.plans.Run(advance)
		stop()
		if err != nil {
			t.Fatal(err)
		}
	}
	if plan = f.store.plans[plan.ID]; plan.State != processing.Failed || plan.Failure != processing.ReasonDeliverySkipped {
		t.Fatalf("plan = %+v", plan)
	}
	clock = clock.Add(10 * time.Minute)
	round()
	if len(f.store.plans) != 1 || store.records["meshy-task"].PaidRuns != 1 {
		t.Fatalf("plans = %d, record = %+v", len(f.store.plans), store.records["meshy-task"])
	}
	if fbx := formatByID(t, f.coverage1337(t), "fbx"); fbx.Status != StatusObtainable || fbx.LastRun != nil {
		t.Fatalf("fbx = %#v", fbx)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
}

// A plan of several steps that waits for a person keeps the platform from
// paying, not from running the free route for the same format.
func TestAWaitingPlanDoesNotStopTheFreeRoute1398(t *testing.T) {
	f := untouched1345(t)
	f.unavailable[generatedGltf] = false
	f.store.plans["person"] = processing.Plan{ID: "person", OwnerID: "owner", SessionID: "session-owner", SourceTaskID: "meshy-task",
		State: processing.Paused, Failure: processing.ReasonConsentRequired, Steps: []processing.Step{
			{OfferingID: tripoConvert, Input: []byte(`{"format":"GLTF"}`), State: processing.Paused},
			{OfferingID: "meshy/processing/retexture", State: processing.Pending},
		}}
	f.runAuto1337(t, "meshy-task")
	free := 0
	for id, plan := range f.store.plans {
		if id != "person" && plan.Steps[0].OfferingID == generatedGltf {
			free++
		}
	}
	if free != 1 {
		t.Fatalf("free plans = %d, want 1", free)
	}
}

// A paused plan that converts a format the model has by now decides nothing
// about the others: the one automatic payment is not spent on a dropped plan.
func TestAPausedPlanOfADeliveredFormatHoldsNothing1398(t *testing.T) {
	f := untouched1345(t)
	plannedConvert1345(f, processing.Paused, processing.ReasonConsentRequired, processing.Paused, processing.Pending)
	f.addConversionTask("direct", "owner", "session-owner", meshyConvert, fbxInput1345, generation.TaskSucceeded, conversionAt(1), assetSpec{role: "model", variant: "fbx"})
	if !f.paidFor1345(t, "obj") {
		t.Fatal("no automatic plan")
	}
	for id, plan := range f.store.plans {
		if id == "two-steps" {
			continue
		}
		if got, err := f.service.CheckAutomaticStep(context.Background(), plan); got != processing.DeliverySubmit || err != nil {
			t.Fatalf("verdict = %v, %v", got, err)
		}
	}
}

// Completing all formats pays for the whole run, also for a format of it that
// could be fetched for free: the button says that it was charged already.
func TestCompletionNamesTheChargeOfAFetchableFormat1398(t *testing.T) {
	open := generation.RefetchEligibility{Eligible: true}
	f := untouched1345(t)
	f.addDirect1345("direct-open", `"fbx"`, 1, open)
	coverage := f.coverage1337(t)
	if run := rowRun1398(t, coverage, "fbx"); !run.fetchable() {
		t.Fatalf("fbx = %#v", run)
	}
	if !coverage.CanComplete || coverage.CompletionCharge != ChargeConfirmed {
		t.Fatalf("can complete = %v, charge = %q", coverage.CanComplete, coverage.CompletionCharge)
	}
	// Every format of the run can be fetched: completing pays for nothing.
	f = untouched1345(t)
	f.addDirect1345("direct-open", `"fbx","obj","usdz","stl","3mf"`, 1, open)
	if coverage = f.coverage1337(t); coverage.CanComplete || coverage.CompletionCharge != "" {
		t.Fatalf("can complete = %v, charge = %q", coverage.CanComplete, coverage.CompletionCharge)
	}
}
