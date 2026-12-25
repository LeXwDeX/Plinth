package agenttools

import (
	"context"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// Cancellations answers for the Tasks the person stopped in a turn (#1444). The
// generation tools implement it, so a three-view group says and holds the same.
type Cancellations interface {
	// CanceledHold is what the Agent reads instead of a paid step the turn would
	// submit by itself, "" when the step is not held.
	CanceledHold(ctx context.Context, command chat.ToolCommand, offering generation.OfferingID) (string, error)
	// CanceledStart is CanceledHold before the step has a grant.
	CanceledStart(ctx context.Context, command chat.ToolCommand, capability generation.Capability, offering generation.OfferingID) (string, error)
	// CanceledTaskText says that the person stopped the Task and what it cost.
	CanceledTaskText(command chat.ToolCommand, task generation.Task) string
}

// holdThreeView refuses a view that the session would submit by itself after the
// person stopped a Task of this turn. grant is the view's own, once there is one:
// what a person approved on a card is theirs and goes on.
func (e *Executor) holdThreeView(ctx context.Context, command chat.ToolCommand, offering generation.OfferingID,
	grant *executiongrant.Grant) (chat.ToolResult, bool, error) {
	if e.cancellations == nil || grant != nil && !grant.ApprovedByPolicy() && !grant.ApprovedByBudget() {
		return chat.ToolResult{}, false, nil
	}
	text, err := e.cancellations.CanceledHold(ctx, command, offering)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, true, err
	}
	if text == "" {
		return chat.ToolResult{}, false, nil
	}
	if grant != nil {
		// The view will not submit this approval: give back what it holds of the
		// approved plan, as the generation tools do. The release is idempotent.
		if err := e.skillRuntime.Grants.AbandonBudgetReservation(context.WithoutCancel(ctx), grant.OwnerID, grant.RequestID); err != nil {
			return chat.ToolResult{NoSubmission: true}, true, err
		}
	}
	return chat.ToolResult{AgentContent: text, NoSubmission: true}, true, nil
}

// canceledContinuationReason words the two stops of a continuation that follow
// from the person's own cancellation; "" for any other.
func (e *Executor) canceledContinuationReason(ctx context.Context, command chat.ToolCommand, offering generation.OfferingID,
	result threeview.ContinuationResult) (string, error) {
	if e.cancellations == nil {
		return "", nil
	}
	switch result.Reason {
	case threeview.ReasonViewCanceledByUser:
		return e.cancellations.CanceledTaskText(command, *result.CanceledTask), nil
	case threeview.ReasonTurnCanceled:
		return e.cancellations.CanceledHold(ctx, command, offering)
	}
	return "", nil
}
