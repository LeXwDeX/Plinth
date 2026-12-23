package modeldelivery

import (
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1081: the automatic completion bounds a paid route in the unit it is priced
// in. A ceiling of another unit is no ceiling, units are never added, and what a
// Task spent before its route was priced natively still counts.

// convertRoute returns the shipped paid route of the fixture, to change its bound.
func (f *autoFixture) convertRoute(t *testing.T) *catalog.ModelConversionSchema {
	t.Helper()
	for index := range f.service.schema.Conversions {
		if f.service.schema.Conversions[index].OfferingID == string(meshyConvert) {
			return &f.service.schema.Conversions[index]
		}
	}
	t.Fatal("no Meshy Convert route")
	return nil
}

func (f *autoFixture) convertPlans(t *testing.T, task generation.TaskID) int {
	t.Helper()
	count := 0
	for _, plan := range f.plansOf(t, task) {
		if plan.Steps[0].OfferingID == meshyConvert {
			count++
		}
	}
	return count
}

func TestAutoCompletionBoundsANativeRouteInItsOwnUnit1081(t *testing.T) {
	meshy := func(amount string) *catalog.ModelDeliveryAmountLimit {
		return &catalog.ModelDeliveryAmountLimit{Unit: "meshy.credit", Amount: amount}
	}
	cases := []struct {
		name   string
		adjust func(*catalog.ModelConversionSchema, *catalog.ModelDeliveryAutoCompletionSchema)
		record AutoCompletionRecord
		plans  int
		reason string
	}{
		{name: "the shipped ceilings", plans: 1},
		{name: "a run bound equal to the price",
			adjust: func(c *catalog.ModelConversionSchema, _ *catalog.ModelDeliveryAutoCompletionSchema) {
				c.MaxNativeAmount = meshy("1")
			}, plans: 1},
		{name: "a run bound under the price",
			adjust: func(c *catalog.ModelConversionSchema, _ *catalog.ModelDeliveryAutoCompletionSchema) {
				c.MaxNativeAmount = meshy("0.5")
			}, reason: autoReasonPriceUnbounded},
		{name: "a run bound in legacy credits only",
			adjust: func(c *catalog.ModelConversionSchema, _ *catalog.ModelDeliveryAutoCompletionSchema) {
				c.MaxNativeAmount, c.MaxCredits = nil, 30
			}, reason: autoReasonPriceUnbounded},
		{name: "a run bound in another supplier's unit",
			adjust: func(c *catalog.ModelConversionSchema, _ *catalog.ModelDeliveryAutoCompletionSchema) {
				c.MaxNativeAmount = &catalog.ModelDeliveryAmountLimit{Unit: "tripo.credit", Amount: "30"}
			}, reason: autoReasonPriceUnbounded},
		{name: "no task ceiling in the unit",
			adjust: func(_ *catalog.ModelConversionSchema, a *catalog.ModelDeliveryAutoCompletionSchema) {
				a.MaxNativeAmountsPerTask = nil
			}, reason: autoReasonPaidSpent},
		{name: "the task's own spend leaves no room",
			adjust: func(_ *catalog.ModelConversionSchema, a *catalog.ModelDeliveryAutoCompletionSchema) {
				a.MaxPaidRunsPerTask = 5
			},
			record: AutoCompletionRecord{PaidRuns: 1, PaidNative: []budget.Amount{{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 29_500_000}}},
			reason: autoReasonPaidSpent},
		{name: "another unit's spend is not added",
			adjust: func(_ *catalog.ModelConversionSchema, a *catalog.ModelDeliveryAutoCompletionSchema) {
				a.MaxPaidRunsPerTask = 5
			},
			record: AutoCompletionRecord{PaidRuns: 1, PaidNative: []budget.Amount{{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 30_000_000}}},
			plans:  1},
		// Before the upgrade the run was counted in legacy credits: the same Task
		// is not paid for a second time.
		{name: "a run paid in legacy credits before the upgrade",
			record: AutoCompletionRecord{PaidRuns: 1, PaidCredits: 1}, reason: autoReasonPaidSpent},
		{name: "a legacy ceiling used up before the upgrade",
			adjust: func(_ *catalog.ModelConversionSchema, a *catalog.ModelDeliveryAutoCompletionSchema) {
				a.MaxPaidRunsPerTask = 5
			},
			record: AutoCompletionRecord{PaidRuns: 1, PaidCredits: 30}, reason: autoReasonPaidSpent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAutoFixture(t)
			f.unavailable[generatedGltf] = true
			if tc.adjust != nil {
				tc.adjust(f.convertRoute(t), &f.service.schema.AutoCompletion)
			}
			task := f.meshyGlbOnly("meshy-task", "owner")
			record := tc.record
			record.TaskID, record.OwnerID, record.State = task.ID, task.OwnerID, AutoStatePending
			record.NextRunAt = f.clock.Add(-time.Second)
			f.record(record)
			f.reconcile(t)
			if got := f.convertPlans(t, task.ID); got != tc.plans {
				t.Fatalf("paid plans = %d, want %d (record %+v)", got, tc.plans, f.recordOf(t, task.ID))
			}
			after := f.recordOf(t, task.ID)
			if tc.plans == 0 && (after.Reason != tc.reason || after.PaidRuns != tc.record.PaidRuns) {
				t.Fatalf("record = %+v, want %s and nothing more paid", after, tc.reason)
			}
			// Past every bound the person still completes in one step (#700).
			coverage, err := f.service.Coverage(t.Context(), generation.OwnTasks("owner"), task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.plans == 0 && (!coverage.CanComplete || len(coverage.PriceTotals) != 1 ||
				coverage.PriceTotals[0].Unit != "meshy.credit" || coverage.PriceTotals[0].Amount != "1") {
				t.Fatalf("coverage = %+v, want the one-step completion at 1 meshy.credit", coverage)
			}
		})
	}
}

// A completion that runs the free local converter next to the paid one names the
// one price there is, not a legacy bucket at 0.
func TestCompletionTotalsLeaveOutAFreeConversion1081(t *testing.T) {
	f := newFixture(t)
	task := f.meshyGlbOnly("meshy-task", "owner")
	coverage, err := f.service.Coverage(t.Context(), generation.OwnTasks("owner"), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(coverage.Steps) != 2 || len(coverage.PriceTotals) != 1 ||
		coverage.PriceTotals[0] != (schema.NativeAmount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Amount: "1"}) {
		t.Fatalf("steps = %d totals = %+v", len(coverage.Steps), coverage.PriceTotals)
	}
}

// A failed run that was billed says so in its own unit, so the retry still warns
// that it charges again.
func TestFailedNativeConvertNamesItsCharge1081(t *testing.T) {
	f := failedConvert330(t)
	charge := &schema.NativeAmount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Amount: "1"}
	f.eligibility["convert-failed"] = generation.RefetchEligibility{SourceTaskID: "convert-failed", Eligible: true, ChargedAmount: charge}
	coverage, err := f.service.Coverage(t.Context(), generation.OwnTasks("owner"), "meshy-task")
	if err != nil {
		t.Fatal(err)
	}
	if step := convertStep330(t, coverage); step.ChargedCredits != 0 || step.ChargedAmount == nil || *step.ChargedAmount != *charge {
		t.Fatalf("step = %+v", step)
	}
}
