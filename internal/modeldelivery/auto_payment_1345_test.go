package modeldelivery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// plannedConvert1345 is a plan of two steps, made by the Agent or in the
// browser, whose conversion to FBX was not submitted yet (#1345 item 22).
func plannedConvert1345(f *refetchFixture, state, failure string, steps ...string) {
	plan := processing.Plan{ID: "two-steps", OwnerID: "owner", SessionID: "session-owner", SourceTaskID: "meshy-task",
		Origin: processing.OriginAgent, State: state, Failure: failure, Steps: []processing.Step{
			{OfferingID: "meshy/processing/retexture", State: steps[0]},
			{OfferingID: meshyConvert, Input: json.RawMessage(`{"target_formats":["fbx"]}`), State: steps[1]},
		}}
	f.store.plans[plan.ID] = plan
}

// untouched1345 is the GLB-only model without any conversion yet.
func untouched1345(t *testing.T) *refetchFixture {
	t.Helper()
	f := canceledDirect1345(t, generation.CanceledUncharged)
	delete(f.tasks, "direct-canceled")
	return f
}

func TestAutoCompletionLeavesAFormatToAnUnfinishedPlan1345(t *testing.T) {
	pending, succeeded := processing.Pending, processing.Succeeded
	for name, tc := range map[string]struct {
		state, failure string
		steps          []string
		pays           bool
	}{
		"not started":          {pending, "", []string{pending, pending}, false},
		"first step running":   {processing.Running, "", []string{processing.Running, pending}, false},
		"conversion queued":    {pending, "", []string{succeeded, pending}, false},
		"waiting for approval": {processing.Paused, processing.ReasonConsentRequired, []string{succeeded, processing.Paused}, false},
		"failed":               {processing.Failed, processing.ReasonTaskFailed, []string{processing.Failed, pending}, true},
		"canceled":             {processing.Paused, processing.ReasonTaskCanceled, []string{processing.Paused, pending}, true},
		"conversion skipped":   {processing.Running, "", []string{processing.Running, processing.Skipped}, true},
		"finished":             {succeeded, "", []string{succeeded, succeeded}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := untouched1345(t)
			plannedConvert1345(f, tc.state, tc.failure, tc.steps...)
			if paid := f.paidFor1345(t, "fbx"); paid != tc.pays {
				t.Fatalf("the platform paid for fbx = %v, want %v", paid, tc.pays)
			}
		})
	}
}

// The person still converts the format in one step while such a plan waits, and
// the free route still runs.
func TestAnUnfinishedPlanHoldsNothingElse1345(t *testing.T) {
	f := untouched1345(t)
	plannedConvert1345(f, processing.Paused, processing.ReasonConsentRequired, processing.Succeeded, processing.Paused)
	if fbx := formatByID(t, f.coverage1337(t), "fbx"); fbx.Status != StatusObtainable || fbx.Reason != reasonNotConverted {
		t.Fatalf("fbx = %#v", fbx)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
	f = untouched1345(t)
	f.unavailable[generatedGltf] = false
	plannedConvert1345(f, processing.Pending, "", processing.Pending, processing.Pending)
	if !f.paidFor1345(t, "gltf") || len(f.store.plans) != 2 {
		t.Fatalf("plans = %#v", f.store.plans)
	}
}

// deletedFixture1345 adds the kernel's read of deleted, charged Tasks.
type deletedFixture1345 struct {
	*refetchFixture
	deleted []generation.Task
	err     error
}

func (f *deletedFixture1345) DeletedChargedTasks(context.Context, generation.OwnerID, string, []generation.OfferingID) ([]generation.Task, error) {
	return f.deleted, f.err
}

// #1345 item 25: a deleted conversion still tells what it may have cost.
func TestAutoCompletionAfterADeletedConversion1345(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*deletedFixture1345)
		pays   bool
	}{
		"may be charged": {func(*deletedFixture1345) {}, false},
		"of another model": {func(f *deletedFixture1345) {
			f.deleted[0].Input = json.RawMessage(`{"source_asset":"another-model","target_formats":["fbx"]}`)
		}, true},
		"not charged": {func(f *deletedFixture1345) { f.deleted = nil }, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &deletedFixture1345{refetchFixture: canceledDirect1345(t, generation.CanceledMayBeCharged)}
			f.deleted = []generation.Task{f.tasks["direct-canceled"]}
			delete(f.tasks, "direct-canceled")
			f.service.gateway = f
			tc.change(f)
			if paid := f.paidFor1345(t, "fbx"); paid != tc.pays {
				t.Fatalf("the platform paid for fbx = %v, want %v", paid, tc.pays)
			}
			if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil && !tc.pays {
				t.Fatalf("the person cannot convert: %v", err)
			}
		})
	}
	t.Run("unreadable", func(t *testing.T) {
		f := &deletedFixture1345{refetchFixture: untouched1345(t), err: errors.New("database is locked")}
		f.service.gateway = f
		store := newMemoryAutoCompletions()
		f.service.WithAutoCompletions(store)
		record := AutoCompletionRecord{TaskID: "meshy-task", OwnerID: "owner", State: AutoStatePending}
		if _, err := f.service.reconcileAutoCompletion(context.Background(), record); err == nil || len(f.store.plans) != 0 {
			t.Fatalf("err = %v, plans = %#v", err, f.store.plans)
		}
		if !f.coverage1337(t).CanComplete {
			t.Fatal("the format list is affected")
		}
	})
}

// #1345 item 24: what may happen to the platform's own plan when it is about to
// be submitted.
func TestAutomaticStepIsJudgedByTodaysRuns1345(t *testing.T) {
	const wait, submit, drop = processing.DeliveryWait, processing.DeliverySubmit, processing.DeliveryDrop
	direct := func(state generation.TaskState, charge generation.CanceledCharge, failure *generation.Failure, specs ...assetSpec) func(*refetchFixture) {
		return func(f *refetchFixture) {
			task := f.addConversionTask("direct", "owner", "session-owner", meshyConvert, fbxInput1345, state, conversionAt(1), specs...)
			task.Failure = failure
			f.tasks[task.ID] = task
			f.eligibility[task.ID] = generation.RefetchEligibility{SourceTaskID: task.ID, Reason: generation.RefetchNotApplicable, CanceledCharge: charge}
		}
	}
	all := `{"source_asset":"meshy-task-a0"}`
	for name, tc := range map[string]struct {
		change func(*refetchFixture)
		want   processing.DeliveryVerdict
		fails  bool
	}{
		"nothing else ran":        {func(*refetchFixture) {}, submit, false},
		"direct run going":        {direct(generation.TaskRunning, "", nil), wait, false},
		"canceled, maybe charged": {direct(generation.TaskCanceled, generation.CanceledMayBeCharged, nil), drop, false},
		"canceled, not charged":   {direct(generation.TaskCanceled, generation.CanceledUncharged, nil), submit, false},
		"failed, unknown":         {direct(generation.TaskFailed, "", &generation.Failure{Ambiguous: true}), drop, false},
		"failed, not charged":     {direct(generation.TaskFailed, "", &generation.Failure{Class: generation.FailureRejected}), submit, false},
		"failed, charged":         {direct(generation.TaskFailed, "", &generation.Failure{Charged: true}), drop, false},
		"delivered one format":    {direct(generation.TaskSucceeded, "", nil, assetSpec{role: "model", variant: "fbx"}), submit, false},
		"delivered them all": {func(f *refetchFixture) {
			var specs []assetSpec
			for _, variant := range []string{"fbx", "obj", "usdz", "stl", "3mf"} {
				specs = append(specs, assetSpec{role: "model", variant: variant})
			}
			f.addConversionTask("direct", "owner", "session-owner", meshyConvert, all, generation.TaskSucceeded, conversionAt(1), specs...)
			f.addConversionTask("gltf", "owner", "session-owner", generatedGltf, all, generation.TaskSucceeded, conversionAt(1), assetSpec{role: "model", variant: "gltf"})
		}, drop, false},
		"another plan converts": {func(f *refetchFixture) {
			f.store.plans["agent-plan"] = processing.Plan{ID: "agent-plan", OwnerID: "owner", SessionID: "session-owner", SourceTaskID: "meshy-task",
				State: processing.Pending, Steps: []processing.Step{{OfferingID: meshyConvert, Input: json.RawMessage(`{"target_formats":["fbx"]}`), State: processing.Pending}}}
		}, drop, false},
		"a longer plan converts": {func(f *refetchFixture) {
			plannedConvert1345(f, processing.Running, "", processing.Running, processing.Pending)
		}, drop, false},
		"source deleted": {func(f *refetchFixture) { delete(f.tasks, "meshy-task") }, drop, false},
		"charge unreadable": {func(f *refetchFixture) {
			direct(generation.TaskCanceled, "", nil)(f)
			f.eligibilityErr = errors.New("database is locked")
		}, wait, true},
		"tasks unreadable": {func(f *refetchFixture) { f.listErr = errors.New("database is locked") }, wait, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := untouched1345(t)
			if !f.paidFor1345(t, "fbx") {
				t.Fatal("no automatic plan")
			}
			var plan processing.Plan
			for _, plan = range f.store.plans {
			}
			tc.change(f)
			got, err := f.service.CheckAutomaticStep(context.Background(), plan)
			if got != tc.want || (err != nil) != tc.fails {
				t.Fatalf("verdict = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

// A dropped plan gives the formats back: the person converts them in one step,
// and the platform makes no other plan.
func TestADroppedAutomaticPlanHoldsNothing1345(t *testing.T) {
	f := untouched1345(t)
	if !f.paidFor1345(t, "fbx") {
		t.Fatal("no automatic plan")
	}
	for id, plan := range f.store.plans {
		plan.State, plan.Failure = processing.Failed, processing.ReasonSubmitRejected
		plan.Steps[0].State, plan.Steps[0].Failure = processing.Failed, processing.ReasonSubmitRejected
		f.store.plans[id] = plan
	}
	if f.paidFor1345(t, "fbx") {
		t.Fatal("the platform planned the dropped run again")
	}
	if fbx := formatByID(t, f.coverage1337(t), "fbx"); fbx.Status != StatusObtainable {
		t.Fatalf("fbx = %#v", fbx)
	}
	if _, err := f.service.Complete(context.Background(), "owner", "meshy-task", "fbx"); err != nil {
		t.Fatal(err)
	}
}
