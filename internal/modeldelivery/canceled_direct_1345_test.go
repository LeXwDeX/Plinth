package modeldelivery

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1345 item 11: canceling a conversion the Agent started directly stops the
// platform, not the provider, which may finish the job and charge for it.

const fbxInput1345 = `{"source_asset":"meshy-task-a0","target_formats":["fbx"]}`

// canceledDirect1345 is a direct FBX conversion the person canceled.
func canceledDirect1345(t *testing.T, charge generation.CanceledCharge) *refetchFixture {
	t.Helper()
	f := failedConvert330(t)
	clear(f.store.plans)
	delete(f.tasks, "convert-failed")
	f.addConversionTask("direct-canceled", "owner", "session-owner", meshyConvert, fbxInput1345, generation.TaskCanceled, conversionAt(1))
	f.eligibility["direct-canceled"] = generation.RefetchEligibility{SourceTaskID: "direct-canceled",
		Reason: generation.RefetchNotApplicable, ChargedAmount: meshyCharge1337(), CanceledCharge: charge}
	return f
}

// paidFor1345 reports whether the platform started a run for the format.
func (f *refetchFixture) paidFor1345(t *testing.T, format string) bool {
	t.Helper()
	before := maps.Clone(f.store.plans)
	f.runAuto1337(t, "meshy-task")
	for id, plan := range f.store.plans {
		if _, old := before[id]; !old && slices.Contains(f.service.requestedFormats(plan, ""), format) {
			return true
		}
	}
	return false
}

func TestAutoCompletionAfterACanceledDirectConversion1345(t *testing.T) {
	for name, tc := range map[string]struct {
		charge generation.CanceledCharge
		change func(*refetchFixture, *generation.Task)
		pays   bool
	}{
		"submitted":       {charge: generation.CanceledMayBeCharged},
		"charged":         {charge: generation.CanceledCharged},
		"never submitted": {charge: generation.CanceledUncharged, pays: true},
		"free of charge": {generation.CanceledMayBeCharged, func(_ *refetchFixture, task *generation.Task) {
			task.Offering.CreditsMetered, task.Offering.NativePricing = false, nil
		}, true},
		// A plan with more steps than the conversion holds no format, so its
		// canceled conversion counts like a direct one.
		"step of a longer plan": {charge: generation.CanceledMayBeCharged, change: func(f *refetchFixture, task *generation.Task) {
			task.IdempotencyKey = "processing:longer-plan:1:0"
			f.store.plans["longer-plan"] = processing.Plan{ID: "longer-plan", OwnerID: task.OwnerID, SessionID: task.SessionID,
				SourceTaskID: "meshy-task", State: processing.Paused, Failure: processing.ReasonTaskCanceled, Steps: []processing.Step{
					{OfferingID: "meshy/processing/remesh", State: processing.Succeeded},
					{OfferingID: task.Offering.ID, State: processing.Paused, Failure: processing.ReasonTaskCanceled, TaskID: task.ID},
				}}
		}},
		"deleted meanwhile": {generation.CanceledMayBeCharged, func(f *refetchFixture, _ *generation.Task) {
			f.eligibilityErr = &generation.Error{Code: generation.ErrNotFound}
		}, true},
		"unreadable": {generation.CanceledMayBeCharged, func(f *refetchFixture, _ *generation.Task) {
			f.eligibilityErr = errors.New("database is locked")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := canceledDirect1345(t, tc.charge)
			if tc.change != nil {
				task := f.tasks["direct-canceled"]
				tc.change(f, &task)
				f.tasks[task.ID] = task
			}
			if paid := f.paidFor1345(t, "fbx"); paid != tc.pays {
				t.Fatalf("the platform paid for fbx = %v, want %v", paid, tc.pays)
			}
		})
	}
}

// Another run delivered the format, before or after the canceled one: the
// platform still fills the others.
func TestCanceledDirectConversionOfADeliveredFormatBlocksNothing1345(t *testing.T) {
	for name, minute := range map[string]int{"delivered before": 0, "delivered after": 2} {
		t.Run(name, func(t *testing.T) {
			f := canceledDirect1345(t, generation.CanceledMayBeCharged)
			f.addConversionTask("direct-delivered", "owner", "session-owner", meshyConvert, fbxInput1345,
				generation.TaskSucceeded, conversionAt(minute), assetSpec{role: "model", variant: "fbx"})
			if !f.paidFor1345(t, "obj") {
				t.Fatal("the other formats were not filled")
			}
			if fbx := formatByID(t, f.coverage1337(t), "fbx"); fbx.Status != StatusAvailable || fbx.TaskID != "direct-delivered" {
				t.Fatalf("fbx = %#v", fbx)
			}
		})
	}
}

// A canceled paid conversion to glTF does not hold the free local route to it.
func TestCanceledPaidConversionKeepsTheFreeRoute1345(t *testing.T) {
	f := canceledDirect1345(t, generation.CanceledUncharged)
	delete(f.tasks, "direct-canceled")
	f.unavailable[generatedGltf] = false
	f.addConversionTask("tripo-canceled", "owner", "session-owner", tripoConvert,
		`{"source_task":"meshy-task","format":"GLTF"}`, generation.TaskCanceled, conversionAt(1))
	f.eligibility["tripo-canceled"] = generation.RefetchEligibility{SourceTaskID: "tripo-canceled",
		Reason: generation.RefetchNotApplicable, ChargedCredits: 5, CanceledCharge: generation.CanceledMayBeCharged}
	f.runAuto1337(t, "meshy-task")
	for _, plan := range f.store.plans {
		if plan.Steps[0].OfferingID == generatedGltf {
			return
		}
	}
	t.Fatalf("the free route did not run: %#v", f.store.plans)
}

// What the format list says: a proven charge is named, a possible one is not
// claimed, and the person converts again in one step either way.
func TestCanceledDirectConversionInTheFormatList1345(t *testing.T) {
	for charge, want := range map[generation.CanceledCharge]struct {
		named  bool
		reason string
		charge Charge
	}{
		generation.CanceledUncharged:    {false, reasonNotConverted, ""},
		generation.CanceledMayBeCharged: {false, reasonConversionCanceled, ChargePossible},
		generation.CanceledCharged:      {true, reasonConversionCanceled, ChargeConfirmed},
	} {
		t.Run("charge "+string(charge), func(t *testing.T) {
			f := canceledDirect1345(t, charge)
			coverage := f.coverage1337(t)
			if step := convertStep330(t, coverage); (step.ChargedAmount != nil) != want.named || step.State != "" || step.Refetch != nil || !coverage.CanComplete {
				t.Fatalf("step = %#v can_complete = %v", step, coverage.CanComplete)
			}
			if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusObtainable || fbx.Reason != want.reason ||
				(fbx.LastRun != nil) != (want.charge != "") || fbx.LastRun != nil && (!fbx.LastRun.Canceled || fbx.LastRun.Charge != want.charge || (fbx.LastRun.Amount != nil) != want.named) {
				t.Fatalf("fbx = %#v, last run = %#v", fbx, fbx.LastRun)
			}
			if obj := formatByID(t, coverage, "obj"); obj.LastRun != nil || obj.Reason != reasonNotConverted || coverage.CompletionCharge != want.charge {
				t.Fatalf("obj = %#v, completion charge = %q", obj, coverage.CompletionCharge)
			}
			// The HTTP layer hides the charge from another reader (#1363); the
			// canceled Task itself is in nobody's list.
			if raw, err := json.Marshal(coverage); err != nil || strings.Contains(string(raw), "direct-canceled") {
				t.Fatalf("the canceled task is listed: %s, %v", raw, err)
			}
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A completion plan whose step the person canceled is paused and holds its
// formats as before, whatever the canceled Task may have cost.
func TestCanceledStepOfACompletionPlanIsUnchanged1345(t *testing.T) {
	f := canceledDirect1345(t, generation.CanceledCharged)
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
	for id, plan := range f.store.plans {
		plan.State, plan.Failure = processing.Paused, processing.ReasonTaskCanceled
		plan.Steps[0].State, plan.Steps[0].Failure, plan.Steps[0].TaskID = processing.Paused, processing.ReasonTaskCanceled, "direct-canceled"
		f.store.plans[id] = plan
		task := f.tasks["direct-canceled"]
		task.IdempotencyKey = "processing:" + plan.ID + ":0:0"
		f.tasks[task.ID] = task
	}
	coverage := f.coverage1337(t)
	if step := convertStep330(t, coverage); step.State != processing.Paused || step.ChargedAmount != nil {
		t.Fatalf("step = %#v", step)
	}
	if fbx := formatByID(t, coverage, "fbx"); fbx.Status != StatusConverting {
		t.Fatalf("fbx = %#v", fbx)
	}
}
