package processing

import (
	"context"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// DeliveryVerdict is what may happen to the automatic step of a delivery plan
// that is about to be submitted (#1345).
type DeliveryVerdict int

const (
	// DeliveryWait: another run or plan converts the same formats, so how it
	// ends is not known yet. It is the zero value: an unread verdict submits
	// nothing. The check itself ends the wait at its deadline, and at once when
	// that plan waits for a person (#1398).
	DeliveryWait DeliveryVerdict = iota
	// DeliverySubmit: the formats are still owed and nothing paid for them.
	DeliverySubmit
	// DeliveryDrop: the formats arrived, an earlier run was or may have been
	// charged for them, a paused plan converts them, or the deadline passed. The
	// platform does not pay.
	DeliveryDrop
)

// DeliveryCheck reads the verdict for a delivery plan from today's Tasks and
// plans. The model delivery service answers it; processing only asks.
type DeliveryCheck func(context.Context, Plan) (DeliveryVerdict, error)

// WithDeliveryCheck makes every automatic step of a delivery plan be judged
// right before it is submitted. The plan was made when the formats were
// missing; it may have been queued since, behind a run a person or the Agent
// started for the same formats. Without a check such a step is submitted.
func (s *Service) WithDeliveryCheck(check DeliveryCheck) *Service {
	s.deliveryCheck = check
	return s
}

// automaticStep reports a step the platform is about to pay for by itself: the
// first attempt of a delivery plan, approved by the delivery policy. An attempt
// that a person retried or continued is theirs (see personContinues) and is
// never judged.
func automaticStep(plan *Plan, step *Step) bool {
	return plan.Origin == OriginDelivery && step.Retry == 0 && !step.SubmissionUncertain &&
		step.AuthorizationRef == step.PolicyDecidedRef
}

// personContinues marks the continued step of a delivery plan as the person's
// (#1345): its grant is no longer the one the policy decided, or, when it has
// none yet, it is a new attempt under a new key, as a retry is. Such a step was
// never submitted and has no approved grant that reserves the old key.
func personContinues(plan Plan, step *Step) {
	if plan.Origin != OriginDelivery || step.SubmissionUncertain {
		return
	}
	step.PolicyDecidedRef = ""
	if step.AuthorizationRef == "" && step.PreparedInputID == "" && step.Retry == 0 {
		step.IdempotencyKey = ""
		step.Retry++
	}
}

// offeringChanged stops a step whose Offering or price is no longer the frozen
// one. The caller just read that no Task has the step's key, so an automatic
// step was never submitted: it ends and gives its formats back (#1398). Paused,
// it would hold them for good, because its approved grant stays bound to the old
// price and no continue is accepted. Any other step waits for the person.
func (s *Service) offeringChanged(ctx context.Context, plan *Plan, step *Step) error {
	if automaticStep(plan, step) {
		return s.stop(ctx, plan, step, Failed, ReasonDeliverySkipped)
	}
	return s.stop(ctx, plan, step, Paused, ReasonOfferingChanged)
}

// checkDelivery judges an automatic step. It reports true when the step is
// settled for this round: queued for another look, or ended without a
// submission. The ended plan holds no format, so a person can convert it.
func (s *Service) checkDelivery(ctx context.Context, plan *Plan, step *Step) (bool, error) {
	if s.deliveryCheck == nil || !automaticStep(plan, step) {
		return false, nil
	}
	verdict, err := s.deliveryCheck(ctx, *plan)
	if err != nil {
		// Whether the formats were paid for is unknown now: look again later.
		s.logger.Warn("核对自动补齐步骤失败，稍后再试", "plan_id", plan.ID, "error", err)
		verdict = DeliveryWait
	}
	switch verdict {
	case DeliverySubmit:
		return false, nil
	case DeliveryDrop:
		s.logger.Info("自动补齐步骤不再需要、可能已扣过费、要等用户处理或已到时限，不提交", "plan_id", plan.ID, "source_task_id", plan.SourceTaskID)
		return true, s.stop(ctx, plan, step, Failed, ReasonDeliverySkipped)
	}
	until := time.Now().UTC().Add(generation.ConversionRetryAfter)
	step.QueuedUntil = &until
	plan.UpdatedAt = time.Now().UTC()
	return true, s.savePlan(ctx, plan)
}
