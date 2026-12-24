package threeview

import (
	"context"
	"errors"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// What a free refetch of a failed attempt says on a view (Slot.Refetch).
const (
	RefetchRunning   = "running"
	RefetchDelivered = "delivered"
)

// showRefetchHold projects a free refetch that holds the view's next paid
// attempt (#1421): the view offers neither start nor retry. Once it delivered,
// the person puts the fetched picture in place of the view (Replace), which
// spends nothing.
func (s *Service) showRefetchHold(ctx context.Context, run skillrun.Run, step skillrun.Step, slot *Slot) error {
	bound := step.TaskID == "" && slot.TaskID != "" // submitted, the step only lacks its Task
	unpaid := slot.Startable || slot.Retryable || slot.Status == AwaitingApproval
	// A first attempt is held once its own Task failed; one a local completion
	// finished afterwards (#330) may since be Rejected.
	own := slot.Status == Failed || slot.Status == Rejected
	if bound || !own && (step.Attempt == 0 || !unpaid) {
		return nil
	}
	refetch, err := s.runtime.RefetchHold(ctx, run.OwnerID, run.SessionID, run.ID, step)
	if !skillrun.RefetchHeld(err) {
		return err
	}
	slot.Startable, slot.Retryable, slot.RetryMayChargeAgain = false, false, false
	slot.Refetch, slot.RefetchTaskID = RefetchRunning, string(refetch)
	if errors.Is(err, skillrun.ErrRefetching) {
		return nil
	}
	slot.Refetch = RefetchDelivered
	if slot.Status == Starting || slot.Status == AwaitingApproval {
		slot.Status = Failed // its approval will not be used: Replace gives it back
	}
	task, err := s.runtime.Generation.Get(ctx, run.OwnerID, refetch)
	if err != nil {
		return err
	}
	slot.RefetchedAssetID = outputAsset(task, step.Spec.OutputRole)
	return nil
}

// sayRefetchHold gives a stop at a held view that reason: any other would send
// the person to a retry or an approval the card does not offer (#1421).
func sayRefetchHold(result *ContinuationResult) {
	if !result.Paused {
		return
	}
	for _, slot := range result.Group.Slots {
		if slot.Key == result.View && slot.Refetch != "" {
			result.Reason = ReasonViewRefetchHeld
		}
	}
}

// outputAsset is the stored picture of a finished Task.
func outputAsset(task generation.Task, role string) string {
	for _, asset := range task.Assets {
		if asset.Role == role && asset.StorageKey != "" {
			return string(asset.ID)
		}
	}
	return ""
}

// releaseRefetchedApproval gives back an approval that will not be submitted
// because the result was fetched for free, so the person can replace the view.
func (s *Service) releaseRefetchedApproval(ctx context.Context, principal executiongrant.Principal, runID, viewKey string) error {
	run, err := s.runtime.Get(ctx, generation.OwnerID(principal.OwnerID), runID)
	if err != nil {
		return err
	}
	index := stepIndexByKey(run, viewKey)
	if index < 0 || run.Steps[index].Phase != skillrun.GrantPending {
		return nil
	}
	step := run.Steps[index]
	if _, err := s.runtime.RefetchHold(ctx, run.OwnerID, run.SessionID, runID, step); !errors.Is(err, skillrun.ErrRefetched) {
		if skillrun.RefetchHeld(err) {
			return nil // it still runs: the approval keeps waiting, and the store refuses the replacement
		}
		return err
	}
	grant, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, principal.OwnerID, step.GrantRequestID)
	if err != nil {
		return err
	}
	if grant.Status == executiongrant.Pending {
		_, err = s.runtime.Grants.Decide(ctx, principal, grant.RequestID, executiongrant.Deny)
		return err
	}
	return s.runtime.Grants.AbandonRefusedGrant(ctx, principal.OwnerID, grant.RequestID)
}
