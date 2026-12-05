package chat

import (
	"context"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
)

// approvalModePrompt tells the Agent the session's real paid-step approval
// mode (#7), so it states the mode from a fact instead of guessing it from
// the conversation. The mode is the session's stored one, normalized by the
// approval policy exactly as the execution grant reads it, and is read on
// every model request, so a switch made between rounds shows up in the next
// one. The words come from application.chat.approval_policy.prompt.
//
// When the mode cannot be read (no session yet, or the lookup fails) the block
// is left out: an Agent that is told nothing can only say it does not know,
// while a defaulted mode could be wrong and send it into the confusion this
// block exists to prevent.
func (orchestrator *Orchestrator) approvalModePrompt(ctx context.Context, ownerID, sessionID string) string {
	prompt := orchestrator.schema.ApprovalPolicy.Prompt
	if orchestrator.service == nil || sessionID == "" || strings.TrimSpace(prompt.ContextTemplate) == "" {
		return ""
	}
	mode, err := orchestrator.service.SessionApprovalMode(ctx, ownerID, sessionID)
	if err != nil {
		if orchestrator.logger != nil {
			orchestrator.logger.Warn("读取会话批准方式失败，本轮提示词不带批准方式", "error", err)
		}
		return ""
	}
	text, ok := prompt.Mode(mode)
	if !ok {
		return ""
	}
	block := strings.NewReplacer(
		"{mode}", text.Label,
		"{description}", orchestrator.checkpointText(mode, text.Description),
	).Replace(prompt.ContextTemplate)
	if mode == approvalpolicy.ModeBudget {
		// The budget mode's own fact: whether a plan is active, what it allows
		// and how much of it is left (#103). The mode text alone cannot say
		// that, and an Agent that guesses would either skip a card or open one
		// the budget already covers.
		block += orchestrator.productionBudgetPrompt(ctx, ownerID, sessionID)
	}
	return block
}

// checkpointText fills the {checkpoint} placeholder of an Agent-facing text
// with the approval window the Schema declares for the mode
// (approval_policy.generation_checkpoint, #702), so the number the Agent reads
// is the one the server enforces and a changed window changes the text too.
// A mode without a window keeps no number: the Catalog validation refuses a
// text that names the placeholder for such a mode.
func (orchestrator *Orchestrator) checkpointText(mode, text string) string {
	return strings.ReplaceAll(text, "{checkpoint}",
		strconv.Itoa(orchestrator.schema.ApprovalPolicy.GenerationCheckpoint[mode]))
}

// productionBudgetPrompt renders the session's production budget through the
// Schema's context_template. It shows the active (or exhausted) plan; a plan
// that is still waiting for the person is shown instead, with no spending yet.
// Without either, the Schema's no-plan state and text tell the Agent to
// propose a plan before a multi-step paid job. Every amount is listed per
// credit unit with its label; different units are never added (#120).
func (orchestrator *Orchestrator) productionBudgetPrompt(ctx context.Context, ownerID, sessionID string) string {
	config := orchestrator.schema.ApprovalPolicy.Budget
	if orchestrator.service == nil || strings.TrimSpace(config.ContextTemplate) == "" {
		return ""
	}
	format := budget.AmountFormat{LegacyLabel: config.LegacyUnitLabel, Separator: config.UnitSeparator}
	// The notes and the no-plan text are inserted by the replacer below and
	// never rescanned, so their own {checkpoint} is filled first. A plan's own
	// line is the plan's data and is inserted as it is.
	window := strconv.Itoa(orchestrator.schema.ApprovalPolicy.GenerationCheckpoint[approvalpolicy.ModeBudget])
	state, limit, spent, reserved, remaining := config.NoPlanState, "0", "0", "0", "0"
	planText := strings.ReplaceAll(config.NoPlanText, "{checkpoint}", window)
	acceptance, checkpoints, contingencies := "", "", ""
	summary, found, err := orchestrator.service.ProductionBudgetSummary(ctx, ownerID, sessionID)
	if err != nil || !found {
		summary, found, err = orchestrator.service.PendingProductionBudget(ctx, ownerID, sessionID)
	}
	if err == nil && found {
		state = summary.State
		limit = format.Units(summary.Units, budget.LimitOf)
		spent = format.Units(summary.Units, budget.SpentOf)
		reserved = format.Units(summary.Units, budget.ReservedOf)
		remaining = format.Units(summary.Units, budget.RemainingOf)
		planText = summary.Plan.PromptLine(format)
		acceptance = summary.Plan.AcceptanceLine()
		checkpoints = summary.Plan.CheckpointLine()
		contingencies = summary.Plan.ContingencyLine(format)
	}
	// #410: a finished plan may not spend any more, so the sentence that says
	// its steps are approved by budget would be false. The Schema declares both
	// sentences and the state picks one; a historical Catalog has no
	// placeholder and keeps its inline wording. #564: a plan waiting for the
	// person, used up, closed or refused cannot spend either, so a state may
	// declare its own note in place of the auto-approval sentence.
	autoApproval := config.AutoApprovalNote
	if state == budget.StateCompleted {
		autoApproval = config.CompletedNote
	}
	label := state
	for _, declared := range config.States {
		if declared.ID == state {
			label = declared.Label
			if strings.TrimSpace(declared.Note) != "" {
				autoApproval = declared.Note
			}
			break
		}
	}
	report := config.Acceptance.Report
	if orchestrator.texts != nil {
		report = orchestrator.text(ctx, report)
	}
	autoApproval = strings.ReplaceAll(autoApproval, "{checkpoint}", window)
	return strings.NewReplacer(
		"{state}", label,
		"{limit}", limit,
		"{spent}", spent,
		"{reserved}", reserved,
		"{remaining}", remaining,
		"{plan}", planText,
		"{acceptance}", acceptance,
		"{checkpoints}", checkpoints,
		"{contingencies}", contingencies,
		"{auto_approval}", autoApproval,
		"{report}", report,
		"{checkpoint}", window,
	).Replace(config.ContextTemplate)
}
