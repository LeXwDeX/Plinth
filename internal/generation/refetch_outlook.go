package generation

import (
	"context"
	"errors"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// RefetchRetry says what the person's retry of a failed refetch Task is
// (#1348). The refetch itself was free and submitted nothing, so its retry can
// only be a new run of the source Task's step: it follows the source's rules.
type RefetchRetry string

const (
	// RefetchRetryAllowed: the source was a standalone Task. The retry is a new
	// run of it, paid when ChargesAgain is set.
	RefetchRetryAllowed RefetchRetry = "allowed"
	// RefetchRetryPlanStep: the source was one step of a processing plan, a
	// skill run or a three-view group, which owns the step's retry and delivers
	// its result. A standalone retry would be a paid Task outside of it.
	RefetchRetryPlanStep RefetchRetry = "plan_step"
	// RefetchRetryDelivered: the source's result was delivered since
	// (ResultTaskID), so there is nothing to pay for again.
	RefetchRetryDelivered RefetchRetry = "delivered"
)

// RefetchOutlook is what the person can do after a refetch Task failed. The
// kernel's task reads fill it; it is not stored. The retry service and the
// clients read this one judgment.
type RefetchOutlook struct {
	SourceTaskID TaskID `json:"source_task_id"`
	// Refetchable: the source's result can still be fetched again for free
	// (RefetchEligibility.Eligible of the source).
	Refetchable bool         `json:"refetchable"`
	Retry       RefetchRetry `json:"retry"`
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
	// RefetchEligibility; neither when it is unknown or was free.
	ChargedCredits int                  `json:"charged_credits,omitempty"`
	ChargedAmount  *schema.NativeAmount `json:"charged_amount,omitempty"`
}

// withRefetchOutlook fills the outlook of each failed refetch Task, reading the
// refetch bindings once per session.
func (m *Module) withRefetchOutlook(ctx context.Context, tasks []Task) error {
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
			continue
		}
		outlook, err := m.refetchOutlook(ctx, task.OwnerID, task.ID, source)
		if err != nil {
			return err
		}
		task.RefetchOutlook = &outlook
	}
	return nil
}

// refetchOutlook judges one failed refetch. The source is never a refetch
// itself: refetchCandidate offers none for a refetch Task.
func (m *Module) refetchOutlook(ctx context.Context, owner OwnerID, refetchID, sourceID TaskID) (RefetchOutlook, error) {
	outlook := RefetchOutlook{SourceTaskID: sourceID, Retry: RefetchRetryAllowed}
	view, aggregate, _, err := m.refetchCandidate(ctx, owner, sourceID)
	source := aggregate.Task
	switch {
	case err == nil:
		outlook.Refetchable = view.Eligible
		outlook.ChargedCredits, outlook.ChargedAmount = view.ChargedCredits, view.ChargedAmount
		if view.Reason == RefetchDelivered {
			outlook.ResultTaskID = view.RefetchTaskID
		}
	case IsCode(err, ErrNotFound):
		// The person deleted the source. The refetch holds the same frozen
		// Offering and input; the source's grant and refetches are still there.
		if source, err = m.repository.Get(ctx, owner, refetchID); err != nil {
			return outlook, mapRepositoryError("refetch_outlook", err)
		}
		if outlook.ResultTaskID, err = m.deliveredRefetch(ctx, owner, sourceID); err != nil {
			return outlook, err
		}
	default:
		return outlook, err
	}
	if outlook.ResultTaskID != "" {
		outlook.Retry = RefetchRetryDelivered
		return outlook, nil
	}
	if reader, ok := m.repository.(TaskGrantReader); ok {
		grant, found, err := reader.BoundGrantForTask(ctx, owner, sourceID)
		if err != nil {
			return outlook, mapRepositoryError("refetch_outlook", err)
		}
		if found && grant.PlanStepID != "" {
			outlook.Retry = RefetchRetryPlanStep
			if plan, _, _, ok := parseProcessingKey(grant.IdempotencyKey); ok {
				outlook.PlanID, outlook.Conversion = plan, m.conversions != nil && m.conversions.IsConversion(source.Offering.ID, source.Input)
			}
			return outlook, nil
		}
	}
	if source.State == TaskSucceeded {
		outlook.Retry, outlook.ResultTaskID = RefetchRetryDelivered, sourceID
		return outlook, nil
	}
	// An Offering that left the Catalog is refused at preparation; until then
	// say it charges.
	current, listed := m.catalog.Get(source.Offering.ID)
	outlook.ChargesAgain = !listed || current.CreditsMetered && (current.NativePricing == nil || !current.NativePricing.Free())
	return outlook, nil
}

// deliveredRefetch returns the refetch of a source that succeeded, "" when none.
func (m *Module) deliveredRefetch(ctx context.Context, owner OwnerID, sourceID TaskID) (TaskID, error) {
	store, ok := m.refetchStore()
	if !ok {
		return "", nil
	}
	refetches, err := store.UpstreamRefetchesOf(ctx, owner, sourceID)
	if err != nil {
		return "", mapRepositoryError("refetch_outlook", err)
	}
	for _, binding := range refetches {
		task, err := m.repository.Get(ctx, owner, binding.TaskID)
		if errors.Is(err, RepositoryNotFound) {
			continue
		}
		if err != nil {
			return "", mapRepositoryError("refetch_outlook", err)
		}
		if task.State == TaskSucceeded {
			return task.ID, nil
		}
	}
	return "", nil
}
