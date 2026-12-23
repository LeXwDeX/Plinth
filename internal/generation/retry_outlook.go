package generation

import (
	"context"
	"errors"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// RetryVerdict says what the person's retry of a failed Task is (#1348). A
// failed refetch was free and submitted nothing, so its retry can only be a new
// run of the source Task's step: it follows the source's rules. For any other
// Task the source is the Task itself.
type RetryVerdict string

const (
	// RetryAllowed: the source was a standalone Task. The retry is a new
	// run of it, paid when ChargesAgain is set.
	RetryAllowed RetryVerdict = "allowed"
	// RetryPlanStep: the source was one step of a processing plan, a
	// skill run or a three-view group, which owns the step's retry and delivers
	// its result. A standalone retry would be a paid Task outside of it.
	RetryPlanStep RetryVerdict = "plan_step"
	// RetryDelivered: the source's result was delivered since
	// (ResultTaskID), so there is nothing to pay for again.
	RetryDelivered RetryVerdict = "delivered"
)

// RetryOutlook is where the person goes on after a Task failed that is a
// refetch, a step of another flow, or a standalone Task with proof of a charge.
// Any other failure has none and keeps its ordinary retry. The kernel's task
// reads fill it; it is not stored. The retry service and the clients read this
// one judgment.
type RetryOutlook struct {
	SourceTaskID TaskID `json:"source_task_id"`
	// Refetchable: the source's result can still be fetched again for free
	// (RefetchEligibility.Eligible of the source).
	Refetchable bool         `json:"refetchable"`
	Retry       RetryVerdict `json:"retry"`
	// ChargesAgain: a new run bills under the Offering as it is declared now.
	ChargesAgain bool `json:"charges_again,omitempty"`
	// PlanID names the processing plan of a plan_step source; empty for a step
	// of another flow. Conversion says the step converts a model's format, so
	// the model's format list holds its retry.
	PlanID     string `json:"plan_id,omitempty"`
	Conversion bool   `json:"conversion,omitempty"`
	// ResultTaskID is the Task that holds the delivered result.
	ResultTaskID TaskID `json:"result_task_id,omitempty"`
	// ChargedCredits or ChargedAmount is what the source was charged, as in
	// RefetchEligibility; neither when it is unknown, was free or its provider
	// never finished a result.
	ChargedCredits int                  `json:"charged_credits,omitempty"`
	ChargedAmount  *schema.NativeAmount `json:"charged_amount,omitempty"`
}

// withRetryOutlook fills the outlook of the failed Tasks that have one, reading
// the refetch bindings once per session.
func (m *Module) withRetryOutlook(ctx context.Context, tasks []Task) error {
	type scope struct {
		owner   OwnerID
		session string
	}
	bound := map[scope]map[TaskID]TaskID{}
	for index := range tasks {
		task := &tasks[index]
		if task.State != TaskFailed {
			continue
		}
		key := scope{task.OwnerID, task.SessionID}
		sources, read := bound[key]
		if !read {
			var err error
			if sources, err = m.SessionRefetchSources(ctx, task.OwnerID, task.SessionID); err != nil {
				return err
			}
			bound[key] = sources
		}
		source, refetch := sources[task.ID]
		if !refetch {
			// Its card offers a retry only then; there is nothing to judge otherwise.
			if !UserRetryable(task.Failure) {
				continue
			}
			source = task.ID
		}
		outlook, charged, err := m.retryOutlook(ctx, task.OwnerID, task.ID, source)
		if !refetch && IsCode(err, ErrNotFound) {
			continue // deleted since it was read; the rest of the list stands
		}
		if err != nil {
			return err
		}
		if refetch || charged || outlook.Retry == RetryPlanStep {
			task.RetryOutlook = &outlook
		}
	}
	return nil
}

// retryOutlook judges one failed Task by its source, and says whether a charge
// of the source is proven: its provider finished a billed result, or itself
// reported the charge of the failed job (#1329). The source is never a refetch
// itself: refetchCandidate offers none for a refetch Task.
func (m *Module) retryOutlook(ctx context.Context, owner OwnerID, taskID, sourceID TaskID) (outlook RetryOutlook, charged bool, err error) {
	outlook = RetryOutlook{SourceTaskID: sourceID, Retry: RetryAllowed}
	view, aggregate, _, err := m.refetchCandidate(ctx, owner, sourceID)
	source := aggregate.Task
	switch {
	case err == nil:
		outlook.Refetchable = view.Eligible
		if upstreamResultAccepted(aggregate.CurrentAttempt) {
			outlook.ChargedCredits, outlook.ChargedAmount = view.ChargedCredits, view.ChargedAmount
			charged = outlook.ChargedCredits > 0 || outlook.ChargedAmount != nil
		}
		charged = charged || source.Failure != nil && source.Failure.Charged
		if view.Reason == RefetchDelivered {
			outlook.ResultTaskID = view.RefetchTaskID
		}
	case IsCode(err, ErrNotFound):
		// The person deleted the source. The refetch holds the same frozen
		// Offering and input; the source's grant and refetches are still there.
		if source, err = m.repository.Get(ctx, owner, taskID); err != nil {
			return outlook, charged, mapRepositoryError("retry_outlook", err)
		}
		if outlook.ResultTaskID, err = m.deliveredRefetch(ctx, owner, sourceID); err != nil {
			return outlook, charged, err
		}
	default:
		return outlook, charged, err
	}
	if outlook.ResultTaskID != "" {
		outlook.Retry = RetryDelivered
		return outlook, charged, nil
	}
	if reader, ok := m.repository.(TaskGrantReader); ok {
		grant, found, err := reader.BoundGrantForTask(ctx, owner, sourceID)
		if err != nil {
			return outlook, charged, mapRepositoryError("retry_outlook", err)
		}
		if found && grant.PlanStepID != "" {
			outlook.Retry = RetryPlanStep
			if plan, _, _, ok := parseProcessingKey(grant.IdempotencyKey); ok {
				outlook.PlanID, outlook.Conversion = plan, m.conversions != nil && m.conversions.IsConversion(source.Offering.ID, source.Input)
			}
			return outlook, charged, nil
		}
	}
	if source.State == TaskSucceeded {
		outlook.Retry, outlook.ResultTaskID = RetryDelivered, sourceID
		return outlook, charged, nil
	}
	// An Offering that left the Catalog is refused at preparation; until then
	// say it charges.
	current, listed := m.catalog.Get(source.Offering.ID)
	outlook.ChargesAgain = !listed || current.CreditsMetered && (current.NativePricing == nil || !current.NativePricing.Free())
	return outlook, charged, nil
}

// deliveredRefetch returns the refetch of a source that succeeded, "" when none.
func (m *Module) deliveredRefetch(ctx context.Context, owner OwnerID, sourceID TaskID) (TaskID, error) {
	store, ok := m.refetchStore()
	if !ok {
		return "", nil
	}
	refetches, err := store.UpstreamRefetchesOf(ctx, owner, sourceID)
	if err != nil {
		return "", mapRepositoryError("retry_outlook", err)
	}
	for _, binding := range refetches {
		task, err := m.repository.Get(ctx, owner, binding.TaskID)
		if errors.Is(err, RepositoryNotFound) {
			continue
		}
		if err != nil {
			return "", mapRepositoryError("retry_outlook", err)
		}
		if task.State == TaskSucceeded {
			return task.ID, nil
		}
	}
	return "", nil
}
