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
			// A finished run is offered as the free refetch first, only for its formats.
			if tc.view.Eligible != (step.Refetch != nil) || tc.view.Eligible && (step.ResultTaskID != "direct-failed" ||
				!step.Refetch.Eligible || !slices.Equal(step.Refetch.Formats, []string{"fbx"})) {
				t.Fatalf("refetch = %#v result = %q", step.Refetch, step.ResultTaskID)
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

// An unreadable charge is not offered at an ordinary price: the row says that
// the format may already have been charged for, and one step converts it again
// (#1398).
func TestUnreadableDirectChargeIsOfferedAsPossible1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{})
	f.eligibilityErr = errors.New("database is locked")
	coverage := f.coverage1337(t)
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusObtainable || fbx.LastRun == nil || fbx.LastRun.Charge != ChargePossible || fbx.LastRun.Amount != nil {
		t.Fatalf("fbx = %#v, last run = %#v", fbx, fbx.LastRun)
	}
	if coverage.CompletionCharge != ChargePossible {
		t.Fatalf("completion charge = %q", coverage.CompletionCharge)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); err != nil {
		t.Fatal(err)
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

// A conversion that ran as the first step of a longer plan has no completion
// plan to name its charge, so it is read like a direct one.
func TestChargedStepOfALongerPlanNamesItsCharge1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureIntegrity}, generation.RefetchEligibility{Eligible: true, ChargedAmount: meshyCharge1337()})
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
	for id, plan := range f.store.plans {
		delete(f.store.plans, id)
		plan.ID, plan.State, plan.Failure = "agent-plan", processing.Failed, processing.ReasonTaskFailed
		first := plan.Steps[0]
		first.State, first.Failure, first.TaskID = processing.Failed, processing.ReasonTaskFailed, "direct-failed"
		next := plan.Steps[0]
		next.State, next.TaskID = processing.Pending, ""
		plan.Steps = []processing.Step{first, next}
		f.store.plans[plan.ID] = plan
	}
	if step := convertStep330(t, f.coverage1337(t)); step.State != "" || step.ChargedAmount == nil || step.PreviousFailure != processing.ReasonTaskFailed {
		t.Fatalf("step = %#v", step)
	}
	f.runAuto1337(t, "meshy-task")
	for _, plan := range f.store.plans {
		if plan.ID != "agent-plan" && slices.Contains(f.service.requestedFormats(plan, ""), "fbx") {
			t.Fatalf("the platform paid again for fbx: %#v", plan)
		}
	}
}

// An unreadable charge hides prices, not files: the ZIP of what is saved needs
// no price and is still packed.
func TestUnreadableDirectChargeKeepsTheArchive1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected, Charged: true}, generation.RefetchEligibility{})
	f.eligibilityErr = errors.New("database is locked")
	archive, err := f.service.Prepare(context.Background(), generation.OwnTasks("owner"), "meshy-task")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if archive.Entries < 2 || !slices.Contains(archive.MissingFormats, "fbx") {
		t.Fatalf("entries = %d missing = %v", archive.Entries, archive.MissingFormats)
	}
}

// A free run is never shown as one that charges again, whatever an earlier
// direct conversion of the format cost: the client words a named charge so.
func TestFreeRouteNamesNoDirectCharge1345(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Class: generation.FailureRejected}, generation.RefetchEligibility{})
	delete(f.tasks, "direct-failed")
	f.unavailable[generatedGltf] = false
	task := f.addConversionTask("tripo-failed", "owner", "session-owner", tripoConvert,
		`{"source_task":"meshy-task","format":"GLTF"}`, generation.TaskFailed, conversionAt(1))
	task.Failure = &generation.Failure{Class: generation.FailureRejected, Charged: true}
	f.tasks[task.ID] = task
	f.eligibility[task.ID] = generation.RefetchEligibility{SourceTaskID: task.ID, Reason: generation.RefetchNotApplicable, ChargedCredits: 5}
	freeStep := func() Step {
		for _, step := range f.coverage1337(t).Steps {
			if step.OfferingID == generatedGltf {
				return step
			}
		}
		t.Fatal("no free step")
		return Step{}
	}
	if step := freeStep(); step.ChargedCredits != 0 || step.PreviousFailure != processing.ReasonTaskFailed {
		t.Fatalf("step = %#v", step)
	}
	// Neither is the retry of a free run that failed.
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "gltf"); err != nil {
		t.Fatal(err)
	}
	for id, plan := range f.store.plans {
		plan.State, plan.Failure = processing.Failed, processing.ReasonTaskFailed
		plan.Steps[0].State, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.Failed, processing.ReasonTaskFailed, true
		f.store.plans[id] = plan
	}
	if step := freeStep(); step.State != processing.Failed || step.ChargedCredits != 0 {
		t.Fatalf("step = %#v", step)
	}
}

// addDirect1345 adds one more failed direct conversion to these formats.
func (f *refetchFixture) addDirect1345(id, formats string, minute int, view generation.RefetchEligibility) {
	task := f.addConversionTask(id, "owner", "session-owner", meshyConvert,
		`{"source_asset":"meshy-task-a0","target_formats":[`+formats+`]}`, generation.TaskFailed, conversionAt(minute))
	task.Failure = &generation.Failure{Class: generation.FailureIntegrity}
	f.tasks[task.ID] = task
	view.SourceTaskID, view.ChargedAmount = task.ID, meshyCharge1337()
	f.eligibility[task.ID] = view
}

// Among several charged runs the one that can still be fetched for free comes
// first, whether the others were for the same format or for another one.
func TestFreeRefetchComesBeforeOtherDirectCharges1345(t *testing.T) {
	expired := generation.RefetchEligibility{Reason: generation.RefetchExpired}
	for name, tc := range map[string]struct {
		open, closed             string
		openMinute, closedMinute int
	}{
		"older run of the same format": {`"fbx"`, `"fbx"`, 1, 2},
		"run of a later format":        {`"obj"`, `"fbx"`, 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := failedConvert330(t)
			clear(f.store.plans)
			delete(f.tasks, "convert-failed")
			f.addDirect1345("direct-open", tc.open, tc.openMinute, generation.RefetchEligibility{Eligible: true})
			f.addDirect1345("direct-closed", tc.closed, tc.closedMinute, expired)
			step := convertStep330(t, f.coverage1337(t))
			if step.ResultTaskID != "direct-open" || step.Refetch == nil || len(step.Refetch.Formats) != 1 || `"`+step.Refetch.Formats[0]+`"` != tc.open {
				t.Fatalf("result = %q refetch = %#v", step.ResultTaskID, step.Refetch)
			}
		})
	}
}

// Completing all formats pays for none that can be fetched for free, as with a
// charged plan; a row may still convert its format again.
func TestCompletionLeavesOutWhatCanBeFetchedForFree1345(t *testing.T) {
	f := failedConvert330(t)
	clear(f.store.plans)
	delete(f.tasks, "convert-failed")
	f.unavailable[generatedGltf], f.unavailable["local/static-glb/to-gltf"] = true, true
	f.addDirect1345("direct-open", `"fbx","obj","usdz","stl","3mf"`, 1, generation.RefetchEligibility{Eligible: true})
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.Refetch == nil || coverage.CanComplete || len(coverage.PriceTotals) != 0 {
		t.Fatalf("step = %#v can_complete = %v totals = %v", step, coverage.CanComplete, coverage.PriceTotals)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); !errors.Is(err, ErrNothingToComplete) {
		t.Fatalf("err = %v", err)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
}

// It also comes before the charge of an earlier revision's plan, which nothing
// can fetch any more.
func TestFreeRefetchComesBeforeAnEarlierPlanCharge1345(t *testing.T) {
	f, _ := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()})
	f.onlyFBX1337()
	f.addDirect1345("direct-open", `"obj"`, 1, generation.RefetchEligibility{Eligible: true})
	step := convertStep330(t, f.coverage1337(t))
	if step.State != "" || step.ChargedAmount == nil || step.ResultTaskID != "direct-open" || step.Refetch == nil || !slices.Equal(step.Refetch.Formats, []string{"obj"}) {
		t.Fatalf("step = %#v refetch = %#v", step, step.Refetch)
	}
}

// What the row shows while a free refetch runs and after it ended: the refetch
// Task keeps the source's conversion Offering without its price.
func TestRefetchOfADirectConversionInTheFormatList1345(t *testing.T) {
	for state, want := range map[generation.TaskState]struct {
		view   generation.RefetchEligibility
		status Status
		again  bool
	}{
		generation.TaskRunning:   {generation.RefetchEligibility{Eligible: true, RefetchTaskID: "refetch", RefetchState: generation.TaskRunning}, StatusConverting, false},
		generation.TaskSucceeded: {generation.RefetchEligibility{Reason: generation.RefetchDelivered, RefetchTaskID: "refetch", RefetchState: generation.TaskSucceeded}, StatusAvailable, false},
		generation.TaskFailed:    {generation.RefetchEligibility{Eligible: true, FailedRefetches: 1}, StatusObtainable, true},
		generation.TaskCanceled:  {generation.RefetchEligibility{Eligible: true, FailedRefetches: 1}, StatusObtainable, true},
	} {
		t.Run(string(state), func(t *testing.T) {
			f := failedConvert330(t)
			clear(f.store.plans)
			delete(f.tasks, "convert-failed")
			f.addDirect1345("direct-failed", `"fbx"`, 1, want.view)
			var files []assetSpec
			if state == generation.TaskSucceeded {
				files = append(files, assetSpec{role: "model", variant: "fbx"})
			}
			refetch := f.addConversionTask("refetch", "owner", "session-owner", meshyConvert,
				`{"source_asset":"meshy-task-a0","target_formats":["fbx"]}`, state, conversionAt(2), files...)
			refetch.Offering.CreditsMetered, refetch.Offering.NativePricing = false, nil
			if state == generation.TaskFailed {
				refetch.Failure = &generation.Failure{Class: generation.FailureIntegrity}
			}
			f.tasks[refetch.ID] = refetch
			coverage := f.coverage1337(t)
			if fbx := formatByID(t, coverage, "fbx"); fbx.Status != want.status {
				t.Fatalf("fbx = %#v", fbx)
			}
			if state == generation.TaskRunning {
				// It holds the whole step: nothing can be paid for beside it.
				if len(coverage.Steps) != 0 || coverage.CanComplete {
					t.Fatalf("steps = %#v", coverage.Steps)
				}
				return
			}
			if step := convertStep330(t, coverage); step.Refetch != nil || (step.ChargedAmount != nil) != want.again {
				t.Fatalf("step = %#v refetch = %#v", step, step.Refetch)
			}
		})
	}
}
