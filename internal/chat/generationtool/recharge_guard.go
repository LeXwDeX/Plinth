package generationtool

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// SessionTasks is the read side of the task kernel the recharge guard uses:
// the session's recent Tasks, a full Task, and the source of a recovery Task.
type SessionTasks interface {
	List(context.Context, generation.TaskListScope, generation.ListQuery) (generation.TaskPage, error)
	Get(context.Context, generation.OwnerID, generation.TaskID) (generation.Task, error)
	TaskRecoveryProvenance(context.Context, generation.Task) (*generation.RecoveryProvenance, error)
	// SessionRefetchSources maps each upstream refetch Task (#295) of the
	// session to the failed Task whose accepted result it reads again.
	SessionRefetchSources(context.Context, generation.OwnerID, string) (map[generation.TaskID]generation.TaskID, error)
	// RefetchEligibility says what a canceled Task was, or may have been,
	// charged (CanceledCharge, #1345).
	RefetchEligibility(context.Context, generation.OwnerID, generation.TaskID) (generation.RefetchEligibility, error)
}

// rechargeScanLimit bounds how many of the session's newest Tasks the guard
// reads. A charged failure without a result older than that many Tasks of the
// session is no longer the "previous attempt" a resubmission repeats.
const rechargeScanLimit = 100

// RechargeKinds returns the capabilities whose Tasks count as "the same kind" as
// a step about to run on the Offering, for every entry (#1321). tool is every
// capability of the tool that prepared the step (nil when there is none).
//
// A generation step counts by its whole tool: the Agent may move between a
// tool's capabilities (text-to-image and image-to-image, text-to-3d and
// image-to-3d) or models when it "tries again", so neither the Offering nor the
// exact input identifies a repeat. A processing tool instead holds unrelated
// steps (remesh, rigging, split), so a step on an Offering of the Schema's
// processing domain counts by its own capability alone, and one that bills
// nothing repeats no charge: it has no kinds. That is a local step, or one of a
// metered provider whose declared price is zero (the rig and print checks).
func RechargeKinds(offering generation.Offering, capability generation.Capability,
	tool []generation.Capability) []generation.Capability {
	if offering.Domain == generation.DomainProcessing {
		if !offering.CreditsMetered || offering.NativePricing != nil && offering.NativePricing.Free() {
			return nil
		}
		return []generation.Capability{capability}
	}
	return append([]generation.Capability{capability}, tool...)
}

// RechargeGuard is the guard of the grant service: the steps of three-view
// groups and Agent processing plans, which no tool prepared one by one, count by
// their own capability.
func RechargeGuard(tasks SessionTasks, schema catalog.ChatSchema,
	offerings func(generation.OfferingID) (generation.Offering, bool)) executiongrant.RechargeGuard {
	return func(ctx context.Context, ownerID, sessionID, offeringID, capability string) (string, error) {
		offering, _ := offerings(generation.OfferingID(offeringID))
		unstored, err := UnstoredChargedTasks(ctx, tasks, schema, generation.OwnerID(ownerID), sessionID,
			RechargeKinds(offering, generation.Capability(capability), nil))
		if err != nil || len(unstored) == 0 {
			return "", err
		}
		return string(unstored[0]), nil
	}
}

// chargedWithoutResult reports whether repeating a failed Task may charge a
// second time, as the Schema declares it for an Offering that bills in credits:
// the upstream finished and charged (generation_failed_metered_by_class,
// MeteredFailureMessage), the upstream reports a charge for the failed job
// (generation_failed_charged, ChargedFailureMessage, #1329), or the failure is
// ambiguous and may have been charged (generation_failed_ambiguous or the class
// text, AmbiguousFailureMessage: an unknown submission, an accepted job that
// waited or ran too long, #1321, or one the provider timed out without saying
// whether it charged, #1360).
func chargedWithoutResult(schema catalog.ChatSchema, metered bool, failure *generation.Failure) bool {
	return metered && (MeteredFailureMessage(schema, metered, failure) != "" ||
		ChargedFailureMessage(schema, failure) != "" ||
		AmbiguousFailureMessage(schema, failure) != "")
}

// ChargeUnconfirmed reports whether the earlier Task a held step repeats only
// may have been charged (#1321), so the card, the Agent and the MCP answer must
// not say the provider finished it or that its result can be fetched for free.
// So does a job that failed and reports a charge itself (#1329) or leaves it
// open (#1360), and a canceled one (#1398): there is no result to fetch, and
// the platform did not check the account. A conversion that succeeded without saving a file was charged.
// A Task that cannot be read counts as unconfirmed: that wording claims less.
func ChargeUnconfirmed(ctx context.Context, tasks interface {
	Get(context.Context, generation.OwnerID, generation.TaskID) (generation.Task, error)
}, owner generation.OwnerID, id generation.TaskID) bool {
	task, err := tasks.Get(ctx, owner, id)
	return err != nil || task.State != generation.TaskSucceeded && (task.State == generation.TaskCanceled || task.Failure == nil || chargeUnconfirmed(task.Failure))
}

// chargeUnconfirmed reports a failure that may have been charged though the
// provider finished no result.
func chargeUnconfirmed(failure *generation.Failure) bool {
	return failure.Charged || failure.ChargeUnconfirmed || upstreamFailureAmbiguous(failure)
}

// lostFileAt says when a Task last ended a file it was asked for without saving
// it; ok is false when it lost none. These states are final
// (applyResourceUpdates). A file settled before the kernel recorded that time
// (#1358) counts from the Task's last change, which claims no answer too early.
func lostFileAt(task generation.Task) (at time.Time, ok bool) {
	for _, resource := range task.Resources {
		switch resource.State {
		case generation.ResourceFailed, generation.ResourceIncomplete, generation.ResourceDenied, generation.ResourceAbandoned:
			ok = true
			if resource.SettledAt.IsZero() {
				return task.UpdatedAt, true
			}
			if resource.SettledAt.After(at) {
				at = resource.SettledAt
			}
		}
	}
	return at, ok
}

// UnstoredChargedTasks returns the session's Tasks that failed when the upstream
// had charged, or may have charged, and gave no result (chargedWithoutResult)
// or that are format conversions canceled when they may have been charged
// or succeeded without saving a file (#1398), and that nothing has answered
// since: no Task able to produce the same kind of result was created in the session after the failure, and no asset recovery of
// it is under way or done. The Tasks the upstream finished come first, then the
// ones that only may have been charged (#1321, #1329, #1360), each newest first: callers name
// the first one, and only a finished one may still have a result to fetch for
// free (#295), which the person must hear before paying again. kinds are the
// capabilities whose Tasks count as "the same kind". A repeat of such a step
// charges again, so every entry that submits steps on
// someone's behalf (the Agent, the external MCP service) sends a step that
// would repeat one to a person instead of approving it (#294).
//
// A later Task of the same kind proves a decision was made after the failure:
// a person ran it from the workspace, retried it from the task list, or
// approved it on a card this guard forced. That is what clears the guard. After
// a processing step a free one of the same capability (the local conversion)
// does not count: it is another way, not a decision to pay again.
func UnstoredChargedTasks(ctx context.Context, tasks SessionTasks, schema catalog.ChatSchema,
	owner generation.OwnerID, session string, kindList []generation.Capability) ([]generation.TaskID, error) {
	if tasks == nil || owner == "" || session == "" || len(kindList) == 0 {
		return nil, nil
	}
	kinds := map[generation.Capability]bool{}
	for _, kind := range kindList {
		kinds[kind] = true
	}
	page, err := tasks.List(ctx, generation.OwnTasks(owner),
		generation.ListQuery{SessionID: session, Limit: rechargeScanLimit})
	if err != nil {
		return nil, err
	}
	refetches, err := tasks.SessionRefetchSources(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	recovered := map[generation.TaskID]bool{}
	var latest, latestPaid time.Time
	for _, task := range page.Tasks {
		// A refetch reads the charged result again without a new charge (#295).
		// Only a succeeded refetch means the result was recovered; while it is
		// queued, running or materializing, and after it failed or was canceled,
		// the earlier result is still not in hand. It is free, so it is never
		// the later same-kind decision that clears the guard either.
		if source, refetch := refetches[task.ID]; refetch {
			if task.State == generation.TaskSucceeded {
				recovered[source] = true
			}
			continue
		}
		if kinds[task.Capability] && task.CreatedAt.After(latest) {
			latest = task.CreatedAt
		}
		if kinds[task.Capability] && task.Offering.CreditsMetered && task.CreatedAt.After(latestPaid) {
			latestPaid = task.CreatedAt
		}
		// An asset recovery answers the failure only after it actually
		// succeeded; a queued, running, materializing, failed or canceled one
		// leaves the result out of hand.
		if task.Capability != schemacontract.AssetRecovery || task.State != generation.TaskSucceeded {
			continue
		}
		full, err := tasks.Get(ctx, owner, task.ID)
		if err != nil {
			return nil, err
		}
		provenance, err := tasks.TaskRecoveryProvenance(ctx, full)
		if err != nil {
			return nil, err
		}
		if provenance != nil {
			recovered[provenance.SourceTaskID] = true
		}
	}
	var finished, unconfirmed []generation.TaskID
	for _, task := range page.Tasks {
		// The person who cancels a generation decided not to have it; a canceled
		// format conversion is still a missing file of the model, which the Agent
		// would convert again (#1398).
		// So is one whose paid run succeeded without saving its file.
		canceled := task.State == generation.TaskCanceled && task.Capability == schemacontract.FormatConversion
		finishedRun := task.State == generation.TaskSucceeded && task.Capability == schemacontract.FormatConversion
		failed := task.State == generation.TaskFailed && task.Failure != nil && chargedWithoutResult(schema, true, task.Failure)
		if !kinds[task.Capability] || recovered[task.ID] || !canceled && !finishedRun && !failed {
			continue
		}
		failedAt := task.UpdatedAt
		if task.FinishedAt != nil {
			failedAt = *task.FinishedAt
		}
		if finishedRun {
			failedAt = task.UpdatedAt // the latest a file can have been given up; lostFileAt has the time
		}
		if latestPaid.After(failedAt) {
			continue // a same-kind paid Task was started after this failure was known
		}
		// The list projection omits the Offering's domain; read the Task.
		full, err := tasks.Get(ctx, owner, task.ID)
		if err != nil {
			return nil, err
		}
		if latest.After(failedAt) && full.Offering.Domain != generation.DomainProcessing {
			continue // any same-kind Task answers a generation step
		}
		if finishedRun {
			if lostAt, lost := lostFileAt(full); lost && full.Offering.CreditsMetered && !latestPaid.After(lostAt) {
				finished = append(finished, task.ID)
			}
			continue
		}
		if canceled {
			if !full.Offering.CreditsMetered {
				continue
			}
			run, err := tasks.RefetchEligibility(ctx, owner, task.ID)
			if err != nil {
				return nil, err
			}
			if run.CanceledCharge != generation.CanceledUncharged {
				unconfirmed = append(unconfirmed, task.ID)
			}
			continue
		}
		if !chargedWithoutResult(schema, full.Offering.CreditsMetered, full.Failure) {
			continue
		}
		if chargeUnconfirmed(full.Failure) {
			unconfirmed = append(unconfirmed, task.ID)
		} else {
			finished = append(finished, task.ID)
		}
	}
	return append(finished, unconfirmed...), nil
}

// awaitingApproval is what the Agent reads about a step that now waits on its
// approval card: the Schema's waiting text, the service, and the frozen price
// as the card shows it, split into base and extra with what the extra pays
// for (#321 I), so a reply quotes it instead of estimating. When the step uses
// fewer of the reference pictures than the turn gave, the tool's reference
// note says so (#329 E), as the card and the finished result do.
func (executor *Executor) awaitingApproval(ctx context.Context, command chat.ToolCommand, op Operation, decision executiongrant.PolicyResult) string {
	tool := command.Tool
	content := map[string]any{"status": "awaiting_approval", "message": executor.rechargeContent(ctx, command, op)}
	if status := executor.chat.Agent.ConsentWaitingStatus; status != "" {
		content["status_text"] = executor.localized(command, status)
	}
	// A budget-mode step that the plan could not cover says why it needs a
	// person, and what the plan still holds (#103), so the Agent does not
	// repeat the same request or misreport the budget. Both keys are declared
	// by the tool's result_fields (#103 review B4).
	if decision.Reason != "" {
		if key := tool.ResultFields.Reason; key != "" {
			content[key] = decision.Reason
		}
	}
	if decision.Budget != nil {
		if key := tool.ResultFields.Budget; key != "" {
			content[key] = budgetResult(*decision.Budget)
		}
	}
	if gateway, ok := executor.gateway.(preparedGateway); ok {
		if prepared, err := gateway.GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID); err == nil {
			for _, offering := range executor.gateway.Offerings(prepared.Capability) {
				if offering.ID != prepared.OfferingID {
					continue
				}
				content["provider"] = executor.localized(command, offering.ProviderName)
				content["model"] = executor.localized(command, offering.ModelName)
				if key := tool.ResultFields.ReferenceNote; key != "" {
					if note := executor.operationReferenceNote(command, op, prepared, offering); note != "" {
						content[key] = note
					}
				}
				// #129: the card's frozen values over the purpose's budget.
				if note := executor.purposeBudgetNote(command, offering, prepared.NormalizedInput); note != "" {
					content[tool.ResultFields.PurposeBudgetNote] = note
				}
				switch quote := quoteOf(offering, prepared.NormalizedInput, prepared.NativeQuote, executor.localizeText(command)).(type) {
				case creditQuote:
					content["quote"] = quote
				case map[string]string:
					content["native_quote"] = quote
				}
			}
		}
	}
	encoded, _ := json.Marshal(content)
	return string(encoded)
}

// rechargeContent is the tool result of a step the guard sent to an approval
// card: the Schema's consent_recharge_content naming the earlier Task, or its
// consent_recharge_unconfirmed_content when that Task only may have been charged
// (#1321). The plain waiting text stands in for one the Schema does not declare.
func (executor *Executor) rechargeContent(ctx context.Context, command chat.ToolCommand, op Operation) string {
	template := ""
	if op.RechargeTaskID != "" {
		template = executor.chat.Agent.ConsentRechargeContent
		if executor.tasks == nil || ChargeUnconfirmed(ctx, executor.tasks, generation.OwnerID(op.OwnerID), generation.TaskID(op.RechargeTaskID)) {
			template = executor.chat.Agent.ConsentRechargeUnconfirmedContent
		}
	}
	if template == "" {
		return executor.localized(command, executor.chat.Agent.ConsentWaitingContent)
	}
	return strings.ReplaceAll(executor.localized(command, template), "{task_id}", op.RechargeTaskID)
}
