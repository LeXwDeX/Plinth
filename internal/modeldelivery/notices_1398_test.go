package modeldelivery

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

func rowRun1398(t *testing.T, coverage Coverage, id string) *LastRun {
	t.Helper()
	row := formatByID(t, coverage, id)
	if row.Status != StatusObtainable {
		t.Fatalf("%s = %#v", id, row)
	}
	return row.LastRun
}

// Items 7 and 12: a direct conversion of unknown outcome may have been charged.
// The row says so without a price, the person converts again in one step, and
// only the format it was asked for is marked (items 17 and 33).
func TestUnknownOutcomeIsNamedAndConvertible1398(t *testing.T) {
	for name, failure := range map[string]*generation.Failure{"ambiguous": {Class: generation.FailureTimedOut, Ambiguous: true}, "no reason": nil,
		"timeout, not said": {Class: generation.FailureTimedOut, ChargeUnconfirmed: true}} {
		t.Run(name, func(t *testing.T) {
			f := failedDirect1345(t, failure, generation.RefetchEligibility{Reason: generation.RefetchNotApplicable})
			coverage := f.coverage1337(t)
			if run := rowRun1398(t, coverage, "fbx"); run == nil || run.Charge != ChargePossible || run.Canceled || run.Credits != 0 || run.Amount != nil {
				t.Fatalf("fbx last run = %#v", run)
			}
			if run := rowRun1398(t, coverage, "obj"); run != nil || coverage.CompletionCharge != ChargePossible {
				t.Fatalf("obj last run = %#v, completion charge = %q", run, coverage.CompletionCharge)
			}
			if f.paidFor1345(t, "fbx") {
				t.Fatal("the platform paid again")
			}
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The same for the platform's own completion plan, whose failure offers no
// retry: a new run replaces it instead of a blocked one.
func TestCompletionPlanOfUnknownOutcomeIsConvertible1398(t *testing.T) {
	f := failedConvert330(t)
	for id, plan := range f.store.plans {
		plan.Failure, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.ReasonSubmitUnknown, processing.ReasonSubmitUnknown, false
		f.store.plans[id] = plan
		task := f.tasks["convert-failed"]
		task.Failure = &generation.Failure{Class: generation.FailureSubmissionUnknown, Ambiguous: true}
		f.tasks[task.ID] = task
	}
	clear(f.eligibility)
	f.eligibility["convert-failed"] = generation.RefetchEligibility{SourceTaskID: "convert-failed", Reason: generation.RefetchNotApplicable}
	before := len(f.store.plans)
	coverage := f.coverage1337(t)
	if run := rowRun1398(t, coverage, "fbx"); run == nil || run.Charge != ChargePossible {
		t.Fatalf("last run = %#v", run)
	}
	f.runAuto1337(t, "meshy-task")
	if len(f.store.plans) != before {
		t.Fatalf("the platform paid again: %#v", f.store.plans)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil || len(f.store.plans) != before+1 {
		t.Fatalf("err = %v, plans = %d", err, len(f.store.plans))
	}
}

// So does one of an earlier Offering revision whose submission has no Task.
func TestStaleSubmissionOfUnknownOutcomeIsNamed1398(t *testing.T) {
	f, stale := staleConvert1337(t, generation.RefetchEligibility{Reason: generation.RefetchNotApplicable})
	stale.Failure = processing.ReasonSubmitUnknown
	stale.Steps = slices.Clone(stale.Steps)
	stale.Steps[0].TaskID, stale.Steps[0].Failure, stale.Steps[0].Retryable = "", processing.ReasonSubmitUnknown, false
	f.store.plans[stale.ID] = stale
	delete(f.tasks, "convert-failed")
	if run := rowRun1398(t, f.coverage1337(t), "fbx"); run == nil || run.Charge != ChargePossible {
		t.Fatalf("last run = %#v", run)
	}
	if f.paidFor1345(t, "fbx") {
		t.Fatal("the platform paid again")
	}
}

// A free conversion that ended without a reason costs nothing, so its format is
// not said to be charged for.
func TestAFreeRunOfUnknownOutcomeNamesNoCharge1398(t *testing.T) {
	f := failedConvert330(t)
	clear(f.store.plans)
	f.store.plans["free"] = processing.Plan{ID: "free", OwnerID: "owner", SessionID: "session-owner", SourceTaskID: "meshy-task",
		Origin: processing.OriginDelivery, State: processing.Failed, Failure: processing.ReasonSubmitUnknown, Steps: []processing.Step{{
			OfferingID: generatedGltf, Input: json.RawMessage(`{"source_asset":"meshy-task-a0"}`), State: processing.Failed, Failure: processing.ReasonSubmitUnknown,
		}}}
	f.unavailable[generatedGltf] = false
	delete(f.tasks, "convert-failed")
	coverage := f.coverage1337(t)
	if run := rowRun1398(t, coverage, "gltf"); run != nil && run.Charge != "" || coverage.CompletionCharge != "" {
		t.Fatalf("last run = %#v, completion charge = %q", run, coverage.CompletionCharge)
	}
}

// Items 13 and 14: the free refetch is offered whichever run came first, and
// two refetchable runs each offer their own formats. Completing everything pays
// for none of them.
func TestEveryFreeRefetchIsOffered1398(t *testing.T) {
	open, closed := generation.RefetchEligibility{Eligible: true}, generation.RefetchEligibility{Reason: generation.RefetchExpired}
	for name, order := range map[string][2]int{"free run first": {1, 2}, "free run last": {2, 1}} {
		t.Run(name, func(t *testing.T) {
			f := failedConvert330(t)
			clear(f.store.plans)
			delete(f.tasks, "convert-failed")
			f.addDirect1345("direct-open", `"fbx"`, order[0], open)
			f.addDirect1345("direct-closed", `"fbx"`, order[1], closed)
			if run := rowRun1398(t, f.coverage1337(t), "fbx"); run == nil || run.RefetchTaskID != "direct-open" {
				t.Fatalf("last run = %#v", run)
			}
		})
	}
	f := failedConvert330(t)
	clear(f.store.plans)
	delete(f.tasks, "convert-failed")
	f.unavailable[generatedGltf], f.unavailable["local/static-glb/to-gltf"] = true, true
	f.addDirect1345("direct-a", `"fbx","obj"`, 1, open)
	f.addDirect1345("direct-b", `"usdz","stl","3mf"`, 2, open)
	coverage := f.coverage1337(t)
	for id, want := range map[string]struct {
		task    generation.TaskID
		formats []string
	}{"fbx": {"direct-a", []string{"fbx", "obj"}}, "obj": {"direct-a", []string{"fbx", "obj"}}, "stl": {"direct-b", []string{"usdz", "stl", "3mf"}}} {
		run := rowRun1398(t, coverage, id)
		if run == nil || run.RefetchTaskID != want.task || !sameFormats(run.RefetchFormats, want.formats) {
			t.Fatalf("%s last run = %#v", id, run)
		}
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task"); !errors.Is(err, ErrNothingToComplete) || coverage.CanComplete || len(coverage.PriceTotals) != 0 {
		t.Fatalf("err = %v, can complete = %v, totals = %v", err, coverage.CanComplete, coverage.PriceTotals)
	}
}

func sameFormats(got, want []string) bool {
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	return slices.Equal(got, want)
}

// Item 14: a failed plan that cannot be fetched does not hide the direct run
// whose result can.
func TestDirectRefetchNextToAFailedPlan1398(t *testing.T) {
	f := failedConvert330(t)
	f.eligibility["convert-failed"] = generation.RefetchEligibility{SourceTaskID: "convert-failed", Reason: generation.RefetchExpired, ChargedAmount: meshyCharge1337()}
	f.addDirect1345("direct-open", `"fbx"`, 1, generation.RefetchEligibility{Eligible: true})
	if run := rowRun1398(t, f.coverage1337(t), "fbx"); run == nil || run.RefetchTaskID != "direct-open" {
		t.Fatalf("last run = %#v", run)
	}
}

// Item 29: a charge record that cannot be read ends the automatic completion at
// its deadline instead of keeping its slot, before and after the plan is made.
func TestUnreadableChargeEndsAtTheDeadline1398(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Charged: true}, generation.RefetchEligibility{})
	f.eligibilityErr = errors.New("database is locked")
	store := newMemoryAutoCompletions()
	f.service.WithAutoCompletions(store)
	record := AutoCompletionRecord{TaskID: "meshy-task", OwnerID: "owner", State: AutoStatePending, FirstRunAt: time.Now()}
	if _, err := f.service.reconcileAutoCompletion(context.Background(), record); err != nil || len(f.store.plans) != 0 || store.records["meshy-task"].State != AutoStatePending {
		t.Fatalf("err = %v, record = %#v", err, store.records["meshy-task"])
	}
	record.FirstRunAt = time.Now().Add(-3 * time.Hour)
	if _, err := f.service.reconcileAutoCompletion(context.Background(), record); err != nil || len(f.store.plans) != 0 || store.records["meshy-task"].State != AutoStateDone {
		t.Fatalf("err = %v, record = %#v", err, store.records["meshy-task"])
	}
}

// Items 29 and 31: the platform's own plan waits for a record that cannot be
// read and for another plan, but not beyond the deadline.
func TestAutomaticStepDoesNotWaitForEver1398(t *testing.T) {
	for name, change := range map[string]func(*refetchFixture){
		"unreadable": func(f *refetchFixture) { f.listErr = errors.New("database is locked") },
		"other plan": func(f *refetchFixture) {
			plannedConvert1345(f, processing.Running, "", processing.Running, processing.Pending)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := untouched1345(t)
			if !f.paidFor1345(t, "fbx") {
				t.Fatal("no automatic plan")
			}
			var plan processing.Plan
			for _, plan = range f.store.plans {
			}
			change(f)
			f.service.WithClock(time.Now)
			plan.CreatedAt = time.Now()
			if got, _ := f.service.CheckAutomaticStep(context.Background(), plan); got != processing.DeliveryWait {
				t.Fatalf("verdict = %v, want wait", got)
			}
			plan.CreatedAt = time.Now().Add(-3 * time.Hour)
			if got, err := f.service.CheckAutomaticStep(context.Background(), plan); got != processing.DeliveryDrop || err != nil {
				t.Fatalf("after the deadline: verdict = %v, %v", got, err)
			}
		})
	}
}

// Item 30: a conversion that follows another step converts that step's result,
// so it holds no format of the source model.
func TestAChainedConversionHoldsNoSourceFormat1398(t *testing.T) {
	for name, tc := range map[string]struct {
		first string
		pays  bool
	}{
		"after a pending step": {processing.Pending, true},
		"after a running step": {processing.Running, true},
		"after a done step":    {processing.Succeeded, true},
		// Nothing changed the model, so the source itself is converted.
		"after a skipped step": {processing.Skipped, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := untouched1345(t)
			f.store.plans["chain"] = processing.Plan{ID: "chain", OwnerID: "owner", SessionID: "session-owner", SourceTaskID: "meshy-task",
				Origin: processing.OriginAgent, State: processing.Running, Steps: []processing.Step{
					{OfferingID: "meshy/processing/retexture", State: tc.first},
					{OfferingID: meshyConvert, Input: json.RawMessage(`{"target_formats":["fbx"]}`), State: processing.Pending},
				}}
			if paid := f.paidFor1345(t, "fbx"); paid != tc.pays {
				t.Fatalf("the platform paid for fbx = %v, want %v", paid, tc.pays)
			}
		})
	}
}

// Items 18 and 33: a run that may have been charged stands only for the formats
// it was asked for. Once those arrived, the platform fills in the others.
func TestAPossibleChargeHoldsOnlyItsFormats1398(t *testing.T) {
	f := failedDirect1345(t, &generation.Failure{Ambiguous: true}, generation.RefetchEligibility{Reason: generation.RefetchNotApplicable})
	if f.paidFor1345(t, "obj") {
		t.Fatal("one run is one charge: the platform paid beside a possible one")
	}
	f.addConversionTask("direct-second", "owner", "session-owner", meshyConvert, fbxInput1345,
		generation.TaskSucceeded, conversionAt(2), assetSpec{role: "model", variant: "fbx"})
	if !f.paidFor1345(t, "obj") {
		t.Fatal("formats that were never asked for stay missing")
	}
}

// Items 7 and 12 for a paused completion plan: the person canceled its run, and
// continuing it runs the conversion again.
func TestPausedPlanNamesItsCanceledCharge1398(t *testing.T) {
	for charge, want := range map[generation.CanceledCharge]Charge{
		generation.CanceledUncharged: "", generation.CanceledMayBeCharged: ChargePossible, generation.CanceledCharged: ChargeConfirmed,
	} {
		f := failedConvert330(t)
		for id, plan := range f.store.plans {
			plan.State, plan.Failure = processing.Paused, processing.ReasonTaskCanceled
			plan.Steps[0].State, plan.Steps[0].Failure = processing.Paused, processing.ReasonTaskCanceled
			f.store.plans[id] = plan
		}
		task := f.tasks["convert-failed"]
		task.State, task.Failure = generation.TaskCanceled, nil
		f.tasks[task.ID] = task
		f.eligibility[task.ID] = generation.RefetchEligibility{SourceTaskID: task.ID, Reason: generation.RefetchNotApplicable, ChargedAmount: meshyCharge1337(), CanceledCharge: charge}
		run := convertStep330(t, f.coverage1337(t)).CanceledRun
		if (run != nil) != (want != "") || run != nil && (run.Charge != want || !run.Canceled || (run.Amount != nil) != (want == ChargeConfirmed)) {
			t.Fatalf("%q: canceled run = %#v", charge, run)
		}
	}
}

// A known price is named whichever run came last: a newer run of unknown outcome
// does not hide it.
func TestAKnownChargeIsNotHiddenByAPossibleOne1398(t *testing.T) {
	for name, minute := range map[string]int{"possible one last": 0, "possible one first": 2} {
		t.Run(name, func(t *testing.T) {
			f := failedDirect1345(t, &generation.Failure{Ambiguous: true}, generation.RefetchEligibility{Reason: generation.RefetchNotApplicable})
			f.addDirect1345("direct-charged", `"fbx"`, minute, generation.RefetchEligibility{Reason: generation.RefetchExpired})
			coverage := f.coverage1337(t)
			if run := rowRun1398(t, coverage, "fbx"); run == nil || run.Charge != ChargeConfirmed || run.Amount == nil || coverage.CompletionCharge != ChargeConfirmed {
				t.Fatalf("last run = %#v, completion charge = %q", run, coverage.CompletionCharge)
			}
		})
	}
}

// The person converted again after a plan of unknown outcome, and that run
// failed without a charge: the earlier one may still have been charged.
func TestALaterFreeFailureKeepsThePossibleCharge1398(t *testing.T) {
	for name, retryable := range map[string]bool{"retryable": true, "given up": false} {
		t.Run(name, func(t *testing.T) {
			f := failedConvert330(t)
			first := ""
			for id, plan := range f.store.plans {
				first = id
				plan.Failure, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.ReasonSubmitUnknown, processing.ReasonSubmitUnknown, false
				f.store.plans[id] = plan
			}
			task := f.tasks["convert-failed"]
			task.Failure = &generation.Failure{Class: generation.FailureSubmissionUnknown, Ambiguous: true}
			f.tasks[task.ID] = task
			clear(f.eligibility)
			f.eligibility[task.ID] = generation.RefetchEligibility{SourceTaskID: task.ID, Reason: generation.RefetchNotApplicable}
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
				t.Fatal(err)
			}
			for id, plan := range f.store.plans {
				if id != first {
					plan.State, plan.Failure = processing.Failed, processing.ReasonSubmitRejected
					plan.Steps[0].State, plan.Steps[0].Failure, plan.Steps[0].Retryable = processing.Failed, processing.ReasonSubmitRejected, retryable
					f.store.plans[id] = plan
				}
			}
			if run := rowRun1398(t, f.coverage1337(t), "fbx"); run == nil || run.Charge != ChargePossible {
				t.Fatalf("last run = %#v", run)
			}
		})
	}
}

// A Catalog may declare several paid routes. The one that comes later does not
// pay for a format the first was kept from.
func TestNoLaterPaidRouteConvertsAChargedFormat1398(t *testing.T) {
	for name, failure := range map[string]*generation.Failure{"possible": {Ambiguous: true}, "charged": {Charged: true}} {
		t.Run(name, func(t *testing.T) {
			f := failedDirect1345(t, failure, generation.RefetchEligibility{Reason: generation.RefetchNotApplicable})
			delivery := &f.service.schema
			delivery.Conversions = slices.Clone(delivery.Conversions)
			first := slices.IndexFunc(delivery.Conversions, func(c catalog.ModelConversionSchema) bool { return c.OfferingID == string(meshyConvert) })
			for index := range delivery.Conversions {
				if route := &delivery.Conversions[index]; route.OfferingID == string(remeshOffering) {
					route.Retired, route.Auto, route.MaxNativeAmount = false, catalog.ConversionAutoPaid, delivery.Conversions[first].MaxNativeAmount
				}
			}
			delivery.AutoCompletion.RouteOrder = append(slices.Clone(delivery.AutoCompletion.RouteOrder), string(remeshOffering))
			f.unavailable[remeshOffering] = false
			if f.paidFor1345(t, "fbx") {
				t.Fatal("the platform paid by the next route")
			}
		})
	}
}
