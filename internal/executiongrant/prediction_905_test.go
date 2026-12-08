package executiongrant

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// predictionCase is one next view of a 2D series and the session around it.
type predictionCase struct {
	name       string
	mode       string
	capability string
	// consented: the strict mode's proof that a person approved the first view.
	consented bool
	// window: the session's approved steps, to put the view on the window point.
	window   int
	recharge bool
	extra    int
	metered  bool
	credits  int
	// threshold is the approve mode's per-step credit rule (manual_credits_threshold), 0 for off.
	threshold int
	// quote is the frozen native quote, nil for a step priced in credits.
	quote *schema.NativeQuote
	// plan is the session's production plan, nil for none.
	plan *budget.Summary
	// reservable is false when the plan's atomic reservation would refuse the amount.
	want       bool
	wantReason string
}

func (tc predictionCase) build() (Service, *fakeProductionBudgets) {
	store, budgets := budgetStep(tc.capability)
	store.snapshot.ExtraCredits = tc.extra
	store.snapshot.EstimatedCredits = tc.credits
	store.snapshot.CreditsMetered = tc.metered
	store.snapshot.NativeQuote = tc.quote
	if tc.plan != nil {
		budgets.found, budgets.summary = true, *tc.plan
		// What the reservation checks in its own transaction: the amount against the room
		// of its unit, the same number the prediction reads from the summary.
		amount := store.snapshot.BudgetAmount()
		if unit, ok := tc.plan.Unit(amount.Unit); amount.Micros > 0 && (!ok || amount.Micros > unit.Remaining) {
			budgets.over = true
		}
	}
	approved := tc.window
	service := Service{Grants: budgets, Prepared: budgets, Policy: seriesPolicy().WithCreditsThreshold(tc.threshold), Budgets: budgets,
		Modes:            &modeReader{mode: tc.mode},
		SessionPaidSteps: func(context.Context, string, string) (int, error) { return approved, nil }}
	if tc.recharge {
		service.Recharge = func(context.Context, string, string, string) (string, error) { return "task-charged", nil }
	}
	return service, budgets
}

func (tc predictionCase) ctx() context.Context {
	if tc.consented {
		return ConsentedSeries(context.Background())
	}
	return ContinuingSeries(context.Background())
}

func nativeQuote(extra string) *schema.NativeQuote {
	quote := &schema.NativeQuote{Version: 1, Unit: "tripo.credit", UnitLabel: "Tripo credits",
		BaseAmount: "10", ExtraAmount: extra, TotalAmount: "10"}
	if extra != "0" {
		quote.TotalAmount = "10.5"
		quote.Components = []schema.NativeCharge{{ID: "quality", Label: "Quality", Amount: extra}}
	}
	return quote
}

func activePlan(capability string, limit, reserved int) *budget.Summary {
	return &budget.Summary{ID: "pb_1", State: budget.StateActive, Units: legacyUnits(limit, 0, reserved),
		Plan: budget.Plan{Title: "骑士", Steps: []budget.PlanStep{{Capability: capability, Estimate: budget.Legacy(7)}}}}
}

// #905: PredictSeriesStep answers what the real request of the same step would
// do, for every rule that can leave a later view of a series to a person, and
// it writes nothing. The same case is run for real on a second, identical
// store, so a rule changed in one place and not the other fails here.
func TestPredictSeriesStepAnswersWhatTheRealRequestWouldDo(t *testing.T) {
	exhausted := activePlan("image-to-image", 20, 0)
	exhausted.State = budget.StateExhausted
	for _, tc := range []predictionCase{
		{name: "auto approves a later view", mode: "auto", capability: "image-to-image", want: true},
		{name: "auto at the window point still goes on", mode: "auto", capability: "image-to-image", window: 100, want: true},
		{name: "auto leaves a recharge to the person", mode: "auto", capability: "image-to-image", recharge: true,
			want: false, wantReason: PredictRechargeGuard},
		{name: "auto with extra credits and a cost goes on", mode: "auto", capability: "image-to-image",
			extra: 3, credits: 9, metered: true, want: true},
		{name: "strict without consent asks", mode: "manual", capability: "image-to-image",
			want: false, wantReason: PredictPersonRules},
		{name: "strict with consent goes on", mode: "manual", capability: "image-to-image", consented: true, want: true},
		{name: "strict consent still leaves a recharge", mode: "manual", capability: "image-to-image", consented: true,
			recharge: true, want: false, wantReason: PredictRechargeGuard},
		{name: "strict consent still asks for extra credits", mode: "manual", capability: "image-to-image",
			consented: true, extra: 2, credits: 9, metered: true, want: false, wantReason: PredictPersonRules},
		{name: "strict consent never covers a 3D step", mode: "manual", capability: "image-to-3d", consented: true,
			want: false, wantReason: PredictPersonRules},
		{name: "approve without a plan goes on", mode: "budget", capability: "image-to-image", want: true},
		{name: "approve without a plan asks for a 3D step", mode: "budget", capability: "image-to-3d",
			want: false, wantReason: BudgetReasonNoPlan},
		{name: "approve leaves a recharge", mode: "budget", capability: "image-to-image", recharge: true,
			plan: activePlan("image-to-image", 100, 0), want: false, wantReason: PredictRechargeGuard},
		{name: "a plan that covers the view with room pays for it", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, plan: activePlan("image-to-image", 100, 10), want: true},
		{name: "a plan without room does not stop a series view", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, plan: activePlan("image-to-image", 20, 15), want: true},
		{name: "a plan that does not name the capability does not stop a series view", mode: "budget",
			capability: "image-to-image", credits: 7, metered: true, plan: activePlan("text-to-3d", 100, 0), want: true},
		{name: "a used-up plan does not stop a series view", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, plan: exhausted, want: true},
		{name: "a metered view the server cannot price is the person's", mode: "budget", capability: "image-to-image",
			metered: true, credits: 0, plan: activePlan("image-to-image", 100, 0), want: false, wantReason: BudgetReasonUnpriced},
		// manual_credits_threshold (the approve mode's per-step credit rule): a plan that skips
		// a series view hands it to the mode's own rules, the threshold among them.
		{name: "approve without a plan leaves a step at the threshold", mode: "budget", capability: "image-to-image",
			credits: 7, threshold: 5, want: false, wantReason: BudgetReasonNoPlan},
		{name: "approve without a plan goes on below the threshold", mode: "budget", capability: "image-to-image",
			credits: 7, threshold: 50, want: true},
		{name: "a plan that skips the view still leaves a step at the threshold", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, threshold: 5, plan: activePlan("image-to-image", 20, 15), want: false, wantReason: BudgetReasonOver},
		{name: "an off-plan view at the threshold is left to the person", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, threshold: 5, plan: activePlan("text-to-3d", 100, 0), want: false, wantReason: BudgetReasonOffPlan},
		{name: "a used-up plan goes on below the threshold", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, threshold: 50, plan: exhausted, want: true},
		{name: "a plan that covers the view pays for it whatever the threshold", mode: "budget", capability: "image-to-image",
			credits: 7, metered: true, threshold: 5, plan: activePlan("image-to-image", 100, 10), want: true},
		{name: "auto ignores the threshold", mode: "auto", capability: "image-to-image", credits: 7, threshold: 5, want: true},
		// A native quote with an extra part is the strict mode's to approve; one without goes on.
		{name: "strict consent asks for a native quote with an extra part", mode: "manual", capability: "image-to-image",
			consented: true, quote: nativeQuote("0.5"), want: false, wantReason: PredictPersonRules},
		{name: "strict consent goes on with a native quote without an extra part", mode: "manual", capability: "image-to-image",
			consented: true, quote: nativeQuote("0"), want: true},
		{name: "auto goes on with a native quote that has an extra part", mode: "auto", capability: "image-to-image",
			quote: nativeQuote("0.5"), want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			predicting, budgets := tc.build()
			prediction, err := predicting.PredictSeriesStep(tc.ctx(), SeriesStepQuery{
				OwnerID: "owner-a", SessionID: "session-a", PreparedInputID: "prepared-a", Consented: tc.consented})
			if err != nil {
				t.Fatal(err)
			}
			if prediction.AutoApproved != tc.want || prediction.Reason != tc.wantReason {
				t.Fatalf("prediction = %+v, want approved=%v reason=%q", prediction, tc.want, tc.wantReason)
			}
			if budgets.approve != 0 || budgets.approved != 0 || budgets.grant.Status != Pending {
				t.Fatalf("the prediction wrote: reservations=%d approvals=%d grant=%+v", budgets.approve, budgets.approved, budgets.grant)
			}
			// The real request of the same step on an identical store.
			deciding, real := tc.build()
			result, err := deciding.ApplyPolicyDecision(tc.ctx(), real.grant)
			if err != nil {
				t.Fatal(err)
			}
			if got := result.Outcome == PolicyOutcomeApproved && result.Grant.Status == Approved; got != prediction.AutoApproved {
				t.Fatalf("the prediction said approved=%v, the request %+v (grant %+v)", prediction.AutoApproved, result, result.Grant)
			}
		})
	}
}

// #905: a prediction is conservative where it cannot be exact, and it refuses a
// request that is not the caller's.
func TestPredictSeriesStepIsConservativeAndChecksIdentity(t *testing.T) {
	query := SeriesStepQuery{OwnerID: "owner-a", SessionID: "session-a", PreparedInputID: "prepared-a"}
	store, _ := budgetStep("image-to-image")
	// No mode reader: the grant would stay pending, so it is not approved.
	service := Service{Grants: store, Prepared: store, Policy: seriesPolicy()}
	if got, err := service.PredictSeriesStep(context.Background(), query); err != nil || got.AutoApproved || got.Reason != PredictUnmodeled {
		t.Fatalf("without a mode reader = %+v %v", got, err)
	}
	// The internal steps mode is decided by the owner's 3D step setting, which the
	// prediction does not model: it never promises an approval there.
	service.Modes = &modeReader{mode: "steps"}
	service.Policy = seriesPolicy().WithSteps(approvalpolicy.StepsPolicy{Counted: []string{"image-to-3d"}})
	if got, err := service.PredictSeriesStep(context.Background(), query); err != nil || got.AutoApproved || got.Reason != PredictUnmodeled {
		t.Fatalf("the steps mode = %+v %v", got, err)
	}
	service.Policy = seriesPolicy()
	// A frozen input of another session is a conflict, not an answer.
	service.Modes = &modeReader{mode: "auto"}
	other := query
	other.SessionID = "session-b"
	if _, err := service.PredictSeriesStep(context.Background(), other); !errors.Is(err, ErrConflict) {
		t.Fatalf("another session's input = %v, want a conflict", err)
	}
	if _, err := service.PredictSeriesStep(context.Background(), SeriesStepQuery{OwnerID: "owner-a"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an empty query = %v, want invalid", err)
	}
}
