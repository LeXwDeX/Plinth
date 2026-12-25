package generationtool

import (
	"context"
	"encoding/json"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// userCanceledResult is a generation call whose Task the person stopped. It is
// their decision, not a failure: it names no refusal, advice or retry.
func (executor *Executor) userCanceledResult(command chat.ToolCommand, task generation.Task) (chat.ToolResult, bool) {
	charge, stopped := generation.UserCanceled(task)
	if !stopped {
		return chat.ToolResult{}, false
	}
	text := executor.CanceledTaskText(command, task)
	report := generation.UserCanceledReport(charge)
	fields := command.Tool.ResultFields
	content, _ := json.Marshal(map[string]any{
		fields.Success: false, fields.TaskID: string(task.ID), fields.Error: text,
		"canceled_by_user": true, "charge": string(charge),
		"next_action": string(report.Action), "retryable": false, "user_decision_required": true,
	})
	return chat.ToolResult{TaskID: string(task.ID), Error: text, AgentContent: string(content), NotFailure: true}, true
}

// CanceledTaskText is chat.UserCanceledText in the call's language.
func (executor *Executor) CanceledTaskText(command chat.ToolCommand, task generation.Task) string {
	return chat.UserCanceledText(executor.chat.Agent.UserCanceledTexts(), task, executor.localizeText(command))
}

// CanceledTurnGuard is the grant service's port that keeps an Agent turn from
// submitting paid steps by itself after the person stopped one of its session's
// Tasks (#1444). canceled reads the stored facts; a step whose Offering costs
// nothing is never held.
func CanceledTurnGuard(canceled func(ctx context.Context, owner, session, turn string) (bool, error),
	offerings func(generation.OfferingID) (generation.Offering, bool)) executiongrant.CanceledTurnGuard {
	return func(ctx context.Context, owner, session, turn, offeringID string) (bool, error) {
		if offering, found := offerings(generation.OfferingID(offeringID)); found && generation.FreeOffering(offering) {
			return false, nil
		}
		return canceled(ctx, owner, session, turn)
	}
}

// CanceledHold answers a paid step the turn would submit by itself after the
// person stopped a Task: the Schema's hold text in the turn's language, "" when
// the step is not held. A step that waits for a person anyway needs no hold.
func (executor *Executor) CanceledHold(ctx context.Context, command chat.ToolCommand, offering generation.OfferingID) (string, error) {
	if executor.grants == nil {
		return "", nil
	}
	held, err := executor.grants.TurnCanceled(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID, string(offering))
	if err != nil || !held {
		return "", err
	}
	return executor.localized(command, executor.chat.Agent.UserCanceledTexts().Hold), nil
}

// CanceledStart is CanceledHold for a step that has no grant yet: one the
// session's mode leaves to a person gets its card as always.
func (executor *Executor) CanceledStart(ctx context.Context, command chat.ToolCommand, capability generation.Capability,
	offering generation.OfferingID) (string, error) {
	if executor.approvalNeedsHuman(ctx, command.OwnerID, command.SessionID, capability, 0, false) {
		return "", nil
	}
	return executor.CanceledHold(ctx, command, offering)
}

// canceledHoldResult is that answer as the call's result: nothing was
// submitted, and the person has to decide, which is no failure.
func canceledHoldResult(command chat.ToolCommand, text string) chat.ToolResult {
	fields := command.Tool.ResultFields
	success, message := fields.Success, fields.Error
	if success == "" {
		success = "success"
	}
	if message == "" {
		message = "error"
	}
	content, _ := json.Marshal(map[string]any{success: false, message: text, "submitted": false,
		"next_action": string(generation.ActionAskUser), "user_decision_required": true})
	return chat.ToolResult{Error: text, AgentContent: string(content), NoSubmission: true, NotFailure: true}
}

// planHold holds a processing plan whose steps the platform would then submit
// by itself: any step that costs something and that the session does not leave
// to a person. A step the approved production plan names is not left to one,
// whatever the capability list says; its grant names no turn, so no later check
// would hold it.
func (executor *Executor) planHold(ctx context.Context, command chat.ToolCommand, steps []processing.Step) (chat.ToolResult, bool, error) {
	for _, step := range steps {
		if step.State == processing.Succeeded || step.State == processing.Skipped || step.NativeQuote.Zero() {
			continue
		}
		extra, err := step.NativeQuote.HasExtra()
		if err != nil {
			extra = false
		}
		if executor.approvalNeedsHuman(ctx, command.OwnerID, command.SessionID, step.Capability, step.EstimatedCredits, extra) {
			planned, err := executor.productionPlanAllows(ctx, command, step)
			if err != nil {
				return chat.ToolResult{NoSubmission: true}, true, err
			}
			if !planned {
				continue
			}
		}
		text, err := executor.CanceledHold(ctx, command, step.OfferingID)
		if err != nil {
			return chat.ToolResult{NoSubmission: true}, true, err
		}
		if text != "" {
			return canceledHoldResult(command, text), true, nil
		}
	}
	return chat.ToolResult{}, false, nil
}

// productionPlanAllows reports whether the session's approved production plan
// may approve the step without a person, as the approve mode does before its
// capability list.
func (executor *Executor) productionPlanAllows(ctx context.Context, command chat.ToolCommand, step processing.Step) (bool, error) {
	if executor.grants == nil || executor.grants.Modes == nil {
		return false, nil
	}
	mode, err := executor.grants.Modes.SessionApprovalMode(ctx, command.OwnerID, command.SessionID)
	if err != nil || executor.grants.Policy.NormalizeMode(mode) != approvalpolicy.ModeBudget {
		return false, err
	}
	summary, found, err := executor.grants.BudgetSummary(ctx, command.OwnerID, command.SessionID)
	return err == nil && found && summary.State == budget.StateActive &&
		summary.Plan.Allows(string(step.Capability), string(step.OfferingID)), err
}

// stepsAfterRevision lists the steps the platform would submit because of this
// revision: the ones it adds or starts again, and, in a plan that has stopped,
// every one left, since the revision sets the plan going. A plan that runs goes
// on by itself; skipping one of its steps submits nothing new.
func stepsAfterRevision(plan processing.Plan, arguments reviseProcessingArguments, contingency *budget.PlanContingency) []processing.Step {
	var steps []processing.Step
	stopped := plan.State == processing.Paused || plan.State == processing.Failed
	for index, step := range plan.Steps {
		if index == arguments.StepIndex {
			switch arguments.Operation {
			case processing.OperationSkip:
				continue
			case processing.OperationReplace:
				replacement := processing.Step{Capability: generation.Capability(arguments.Capability), OfferingID: generation.OfferingID(arguments.OfferingID)}
				if replacement.Capability == "" {
					replacement.Capability = step.Capability
				}
				if replacement.OfferingID == "" {
					replacement.OfferingID = step.OfferingID
				}
				steps = append(steps, replacement)
				continue
			case processing.OperationRetry:
				steps = append(steps, step)
				continue
			}
		}
		if stopped {
			steps = append(steps, step)
		}
	}
	if contingency != nil {
		id := contingency.Step.OfferingID
		if id == "" {
			id = arguments.OfferingID
		}
		steps = append(steps, processing.Step{Capability: generation.Capability(contingency.Step.Capability), OfferingID: generation.OfferingID(id)})
	}
	return steps
}
