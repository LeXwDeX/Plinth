package generationtool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
)

func (executor *Executor) agentCommandHash(command chat.ToolCommand) (string, error) {
	if activeHarness(command) {
		command.Options.AIModel = ""
		command.Options.DomainModels = nil
		command.Options.SkillID = ""
		command.Options.Parameters = nil
	}
	encoded, err := json.Marshal(struct {
		Tool       string                     `json:"tool"`
		Arguments  json.RawMessage            `json:"arguments"`
		AIModel    string                     `json:"ai_model"`
		SkillID    string                     `json:"skill_id"`
		Parameters map[string]json.RawMessage `json:"parameters"`
	}{command.Call.Name, command.Call.Arguments, command.Options.ModelFor(toolDomain(command)),
		command.Options.SkillID, command.Options.Parameters})
	if err != nil {
		return "", err
	}
	if command.Options.Harness != nil {
		encoded, err = json.Marshal(struct {
			Command json.RawMessage `json:"command"`
			Harness harness.Binding `json:"harness"`
		}{encoded, turnHarnessBinding(command)})
		if err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (executor *Executor) checkAgentTurnActive(ctx context.Context, command chat.ToolCommand) error {
	if executor.stopRequested == nil || ctx.Err() != nil {
		return ErrOperationConflict
	}
	stopped, err := executor.stopRequested(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil {
		return err
	}
	if stopped {
		return ErrOperationConflict
	}
	return nil
}

// agentConsentInput freezes the Offering's extra-credit consent into the input
// of an Agent step. The Agent path has one way to agree to extra credits: the
// approval card (or the session's automatic approval), both of which decide the
// exact frozen input. So the flag is not asked of the person beforehand and is
// never taken from the model, the session settings or a tool argument; the
// server sets it on every Offering that declares one, and the kernel measures
// what the input then costs extra (PreparedInput.ExtraCredits). Nothing is
// submitted without an approved grant bound to that input. An Offering without
// a consent parameter is left alone.
func agentConsentInput(offering generation.Offering, input json.RawMessage) (json.RawMessage, error) {
	return ConsentInput(offering, input)
}

// ConsentInput is the server's consent to an Offering's extra credits, frozen
// into an input whose step a grant then decides (see agentConsentInput). The
// external MCP service (#332) takes the same road as the Agent: a caller never
// names the flag, and nothing is submitted without a grant bound to the frozen
// input.
func ConsentInput(offering generation.Offering, input json.RawMessage) (json.RawMessage, error) {
	return offering.WithExtraConsent(input)
}

func (executor *Executor) prepareAgentOperation(
	ctx context.Context, command chat.ToolCommand, capability generation.Capability,
	offering generation.Offering, input json.RawMessage, prompt, key string, references referenceUse,
	selection referenceSelection, finalReferences []referenceCandidate, referenceIDs []generation.AssetID,
	correctionTaskID string, observe func(chat.ToolObservation) error, trace *promptTrace,
	styleSources []string,
) (chat.ToolResult, error) {
	if command.OwnerID == "" || command.SessionID == "" || command.AssistantMessageID == "" ||
		command.Call.ID == "" || key == "" {
		return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
	}
	if err := executor.checkAgentTurnActive(ctx, command); err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if err := executor.checkCurrentHarness(ctx, command); err != nil {
		return executor.harnessRefusal(command, err)
	}
	if result, refused := executor.choiceScopeRefusal(ctx, command, capability, offering); refused {
		return result, nil
	}
	hash, err := executor.agentCommandHash(command)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	input, err = agentConsentInput(offering, input)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if activeHarness(command) && !forcedHarnessInputMatches(command, offering, input) {
		return executor.harnessRefusal(command, ErrOperationConflict)
	}
	reasons, sources, err := executor.parameterReasons(command, offering, input)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	preparedGateway := executor.gateway.(preparedGateway)
	// #239: the approval card names who chose the model, with the purpose and
	// its reason when the purpose did. The evidence never enters InputHash.
	modelChoice := executor.modelChoiceFor(ctx, command, offering, input)
	var approvalModelChoice *generation.ModelChoice
	if modelChoice != nil {
		approvalModelChoice = &generation.ModelChoice{
			Source: modelChoice.Source, Profile: modelChoice.Profile, Reason: modelChoice.Reason,
		}
	}
	prepared, err := preparedGateway.PrepareInput(ctx, generation.PrepareInputCommand{
		OwnerID: generation.OwnerID(command.OwnerID), SessionID: command.SessionID,
		Capability: capability, OfferingID: offering.ID, Input: input, ParameterReasons: reasons,
		ParameterSources: sources, ModelChoice: approvalModelChoice,
		SkillChoice: skillChoiceEvidence(*callSkillFrom(ctx)), BoardAssets: references.Board,
	})
	if err != nil {
		// An input the Schema refuses (a count out of range, extra credits over
		// the Offering's limit) is something the person can fix. Tell the Agent
		// the reason as a tool failure so it reaches the chat, instead of an
		// empty receipt.
		if result, refused := executor.inputRefusal(command, err); refused {
			return result, nil
		}
		return chat.ToolResult{NoSubmission: true}, err
	}
	if activeHarness(command) && (prepared.OfferingID != offering.ID || prepared.OfferingRevision != offering.Revision || prepared.Capability != capability) {
		return executor.harnessRefusal(command, ErrOperationConflict)
	}
	if activeHarness(command) && !fixedHarnessInputMatches(command, prepared.NormalizedInput) {
		return executor.harnessRefusal(command, ErrOperationConflict)
	}
	fact, err := executor.preparedReferenceFact(ctx, command, offering, selection, finalReferences, referenceIDs, prepared)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	requireSourceFact := capability == generation.ImageTo3D &&
		offering.ReferenceSelectionPolicy != "preserve" && len(finalReferences) > 0
	var sourceFact ReferenceSourceFact
	if fact != nil {
		sourceFact = *fact
	}
	// The note is rendered once, while the priority counts and the dropped
	// handles are known (#250); the approval card and the finished step reuse
	// this exact text instead of the counts-only fallback.
	referenceNote := executor.stepReferenceNote(command, offering, fact, references, prepared.NormalizedInput)
	// cardSettled releases the session's approval lock, if this call took it.
	cardSettled := func() {}
	extraSpend, priceErr := prepared.HasExtraSpend()
	if priceErr != nil {
		return chat.ToolResult{NoSubmission: true}, priceErr
	}
	// An earlier attempt of the same kind in this session was charged upstream,
	// or may have been (#1321), and gave no result: a repeat charges again, so it waits for a
	// person on its card whatever the approval mode says (#294).
	recharge, err := UnstoredChargedTasks(ctx, executor.tasks, executor.chat, generation.OwnerID(command.OwnerID),
		command.SessionID, RechargeKinds(offering, prepared.Capability, command.Tool.Execution.Capabilities))
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	var rechargeTaskID string
	if len(recharge) > 0 {
		rechargeTaskID = string(recharge[0])
	}
	if rechargeTaskID != "" || executor.approvalNeedsHuman(ctx, command.OwnerID, command.SessionID,
		capability, prepared.EstimatedCredits, extraSpend) {
		// A step that gets an approval card: when the same thing is already
		// waiting on a card, point the agent at that card instead of creating a
		// second one. The lock is held until this call's own card is detached
		// (or it is known that no card results), never across a task wait.
		cardSettled = executor.lockApprovals(command.OwnerID, command.SessionID)
		defer cardSettled()
		if _, duplicate, err := executor.pendingDuplicate(ctx, command, prepared); err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		} else if duplicate {
			return chat.ToolResult{AgentContent: executor.localized(command, executor.chat.Agent.ConsentDuplicateContent), NoSubmission: true}, nil
		}
	}
	op, err := executor.operations.InsertAgentOperation(ctx, Operation{
		OwnerID: command.OwnerID, SessionID: command.SessionID,
		AssistantMessageID: command.AssistantMessageID, CallID: command.Call.ID,
		ToolName: command.Call.Name, CommandHash: hash, IdempotencyKey: key,
		PreparedInputID: prepared.ID, PreparedInputHash: prepared.InputHash,
		OfferingID: prepared.OfferingID, OfferingRevision: prepared.OfferingRevision, Harness: turnHarnessBinding(command),
		RechargeTaskID: rechargeTaskID, CorrectionTaskID: correctionTaskID,
		ReferenceCount: references.Used, ReferenceTotal: references.Given,
		ReferenceNote:   referenceNote,
		ReferenceSource: sourceFact,
	})
	if errors.Is(err, ErrOperationConflict) {
		// Two attempts of one call prepared the same step at once. The stored
		// winner is reusable only when its own frozen input and source fact are
		// the same content; copied asset IDs may differ. Anything else is a
		// real conflict and must not inherit the winner's grant.
		stored, loadErr := executor.operations.LoadAgentOperation(ctx, command.OwnerID, command.SessionID,
			command.AssistantMessageID, command.Call.ID)
		if loadErr != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		equal, equalErr := executor.samePreparedOperation(ctx, command, prepared, fact, requireSourceFact, stored)
		if equalErr != nil {
			return chat.ToolResult{NoSubmission: true}, equalErr
		}
		if !equal {
			return chat.ToolResult{NoSubmission: true}, err
		}
		op = stored
	} else if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	return executor.resumeAgentOperation(ctx, command, op, observe, cardSettled, trace, styleSources)
}

// choiceScopeRefusal is the generation tools' half of the answer-turn scope
// (#549): in a turn that answers a direction card on the card, a step must be
// the chosen option's as the card showed it (ChoiceScope.Covers: the tool, the
// capability, the model and the price, #1361, #1362), unless the session's
// approved budget plan allows that capability and Offering (the person approved
// those steps as a whole). The refusal is the Schema's words; nothing is
// prepared, submitted or charged. The orchestrator already refused other tools
// and a second run of the chosen one.
func (executor *Executor) choiceScopeRefusal(ctx context.Context, command chat.ToolCommand,
	capability generation.Capability, offering generation.Offering) (chat.ToolResult, bool) {
	scope := command.ChoiceScope
	if scope == nil {
		return chat.ToolResult{}, false
	}
	refusal := scope.RefusalFor
	if scope.Permits(command.Call.Name, "") {
		// The orchestrator counts a second run of the chosen tool by the Task
		// the first one submitted. A first run that stopped on an approval card
		// has no Task yet, so a later call of the same reply with other
		// arguments would raise a second card: that call is the second run.
		if !executor.cardRaisedByAnotherCall(ctx, command) {
			if scope.Covers(command.Call.Name, capability, offering, executor.heldToCardPrice(ctx, command, capability, offering)) ||
				freeRoute(command, offering) && scope.Permits(command.Call.Name, string(capability)) {
				return chat.ToolResult{}, false
			}
			// The chosen step has not run yet: the Agent repeats the call as
			// the card shows it, in this reply, without asking the person.
			refusal = func(tool string, localize func(string) string) string {
				return scope.MismatchFor(tool, string(offering.ID), localize)
			}
		}
	}
	if executor.planAllowsStep(ctx, command, capability, offering) {
		return chat.ToolResult{}, false
	}
	return chat.ToolResult{AgentContent: refusal(command.Call.Name, func(text string) string {
		return executor.localized(command, text)
	}), NoSubmission: true}, true
}

// heldToCardPrice reports whether a call on an option that names no model must
// cost no more than the card showed: one that names its model or service, and a
// processing step. The service of a processing step that names none follows the
// model it works on, which the card did not know (#1376), so it is compared
// too, unless it is free or the person reads its price on an approval card
// before it runs.
func (executor *Executor) heldToCardPrice(ctx context.Context, command chat.ToolCommand,
	capability generation.Capability, offering generation.Offering) bool {
	if callNamesModel(command) {
		return true
	}
	return command.Tool.Processing != nil && !activeHarness(command) && charges(offering) &&
		!executor.approvalNeedsHuman(ctx, command.OwnerID, command.SessionID, capability, budget.EstimateOfferingCredits(offering), false)
}

// freeRoute reports a step whose tool takes no service argument (format
// conversion) and whose service costs nothing. Such a tool runs the service the
// option names first and another when that one cannot take the model, which the
// card did not know; the Agent cannot choose it either. A free one delivers
// what the person picked at no more than the card showed, so asking them to
// pick again would protect nothing (#700, #1376).
func freeRoute(command chat.ToolCommand, offering generation.Offering) bool {
	return command.Tool.Processing != nil && command.Tool.Processing.Choice == nil && !activeHarness(command) && !charges(offering)
}

// charges reports a service that costs something, or whose cost is not known.
func charges(offering generation.Offering) bool {
	return offering.CreditsMetered || budget.EstimateOffering(offering).Micros > 0
}

// callNamesModel reports whether the Agent named the model or service of this
// call itself, so its price is compared with the card's. The service of a fixed
// function counts as named, written in the call or not: the card quoted that
// service, unless the person fixed another one after it opened. An option that
// switched to the function is the exception: the card quoted its only service,
// or the person picked one after the card, in the panel that shows the price.
func callNamesModel(command chat.ToolCommand) bool {
	if activeHarness(command) {
		return !command.ChoiceScope.SwitchesFunction
	}
	if namedModel(command) != "" {
		return true
	}
	var arguments map[string]json.RawMessage
	if command.Tool.Processing == nil || json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return false
	}
	_, requested := capabilityOfCall(command.Tool, arguments)
	return requested != ""
}

// cardRaisedByAnotherCall reports whether another call of this reply already
// raised an approval card of the same tool that still waits for a person (#549).
// The call's own card is not another call's: a replay of the same call stays
// idempotent.
func (executor *Executor) cardRaisedByAnotherCall(ctx context.Context, command chat.ToolCommand) bool {
	limit := executor.chat.PendingApprovals.MaximumListed
	if limit <= 0 || executor.operations == nil || executor.grants == nil {
		return false
	}
	ops, err := executor.operations.ListPendingDetached(ctx, command.OwnerID, command.SessionID,
		limit, executor.grants.ExpiryCutoff())
	if err != nil {
		return false
	}
	for _, op := range ops {
		if op.AssistantMessageID == command.AssistantMessageID && op.ToolName == command.Call.Name &&
			op.CallID != command.Call.ID {
			return true
		}
	}
	return false
}

// planAllowsStep reports whether the session is in budget mode with an active
// approved plan that allows this capability on this Offering.
func (executor *Executor) planAllowsStep(ctx context.Context, command chat.ToolCommand,
	capability generation.Capability, offering generation.Offering) bool {
	if executor.grants == nil || executor.grants.Modes == nil {
		return false
	}
	mode, err := executor.grants.Modes.SessionApprovalMode(ctx, command.OwnerID, command.SessionID)
	if err != nil || mode != approvalpolicy.ModeBudget {
		return false
	}
	summary, found, err := executor.grants.BudgetSummary(ctx, command.OwnerID, command.SessionID)
	if err != nil || !found || summary.State != budget.StateActive {
		return false
	}
	return summary.Plan.Allows(string(capability), string(offering.ID))
}

// resumeAgentOperation drives a prepared operation. cardSettled, when not nil,
// is called once it is known whether this call ends on an approval card (the
// detach landed, or the grant was decided and the turn goes on): from then on
// nothing needs the session's approval lock, and a task wait must not hold it.
func (executor *Executor) resumeAgentOperation(
	ctx context.Context, command chat.ToolCommand, op Operation,
	observe func(chat.ToolObservation) error, cardSettled func(), trace *promptTrace,
	styleSources []string,
) (result chat.ToolResult, err error) {
	if cardSettled == nil {
		cardSettled = func() {}
	}
	if err := executor.checkAgentTurnActive(ctx, command); err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if op.Harness != turnHarnessBinding(command) || op.OwnerID != command.OwnerID || op.SessionID != command.SessionID ||
		op.AssistantMessageID != command.AssistantMessageID || op.CallID != command.Call.ID ||
		op.ToolName != command.Call.Name ||
		op.IdempotencyKey != command.IdempotencyKey() {
		return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
	}
	// A bound grant proves this exact operation already accepted a paid Task.
	// Recover it before consulting mutable harness options or current history.
	// No second submission is possible on this branch.
	var grant executiongrant.Grant
	var decision executiongrant.PolicyResult
	if op.GrantRequestID != "" {
		grant, err = executor.grants.Grants.GetExecutionGrant(ctx, op.OwnerID, op.GrantRequestID)
		if err != nil {
			return chat.ToolResult{}, err
		}
		if !agentGrantMatchesOperation(grant, op) {
			return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
		}
		if op.Detached {
			// The turn stopped waiting for this grant. Its decision and result
			// belong to the pending-approval service now; the turn must not
			// submit, observe or report the task a second time.
			return chat.ToolResult{AgentContent: executor.awaitingApproval(ctx, command, op, executiongrant.PolicyResult{}), NoSubmission: true}, nil
		}
		if grant.Status == executiongrant.Bound {
			if grant.TaskID == "" {
				return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
			}
			command.BoundTaskID = grant.TaskID
			return executor.observeBoundTask(ctx, command, observe, styleSources)
		}
	}
	if err := executor.checkCurrentHarness(ctx, command); err != nil {
		return executor.harnessRefusal(command, err)
	}
	hash, err := executor.agentCommandHash(command)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if op.CommandHash != hash {
		return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
	}
	preparedGateway := executor.gateway.(preparedGateway)
	prepared, err := preparedGateway.GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if prepared.ID != op.PreparedInputID || string(prepared.OwnerID) != op.OwnerID ||
		prepared.SessionID != op.SessionID || prepared.InputHash != op.PreparedInputHash ||
		prepared.OfferingID != op.OfferingID || prepared.OfferingRevision != op.OfferingRevision {
		return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
	}
	// The frozen input carries the capability the step really runs, including a
	// replayed process_model call whose step argument is not re-resolved here.
	recordStepCapability(ctx, prepared.Capability)
	command, err = executor.verifyAgentHarnessPreparedSource(ctx, command, prepared)
	if err != nil {
		return executor.harnessRefusal(command, err)
	}
	if op.GrantRequestID == "" {
		principal := executiongrant.Principal{OwnerID: op.OwnerID,
			ActorID: "agent:" + op.AssistantMessageID, Source: executiongrant.AgentPending}
		grant, err = executor.grants.Prepare(ctx, executiongrant.PrepareCommand{
			Principal: principal, SessionID: op.SessionID,
			OfferingID: string(op.OfferingID), OfferingRevision: op.OfferingRevision,
			PreparedInputID: string(op.PreparedInputID), PreparedInputHash: op.PreparedInputHash,
			IdempotencyKey: op.IdempotencyKey, OperationID: op.OperationID,
			TriggerTurnID: op.AssistantMessageID, Harness: op.Harness,
			// This is an Agent step: an approved production plan of the session
			// may authorize it instead of a card per step (#103).
			BudgetEligible: true,
		})
		if err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		op, err = executor.operations.AttachAgentGrantRequest(ctx, op, grant.RequestID)
		if err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
	} else {
		// The persisted grant was verified before the frozen-input checks above.
	}
	if grant.Status == executiongrant.Pending && !op.PolicyEvaluated {
		// The session approval mode may already approve this step. A restart
		// between Prepare and approval converges here too. A step that needs a
		// human stays pending, and the policy never looks at it again: a later
		// switch to the automatic mode must not approve a request the user was
		// already shown. A step that repeats a charged-but-unstored attempt is
		// never the policy's to approve (#294).
		if op.RechargeTaskID == "" {
			decision, err = executor.grants.ApplyPolicyDecision(ctx, grant)
			if err != nil {
				return chat.ToolResult{NoSubmission: true}, err
			}
			grant = decision.Grant
			if decision.Outcome == executiongrant.PolicyOutcomeStepCap && decision.Steps != nil {
				// The 3D step mode refused this step: its asset used all the
				// steps the person allows (#330). The grant is already denied,
				// no approval card exists and nothing is submitted; the Agent
				// reads why and tells the person.
				cardSettled()
				return executor.stepCapResult(ctx, command, *decision.Steps), nil
			}
		}
		if grant.Status == executiongrant.Pending {
			if err := executor.operations.MarkAgentPolicyEvaluated(ctx, op); err != nil {
				return chat.ToolResult{NoSubmission: true}, err
			}
		}
	}
	if grant.Status == executiongrant.Pending {
		// A step that needs a human ends the turn as soon as its approval card
		// exists: the person keeps chatting while it waits. Leave the grant
		// pending and detach it; the approval stays on its card until the user
		// decides or it expires, and the pending-approval service submits it
		// and posts the outcome. The detach only lands while the grant is still
		// pending, so a decision that committed first is honoured below.
		_, detached, err := executor.operations.DetachAgentOperation(ctx, op)
		if err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		if detached {
			return chat.ToolResult{AgentContent: executor.awaitingApproval(ctx, command, op, decision), NoSubmission: true}, nil
		}
		// The detach is refused after a Stop of this turn (the card must not be
		// handed to a person while the turn that owns it is being cancelled; the
		// sweep cancels the pending grant visibly) or after a decision committed
		// first, in which case the turn continues below.
		if err := executor.checkAgentTurnActive(ctx, command); err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		grant, err = executor.grants.Grants.GetExecutionGrant(ctx, op.OwnerID, op.GrantRequestID)
		if err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		if !agentGrantMatchesOperation(grant, op) {
			return chat.ToolResult{NoSubmission: true}, ErrOperationConflict
		}
	}
	// No card of this call is still being created: a decision or a Stop
	// committed before the detach, or the policy approved the step.
	cardSettled()
	switch grant.Status {
	case executiongrant.Pending:
		// Keep the durable turn waiting for a human decision, Stop, or the end
		// of the Schema's wait.
		return chat.ToolResult{Suspend: true, NoSubmission: true}, nil
	case executiongrant.Denied:
		if grant.StepCapReached() {
			// A replay of a call the 3D step mode already refused repeats the
			// step-cap answer, not the generic denial of a person's card.
			summary, err := executor.grants.StepStatus(ctx, op.OwnerID, op.SessionID)
			if err != nil {
				return chat.ToolResult{NoSubmission: true}, err
			}
			return executor.stepCapResult(ctx, command, summary), nil
		}
		return chat.ToolResult{AgentContent: executor.localized(command, executor.chat.Agent.ConsentDeniedContent), NoSubmission: true}, nil
	case executiongrant.Claimed:
		return chat.ToolResult{Suspend: true}, nil
	case executiongrant.Approved, executiongrant.Bound:
		// The decision is already persisted. SubmitPrepared verifies it once more
		// in the Task creation transaction and handles exact replay.
	default:
		return chat.ToolResult{NoSubmission: true}, fmt.Errorf("unexpected execution grant state %q", grant.Status)
	}
	if err := executor.checkAgentTurnActive(ctx, command); err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	command, err = executor.verifyAgentHarnessPreparedSource(ctx, command, prepared)
	if err != nil {
		executor.abandonBudgetReservation(ctx, op)
		return executor.harnessRefusal(command, err)
	}
	accepted, err := preparedGateway.SubmitPrepared(context.WithoutCancel(ctx), generation.SubmitPreparedCommand{
		OwnerID: generation.OwnerID(op.OwnerID), SessionID: op.SessionID,
		PreparedInputID: op.PreparedInputID, IdempotencyKey: op.IdempotencyKey,
		OperationID: op.OperationID, AuthorizationRef: op.GrantRequestID, Harness: op.Harness,
	})
	if err != nil {
		if errors.Is(err, harness.ErrStale) {
			executor.abandonBudgetReservation(ctx, op)
			return executor.harnessRefusal(command, err)
		}
		if errors.Is(err, generation.ErrNotSubmitted) {
			// The frozen input went stale before any Task was written (#516):
			// the Agent reads why and prepares the step again; replaying this
			// authorization would only meet the same refusal.
			executor.abandonBudgetReservation(ctx, op)
			message := executor.chat.Presentation.Messages.GenerationInputStale
			if message == "" {
				message = executor.chat.Presentation.Messages.GenerationError
			}
			return executor.rejectBecause(command, message, err)
		}
		failure := executor.executionFailure(command, "")
		failure.NoSubmission = KnownNotSubmitted(err)
		failure.RetryAfter = admissionRetryAfter(err)
		if failure.RetryAfter == 0 {
			if failure.NoSubmission {
				executor.abandonBudgetReservation(ctx, op)
			}
			return chat.ToolResult{NoSubmission: failure.NoSubmission}, err
		}
		// With RetryAfter the turn resubmits this same authorization later, so
		// its reservation stays.
		return failure, err
	}
	// From here the step really accepted a paid Task. Every path below reports
	// that submission, so the correction is counted exactly once for this
	// operation (the same operation means the same correction, even when a
	// restart replays the call).
	defer func() {
		result = executor.attachOperationCorrection(ctx, command, op, result)
	}()
	task, err := executor.gateway.Get(ctx, generation.OwnerID(op.OwnerID), accepted.TaskID)
	if err != nil {
		return executor.awaitTask(command, accepted.TaskID,
			executor.taskWaitDeadline(command, generation.Offering{}), err)
	}
	if task.OwnerID != generation.OwnerID(op.OwnerID) || task.SessionID != op.SessionID ||
		task.ID != accepted.TaskID {
		return chat.ToolResult{TaskID: string(accepted.TaskID)},
			errors.New("agent operation accepted task identity mismatch")
	}
	if observe != nil {
		if err := observe(chat.ToolObservation{Registered: true, TaskID: string(task.ID),
			Capability: string(task.Capability), AIModel: task.Offering.ModelID,
			NativeQuote: task.NativeQuote, EstimatedCredits: statedTaskCredits(task), ApprovalSource: approvalSource(grant)}); err != nil {
			return executor.awaitTask(command, task.ID, executor.taskWaitDeadline(command, task.Offering), err)
		}
	}
	info := taskStep(task, approvalSource(grant))
	info.StyleSources = styleSources
	info.ReferenceNote = executor.operationReferenceNote(command, op, prepared, task.Offering)
	if summary, found, err := executor.grants.BudgetForGrant(ctx, op.OwnerID, op.GrantRequestID); err == nil && found {
		info.Budget = &summary
	}
	if trace == nil {
		trace = executor.promptTraceFromPrepared(ctx, command, task.Offering, prepared.NormalizedInput)
	}
	info.PromptFinal, info.PromptNote = executor.promptReport(command, command.Tool, task.Offering, trace)
	info.frozenInput, info.frozenAdjustments = prepared.NormalizedInput, prepared.ParameterAdjustments
	return executor.wait(ctx, command, task.Offering, task.ID, observe, info)
}

// AgentGrantMatchesOperation reports whether a grant is exactly the one the
// agent operation froze: same owner, session, offering, prepared input, key and
// trigger turn.
func AgentGrantMatchesOperation(grant executiongrant.Grant, op Operation) bool {
	return agentGrantMatchesOperation(grant, op)
}

func agentGrantMatchesOperation(grant executiongrant.Grant, op Operation) bool {
	return grant.Harness == op.Harness && grant.RequestID == op.GrantRequestID && grant.OwnerID == op.OwnerID &&
		grant.SessionID == op.SessionID && grant.OperationID == op.OperationID &&
		grant.IdempotencyKey == op.IdempotencyKey &&
		grant.PreparedInputID == string(op.PreparedInputID) &&
		grant.PreparedInputHash == op.PreparedInputHash &&
		grant.OfferingID == string(op.OfferingID) &&
		grant.OfferingRevision == op.OfferingRevision &&
		grant.PlanStepID == "" && grant.Source == executiongrant.AgentPending &&
		grant.TriggerTurnID == op.AssistantMessageID
}

// abandonBudgetReservation gives back the plan reservation of an approved
// grant whose submit was refused for good in this turn. A retry is a new tool
// call with a new grant, so without it the credits would stay reserved until
// a new plan replaces this one (#103 review). The release is idempotent and
// does nothing for a grant without a reservation or one already bound.
func (executor *Executor) abandonBudgetReservation(ctx context.Context, op Operation) {
	if executor.grants == nil || op.GrantRequestID == "" {
		return
	}
	if err := executor.grants.AbandonBudgetReservation(context.WithoutCancel(ctx), op.OwnerID, op.GrantRequestID); err != nil &&
		executor.logger != nil {
		executor.logger.WarnContext(ctx, "budget reservation release failed",
			"grant_request_id", op.GrantRequestID, "error", err)
	}
}

// stepCapResult is the tool result of a 3D step the steps mode refused (#330):
// a failure whose text is the Schema's step-cap message with the asset's used
// steps and its cap, in the turn's locale. Nothing was submitted. The deciding
// standing is recorded so the result's steps object repeats the same numbers.
func (executor *Executor) stepCapResult(ctx context.Context, command chat.ToolCommand, summary executiongrant.StepSummary) chat.ToolResult {
	recordStepSummary(ctx, summary)
	text := ""
	if executor.stepPolicy != nil {
		text = executor.stepPolicy.Messages.CapReached
	}
	if text == "" {
		text = executor.chat.Agent.ConsentDeniedContent
	}
	if localize := executor.localizeText(command); localize != nil {
		text = localize(text)
	}
	text = strings.NewReplacer(
		"{used}", strconv.Itoa(summary.Used),
		"{cap}", strconv.Itoa(summary.Cap),
	).Replace(text)
	return executor.refusal(command, refusalStepCap, text)
}
