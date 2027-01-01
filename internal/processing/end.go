package processing

import (
	"context"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// end is the person's way out of a paused plan that cannot, or shall not, go on
// (#1432), for example because its service was switched off. It needs no
// Offering and never submits: the paused step fails for good, so the plan holds
// its model no more. A step that may still have a running paid Task is not
// ended: ErrReconcileUndetermined says so, and the plan stays as it was.
func (s *Service) end(ctx context.Context, plan Plan) (Plan, error) {
	if plan.Failure == ReasonCheckpointFailed {
		return s.endAtCheckpoint(ctx, plan)
	}
	for index := range plan.Steps {
		step := &plan.Steps[index]
		if step.State != Paused || !step.Resumable {
			continue
		}
		reason := ReasonEndedUnverified
		// A canceled step's Task was seen in that final state.
		if step.Failure != ReasonTaskCanceled {
			proved, err := s.neverSubmitted(ctx, plan, index)
			if err != nil {
				return Plan{}, fmt.Errorf("%w: %w", ErrReconcileUndetermined, err)
			}
			if proved {
				reason = ReasonEnded
			} else if gone, err := s.taskGone(ctx, plan, index); err != nil {
				return Plan{}, fmt.Errorf("%w: %w", ErrReconcileUndetermined, err)
			} else if !gone {
				return Plan{}, ErrReconcileUndetermined
			}
		}
		step.SubmissionUncertain, step.Retryable, step.QueuedUntil = false, false, nil
		err := s.stop(ctx, &plan, step, Failed, reason)
		return plan, err
	}
	return Plan{}, ErrConflict
}

// endAtCheckpoint ends a plan that a failed check stopped after a step that
// succeeded (#1490). No step is paused then: the one that would run next fails
// instead, so that no step after the check is ever submitted. Every remaining
// step must be proved never submitted. With none left there is nothing to end:
// continuing past the check completes the plan for free.
func (s *Service) endAtCheckpoint(ctx context.Context, plan Plan) (Plan, error) {
	next := -1
	for index, step := range plan.Steps {
		if step.State == Succeeded || step.State == Skipped {
			continue
		}
		if !unstarted(step) {
			return Plan{}, ErrReconcileUndetermined
		}
		if proved, err := s.neverSubmitted(ctx, plan, index); err != nil {
			return Plan{}, fmt.Errorf("%w: %w", ErrReconcileUndetermined, err)
		} else if !proved {
			return Plan{}, ErrReconcileUndetermined
		}
		if next < 0 {
			next = index
		}
	}
	if next < 0 {
		return Plan{}, ErrConflict
	}
	// The check's result stays; its reason no longer says why the plan stopped.
	resolveCheckpointFailures(&plan)
	err := s.stop(ctx, &plan, &plan.Steps[next], Failed, ReasonEnded)
	return plan, err
}

// taskGone reports a step whose key has no Task now and can get none, though it
// may have had one: its grant is bound, so its Task was written and has been
// removed since, or a check already found no Task (ReasonReconciledAbsent) and
// no submission is claiming the grant. That is enough to end the step, never to
// submit it again.
func (s *Service) taskGone(ctx context.Context, plan Plan, index int) (bool, error) {
	step, key := plan.Steps[index], stepIdempotencyKey(plan, index)
	if step.TaskID != "" {
		return false, nil
	}
	var status executiongrant.Status
	if s.grants != nil {
		var err error
		if status, err = s.grants.RetireKey(ctx, string(plan.OwnerID), key); err != nil {
			return false, err
		}
	}
	if status == executiongrant.Claimed || status != executiongrant.Bound && step.Failure != ReasonReconciledAbsent {
		return false, nil
	}
	_, err := s.gateway.LookupByIdempotency(ctx, plan.OwnerID, key)
	if generation.IsCode(err, generation.ErrNotFound) {
		return true, nil
	}
	return false, err
}
