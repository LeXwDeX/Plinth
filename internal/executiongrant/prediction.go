package executiongrant

import (
	"context"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
)

// Why PredictSeriesStep expects the step to wait for a person. A plan's own
// reasons (BudgetReasonOffPlan, BudgetReasonOver, BudgetReasonUnpriced,
// BudgetReasonNoPlan) are returned as they are.
const (
	// PredictRechargeGuard: the #294 guard holds the step (it would charge again).
	PredictRechargeGuard = "recharge_guard"
	// PredictPersonRules: the mode's own rules (capability list, credit
	// threshold, extra spend, unpriced step) leave the step to a person.
	PredictPersonRules = "person_rules"
	// PredictUnmodeled: the mode or the wiring is one the prediction does not
	// model (no mode reader, the internal steps mode): it answers "a person" so
	// the caller never promises an approval it cannot foresee.
	PredictUnmodeled = "unmodeled"
	// PredictCanceledTurn: the person stopped a Task in the turn (#1444).
	PredictCanceledTurn = "canceled_turn"
)

// SeriesStepQuery names the next step of a bounded 2D series an Agent turn would
// request (#905): the owner's session and the step's frozen input. Consented
// says the caller proved a person approved the group's first step (the strict
// mode's ConsentedSeries); without it the strict mode asks for every Agent step.
type SeriesStepQuery struct {
	OwnerID         string
	SessionID       string
	PreparedInputID string
	Consented       bool
	// TurnID is the Agent turn that asks for the step.
	TurnID string
}

// SeriesStepPrediction is what the session would do with that step.
type SeriesStepPrediction struct {
	// AutoApproved is true when requesting the step as an Agent step of the
	// series (RequestAgentGrantWithBudget under ContinuingSeries, or
	// ConsentedSeries) would approve it by the policy or the plan right away.
	AutoApproved bool
	// Reason says why not, one of the Predict* values or a budget reason; empty
	// when AutoApproved.
	Reason string
}

// PredictSeriesStep foresees, without writing anything, whether the session
// would approve the step by itself if an Agent turn requested it as the next
// view of a series (#905). It reads the frozen snapshot, the approval mode, the
// #294 guard and the production plan and runs the same rules as
// ApproveByPolicyDecision (leftToPerson, rechargeHeld, the plan's coverage), but
// it never creates a grant, reserves plan credits or counts toward a window: a
// series is counted, not stopped, by the window (ContinuingSeries).
//
// It is a prediction, not a decision. The plan's totals are the ones last
// settled (a reservation whose Task just ended may still be counted, so an
// edge case reads "over" and is left to a person, the safe side), and another
// request may use the room between the prediction and the real request: the
// real request decides, and a grant it leaves pending is the caller's fallback.
func (s Service) PredictSeriesStep(ctx context.Context, query SeriesStepQuery) (SeriesStepPrediction, error) {
	if s.Grants == nil || s.Prepared == nil || query.OwnerID == "" || query.SessionID == "" ||
		query.PreparedInputID == "" {
		return SeriesStepPrediction{}, ErrInvalid
	}
	if s.Modes == nil {
		return SeriesStepPrediction{Reason: PredictUnmodeled}, nil
	}
	mode, err := s.Modes.SessionApprovalMode(ctx, query.OwnerID, query.SessionID)
	if err != nil {
		return SeriesStepPrediction{}, err
	}
	normalized := s.Policy.NormalizeMode(mode)
	snapshot, err := s.Prepared.GetExecutionPreparedSnapshot(ctx, query.OwnerID, query.PreparedInputID)
	if err != nil {
		return SeriesStepPrediction{}, err
	}
	if snapshot.ID != query.PreparedInputID || snapshot.OwnerID != query.OwnerID || snapshot.SessionID != query.SessionID {
		return SeriesStepPrediction{}, ErrConflict
	}
	// The step the turn would request: an Agent step of a series, eligible for the
	// session's plan (RequestAgentGrantWithBudget).
	grant := Grant{
		Identity: Identity{OwnerID: query.OwnerID, SessionID: query.SessionID, OfferingID: snapshot.OfferingID,
			OfferingRevision: snapshot.OfferingRevision, PreparedInputID: snapshot.ID, PreparedInputHash: snapshot.InputHash},
		Source: AgentPending, BudgetEligible: true, Status: Pending,
	}
	if query.Consented {
		ctx = ConsentedSeries(ctx)
	} else {
		ctx = ContinuingSeries(ctx)
	}
	held, err := s.rechargeHeld(ctx, grant, snapshot)
	if err != nil {
		return SeriesStepPrediction{}, err
	}
	if held {
		return SeriesStepPrediction{Reason: PredictRechargeGuard}, nil
	}
	if !snapshot.NativeQuote.Zero() {
		canceled, err := s.TurnCanceled(ctx, query.OwnerID, query.SessionID, query.TurnID, snapshot.OfferingID)
		if err != nil {
			return SeriesStepPrediction{}, err
		}
		if canceled {
			return SeriesStepPrediction{Reason: PredictCanceledTurn}, nil
		}
	}
	if normalized == approvalpolicy.ModeSteps {
		return SeriesStepPrediction{Reason: PredictUnmodeled}, nil
	}
	if normalized == approvalpolicy.ModeBudget {
		verdict, err := s.predictBudgetPolicy(ctx, grant, snapshot)
		if err != nil {
			return SeriesStepPrediction{}, err
		}
		if verdict.handled {
			skip := !verdict.approved && seriesView(ctx) &&
				s.Policy.SeriesContinuation(normalized, snapshot.Capability) == approvalpolicy.SeriesEveryView &&
				(verdict.reason == BudgetReasonOffPlan || verdict.reason == BudgetReasonOver)
			if !skip {
				return SeriesStepPrediction{AutoApproved: verdict.approved, Reason: verdict.reason}, nil
			}
			// A plan that does not cover a view of a series does not stop it: the view
			// follows the mode's own rules below (#808).
			leave, err := s.leftToPerson(ctx, mode, normalized, grant, snapshot)
			if err != nil {
				return SeriesStepPrediction{}, err
			}
			if leave {
				return SeriesStepPrediction{Reason: verdict.reason}, nil
			}
			return SeriesStepPrediction{AutoApproved: true}, nil
		}
	}
	leave, err := s.leftToPerson(ctx, mode, normalized, grant, snapshot)
	if err != nil {
		return SeriesStepPrediction{}, err
	}
	if leave {
		reason := PredictPersonRules
		if normalized == approvalpolicy.ModeBudget {
			reason = BudgetReasonNoPlan
		}
		return SeriesStepPrediction{Reason: reason}, nil
	}
	return SeriesStepPrediction{AutoApproved: true}, nil
}

// planVerdict is what the production plan alone would do with a step.
type planVerdict struct {
	// handled: the plan decides the step (approves it or leaves it to a person);
	// false when the session has no plan that applies and the mode's rules decide.
	handled  bool
	approved bool
	reason   string
}

// predictBudgetPolicy is applyBudgetPolicy without its write: the same checks in
// the same order, ending where applyBudgetPolicy would reserve the amount, where
// it only compares the amount with what the plan still has in its unit.
func (s Service) predictBudgetPolicy(ctx context.Context, grant Grant, snapshot PreparedSnapshot) (planVerdict, error) {
	if s.Budgets == nil {
		return planVerdict{}, nil
	}
	summary, found, err := s.Budgets.ProductionBudgetSummary(ctx, grant.OwnerID, grant.SessionID)
	if err != nil {
		return planVerdict{}, err
	}
	if !found || (summary.State != budget.StateActive && summary.State != budget.StateExhausted) {
		return planVerdict{}, nil
	}
	if !summary.Plan.Allows(snapshot.Capability, grant.OfferingID) {
		return planVerdict{handled: true, reason: BudgetReasonOffPlan}, nil
	}
	if summary.State == budget.StateExhausted {
		return planVerdict{handled: true, reason: BudgetReasonOver}, nil
	}
	amount := snapshot.BudgetAmount()
	if snapshot.CreditsMetered && amount.Micros <= 0 {
		return planVerdict{handled: true, reason: BudgetReasonUnpriced}, nil
	}
	if _, ok := s.Grants.(BudgetGrantStore); !ok {
		return planVerdict{handled: true, reason: BudgetReasonNoPlan}, nil
	}
	if amount.Micros > 0 {
		unit, limited := summary.Unit(amount.Unit)
		if !limited || amount.Micros > unit.Remaining {
			return planVerdict{handled: true, reason: BudgetReasonOver}, nil
		}
	}
	return planVerdict{handled: true, approved: true}, nil
}
