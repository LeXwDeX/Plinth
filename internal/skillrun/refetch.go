package skillrun

import (
	"context"
	"errors"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// A failed step's result may be fetched again for free (#295). While that runs,
// and once it delivered, no new paid attempt of the step may start (#1421). The
// kernel judges the refetch (GenerationGateway.AttemptRefetch).

var (
	ErrRefetching = fmt.Errorf("%w: the step's result is being fetched again", ErrConflict)
	ErrRefetched  = fmt.Errorf("%w: the step's result was fetched again", ErrConflict)
)

// RefetchHeld says whether err is a free refetch holding a paid attempt.
func RefetchHeld(err error) bool {
	return errors.Is(err, ErrRefetching) || errors.Is(err, ErrRefetched)
}

// RefetchHold says whether a free refetch of any attempt of the step forbids
// another paid one: ErrRefetched or ErrRefetching, with the refetch Task. Any
// other error is a failed read, on which nothing may be paid either.
func (r *Runtime) RefetchHold(ctx context.Context, owner generation.OwnerID, session, runID string, step Step) (generation.TaskID, error) {
	tasks, err := r.attemptTasks(ctx, owner, session, runID, step)
	if err != nil {
		return "", err
	}
	refetch, err := generation.HoldingRefetch(ctx, r.Generation, owner, tasks)
	switch {
	case err != nil:
		return "", err
	case refetch.Reason == generation.RefetchDelivered:
		return refetch.RefetchTaskID, ErrRefetched
	case refetch.RefetchTaskID != "":
		return refetch.RefetchTaskID, ErrRefetching
	}
	return "", nil
}

// holdSubmit is RefetchHold for an approved attempt about to be paid for: its
// approval is given back once the result was delivered.
func (r *Runtime) holdSubmit(ctx context.Context, owner generation.OwnerID, execution Execution, runID, request string) error {
	_, err := r.RefetchHold(ctx, owner, execution.SessionID, runID, execution.Step)
	if errors.Is(err, ErrRefetched) {
		_ = r.Grants.AbandonRefusedGrant(context.WithoutCancel(ctx), string(owner), request)
	}
	return err
}

// attemptTasks lists the Tasks of the step's attempts, oldest first. A restart
// clears the step's Task, so an earlier attempt's is read from its own grant.
func (r *Runtime) attemptTasks(ctx context.Context, owner generation.OwnerID, session, runID string, step Step) ([]generation.TaskID, error) {
	var tasks []generation.TaskID
	if step.Attempt > 0 {
		reader, ok := r.Grants.Grants.(executiongrant.OperationGrantReader)
		if !ok {
			return nil, fmt.Errorf("%w: earlier attempts cannot be read", ErrInvalid)
		}
		for attempt := range step.Attempt {
			operation, _, planStep := StepIdentityAt(runID, step.Spec.Key, attempt)
			grant, found, err := reader.GetExecutionGrantByOperation(ctx, string(owner), session, operation, planStep)
			if err != nil {
				return nil, err
			}
			if found && grant.TaskID != "" {
				tasks = append(tasks, generation.TaskID(grant.TaskID))
			}
		}
	}
	if step.TaskID != "" {
		tasks = append(tasks, step.TaskID)
	}
	return tasks, nil
}
