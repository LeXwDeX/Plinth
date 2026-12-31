package processing

import (
	"context"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// StaleInputs is implemented by a Gateway that can tell a frozen input today's
// Catalog refuses (#1358). Without it only a refused submission shows it.
type StaleInputs interface {
	PreparedStale(generation.PreparedInput) bool
}

func (s *Service) staleInput(prepared generation.PreparedInput) bool {
	judge, ok := s.gateway.(StaleInputs)
	return ok && judge.PreparedStale(prepared)
}

// outdated reports a step frozen under an older Catalog: its input is stale, or
// the Offering's revision or quote (its labels too, as the kernel compares it)
// moved. An unreadable input is not judged.
func (s *Service) outdated(ctx context.Context, owner generation.OwnerID, step *Step, offering generation.Offering) (bool, error) {
	credits, quote, err := processingPrice(offering, step.Input)
	if err != nil {
		return false, err
	}
	if credits != step.EstimatedCredits || !schema.SameNativeQuote(quote, step.NativeQuote) || offering.Revision != step.Revision {
		return true, nil
	}
	if step.PreparedInputID == "" {
		return false, nil
	}
	prepared, err := s.gateway.GetPreparedInput(ctx, owner, step.PreparedInputID)
	return err == nil && s.staleInput(prepared), nil
}

// Price is one step's price as a plan read shows it: credits, or the quote of an
// Offering priced in its provider's own unit.
type Price struct {
	EstimatedCredits int                 `json:"estimated_credits"`
	NativeQuote      *schema.NativeQuote `json:"native_quote,omitempty"`
}

// MarshalJSON names a price of zero credits, as Step does: without the field it
// would read as unknown.
func (p Price) MarshalJSON() ([]byte, error) {
	type plain Price
	return schema.MarshalPriceProjection(plain(p), p.NativeQuote != nil, "estimated_credits")
}

func stepPrice(step Step) Price { return Price{step.EstimatedCredits, step.NativeQuote} }

// same compares what is charged; a renamed label is not another price.
func (p Price) same(other Price) bool {
	return p.EstimatedCredits == other.EstimatedCredits && schema.SameNativePrice(p.NativeQuote, other.NativeQuote)
}

// todaysPrice is the price a step would be frozen at now.
func (s *Service) todaysPrice(step Step) (Price, bool) {
	offering, ok := s.catalog.Get(step.OfferingID)
	if !ok {
		return Price{}, false
	}
	input, err := refrozenStepInput(offering, step.Input)
	if err != nil {
		return Price{}, false
	}
	credits, quote, err := processingPrice(offering, input)
	return Price{credits, quote}, err == nil
}

// sawTodaysPrice reports a continue made at the price the step is frozen at now.
// Any other one stops at plan_offering_changed with that price, whatever the
// approval mode, and the next continue pays it (#1358).
func (s *Service) sawTodaysPrice(command ResumeCommand, step Step) bool {
	today, ok := s.todaysPrice(step)
	return ok && seenPrice(step, command.ExpectedPrice).same(today)
}

// seenPrice is the price the person's request names, else the stored one.
func seenPrice(step Step, expected *Price) Price {
	if expected != nil {
		return *expected
	}
	return stepPrice(step)
}

// showTodaysPrice puts the price a continue or a retry would freeze on the step
// as it is shown, in place of the one it was frozen at. Its revision
// stays the frozen one and the stored step is not changed; a price that cannot
// be worked out now leaves the old one.
func (s *Service) showTodaysPrice(step *Step) {
	if today, ok := s.todaysPrice(*step); ok {
		step.EstimatedCredits, step.NativeQuote = today.EstimatedCredits, today.NativeQuote
	}
}

// neverSubmitted proves that the step's key has no Task and that its grant
// admits none, the only ground on which a step may be prepared again under a new
// key: the grant is denied first, in the transaction a submission would have to
// claim it in, and only then no Task may have the key. Only this plan could ask
// for a grant of the old identity again, and it leaves that identity in the save
// that follows. Everything else (the grant is claimed or bound, is missing though
// the step was approved or sent, or cannot be read) is no proof, and nothing may
// be submitted again.
func (s *Service) neverSubmitted(ctx context.Context, plan Plan, index int) (bool, error) {
	step := &plan.Steps[index]
	if step.TaskID != "" {
		return false, nil
	}
	key := stepIdempotencyKey(plan, index)
	var status executiongrant.Status
	if s.grants != nil {
		var err error
		if status, err = s.grants.RetireKey(ctx, string(plan.OwnerID), key); err != nil {
			return false, err
		}
	}
	if status != executiongrant.Denied && (status != "" || step.AuthorizationRef != "" || step.SubmissionUncertain) {
		return false, nil
	}
	_, err := s.gateway.LookupByIdempotency(ctx, plan.OwnerID, key)
	if generation.IsCode(err, generation.ErrNotFound) {
		return true, nil
	}
	return false, err
}

// platformsStep reports a step the platform approved by itself and no person
// took over. Once it is certain that it was never submitted, continuing it ends
// the plan and gives its formats back instead of paying (#1358).
func platformsStep(plan *Plan, step *Step) bool {
	return step.AuthorizationRef != "" && automaticStep(plan, step)
}

// unfreeze drops the frozen identity of a step that neverSubmitted proved. The
// next attempt has a new key; the caller sets what the step waits for.
func unfreeze(step *Step) {
	step.TaskID, step.PreparedInputID, step.PreparedInputHash, step.AuthorizationRef = "", "", "", ""
	step.OperationID, step.PlanStepID, step.IdempotencyKey = "", "", ""
	step.PolicyDecidedRef, step.SubmissionUncertain, step.QueuedUntil = "", false, nil
	step.Retry++
}

// continueOutdated is the person's continue of a step frozen under an older
// Catalog (#1358). shown says that the person saw today's
// price; without it the step only takes that price and waits.
func (s *Service) continueOutdated(ctx context.Context, plan Plan, index int, expectedRevision string, shown bool) (Plan, error) {
	proved, err := s.neverSubmitted(ctx, plan, index)
	if err != nil {
		return Plan{}, err
	}
	if !proved {
		return Plan{}, ErrReconcileFrozenChanged
	}
	step := &plan.Steps[index]
	step.SubmissionUncertain = false
	if platformsStep(&plan, step) {
		err := s.stop(ctx, &plan, step, Failed, ReasonDeliverySkipped)
		return plan, err
	}
	return s.freezeAgain(ctx, plan, index, expectedRevision, shown)
}

// maxRefreezes is how often in a row the worker prepares one step again by
// itself. An input that is stale each time it is submitted would otherwise go
// round for good, uncharged (#1443); after that the step waits for the person.
const maxRefreezes = 3

// submissionRefused handles the kernel's refusal of a submission before it
// wrote anything (generation.ErrNotSubmitted). advance has just compared the
// revision and the price with today's, so an input that is only stale is
// prepared again at the price it had, maxRefreezes times in a row; any other
// refusal waits for the person.
func (s *Service) submissionRefused(ctx context.Context, plan *Plan, index int) error {
	step := &plan.Steps[index]
	proved, err := s.neverSubmitted(ctx, *plan, index)
	if err != nil {
		s.logger.Warn("无法确认步骤从未提交，不重新提交", "plan_id", plan.ID, "error", err)
	}
	if !proved {
		return s.stop(ctx, plan, step, Paused, ReasonSubmitUnknown)
	}
	prepared, readErr := s.gateway.GetPreparedInput(ctx, plan.OwnerID, step.PreparedInputID)
	step.SubmissionUncertain = false
	if platformsStep(plan, step) {
		return s.stop(ctx, plan, step, Failed, ReasonDeliverySkipped)
	}
	unfreeze(step)
	if readErr != nil || !s.staleInput(prepared) || step.Refreezes >= maxRefreezes {
		return s.stop(ctx, plan, step, Paused, ReasonPrepareUnavailable)
	}
	step.Refreezes++
	plan.UpdatedAt = time.Now().UTC()
	return s.savePlan(ctx, plan)
}
