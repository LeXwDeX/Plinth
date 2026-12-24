package processing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// A failed step's result may be fetched again for free (#295). While that runs,
// and once it delivered, no new paid attempt of the step may start (#1356). The
// kernel judges the refetch (Gateway.AttemptRefetch); this file only applies
// it to a plan.

const (
	// ReasonRetryRefetching: the result of an attempt of this step is being
	// fetched again. The retry comes back by itself when that ends without it.
	ReasonRetryRefetching = "plan_retry_refetching"
	// ReasonRetryDelivered: that refetch delivered. The plan does not take the
	// result over; further steps start from the fetched model in a new plan.
	ReasonRetryDelivered = "plan_retry_delivered"
)

var (
	ErrRetryRefetching = fmt.Errorf("%w: the step's result is being fetched again", ErrConflict)
	ErrRetryDelivered  = fmt.Errorf("%w: the step's result was fetched again", ErrConflict)
)

// attempts lists the Tasks that ran this step as it is now, oldest first.
func attempts(step Step) []generation.TaskID {
	tasks := slices.Clone(step.RetriedTaskIDs)
	if step.TaskID != "" {
		tasks = append(tasks, step.TaskID)
	}
	return tasks
}

// refetchHold says whether a free refetch of an earlier attempt forbids another
// paid one: ErrRetryDelivered with the attempt whose result was fetched,
// ErrRetryRefetching while one runs. Any other error is a failed read, on which
// nothing may be paid either. A deleted attempt holds as long as its refetch exists.
func (s *Service) refetchHold(ctx context.Context, owner generation.OwnerID, tasks []generation.TaskID) (generation.TaskID, error) {
	running := false
	for _, id := range tasks {
		view, err := s.gateway.AttemptRefetch(ctx, owner, id)
		switch {
		case generation.IsCode(err, generation.ErrNotFound):
		case err != nil:
			return "", err
		case view.Reason == generation.RefetchDelivered:
			return id, ErrRetryDelivered
		case view.RefetchTaskID != "":
			running = true
		}
	}
	if running {
		return "", ErrRetryRefetching
	}
	return "", nil
}

// showRefetchHold projects a hold on the step as the plan is shown. A paused
// step waits for a running refetch and can be continued after it; one whose
// result was delivered is shown as that failed attempt, so its result is found.
// It reports false when nothing holds the step or that cannot be read now.
func (s *Service) showRefetchHold(ctx context.Context, plan *Plan, index int) bool {
	attempt, err := s.refetchHold(ctx, plan.OwnerID, attempts(plan.Steps[index]))
	if !errors.Is(err, ErrRetryDelivered) && !errors.Is(err, ErrRetryRefetching) {
		return false
	}
	plan.Steps = slices.Clone(plan.Steps)
	shown := &plan.Steps[index]
	shown.Retryable, shown.Resumable = false, false
	shown.Failure = ReasonRetryRefetching
	if attempt != "" {
		shown.TaskID, shown.State, plan.State = attempt, Failed, Failed
		shown.Failure = ReasonRetryDelivered
	}
	plan.Failure = shown.Failure
	return true
}

// holdRetry stops a retry that was accepted before the refetch started, just
// before it is prepared or submitted. It stays queued while the refetch runs;
// once that delivered the step is the failed attempt again and nothing is paid.
func (s *Service) holdRetry(ctx context.Context, plan *Plan, step *Step) (held bool, err error) {
	attempt, err := s.refetchHold(ctx, plan.OwnerID, attempts(*step))
	switch {
	case errors.Is(err, ErrRetryDelivered):
		step.RetriedTaskIDs = slices.DeleteFunc(attempts(*step), func(id generation.TaskID) bool { return id == attempt })
		step.TaskID, step.AuthorizationRef, step.QueuedUntil = attempt, "", nil
		step.SubmissionUncertain, step.Retryable = false, true
		return true, s.stop(ctx, plan, step, Failed, ReasonTaskFailed)
	case errors.Is(err, ErrRetryRefetching):
		until := time.Now().UTC().Add(generation.ConversionRetryAfter)
		step.QueuedUntil, plan.UpdatedAt = &until, time.Now().UTC()
		return true, s.savePlan(ctx, plan)
	}
	return false, err
}
