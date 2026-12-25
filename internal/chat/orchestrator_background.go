package chat

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// ErrTurnBackgroundUnavailable means the session has no waiting turn that may
// stop waiting while its Tasks keep running (#137).
var ErrTurnBackgroundUnavailable = errors.New("chat orchestrator: turn cannot continue in the background")

// backgroundReadWarnInterval bounds how often a failing availability read of
// one session is logged as a warning: the composer asks every few seconds.
const backgroundReadWarnInterval = time.Minute

// TurnBackgroundAvailable reports whether the session's waiting turn may stop
// waiting while its Tasks keep running (#137). It changes nothing. The
// composer polls it, so a failed read (the turn or one of its Tasks) answers
// false and is logged as a warning at most once per interval and session;
// the other failures of that interval are logged at debug level.
func (orchestrator *Orchestrator) TurnBackgroundAvailable(ctx context.Context, ownerID, sessionID string) bool {
	turn, waiting, err := orchestrator.service.WaitingTurn(ctx, ownerID, sessionID)
	available := false
	if err == nil && waiting {
		available, err = orchestrator.backgroundEligible(ctx, turn)
	}
	if err != nil {
		orchestrator.noteBackgroundReadFailure(ownerID, sessionID, err)
		return false
	}
	return available
}

func (orchestrator *Orchestrator) noteBackgroundReadFailure(ownerID, sessionID string, err error) {
	key := orchestrator.turnKey(ownerID, sessionID)
	now := time.Now()
	orchestrator.backgroundWarnMu.Lock()
	last, warned := orchestrator.backgroundWarned[key]
	warn := !warned || now.Sub(last) >= backgroundReadWarnInterval
	if warn {
		for other, at := range orchestrator.backgroundWarned {
			if now.Sub(at) >= backgroundReadWarnInterval {
				delete(orchestrator.backgroundWarned, other)
			}
		}
		orchestrator.backgroundWarned[key] = now
	}
	orchestrator.backgroundWarnMu.Unlock()
	if warn {
		orchestrator.logger.Warn("读取后台继续条件失败，按不可用回答", "session_id", sessionID, "error", err)
		return
	}
	orchestrator.logger.Debug("读取后台继续条件失败，按不可用回答", "session_id", sessionID, "error", err)
}

// ContinueTurnInBackground ends the session's waiting turn without cancelling
// its Tasks (#137). The choice is written onto the turn's checkpoint by the
// same compare-and-swap that wakes the turn, which fails once a stop was
// requested: a stop that came first still cancels, and a stop that comes
// later finds the choice and cancels nothing. Process then ends the turn
// (finalizeBackgroundTurn), also after a restart.
func (orchestrator *Orchestrator) ContinueTurnInBackground(ctx context.Context, ownerID, sessionID string) error {
	turn, waiting, err := orchestrator.service.WaitingTurn(ctx, ownerID, sessionID)
	if err != nil {
		return err
	}
	if !waiting {
		return ErrTurnBackgroundUnavailable
	}
	eligible, err := orchestrator.backgroundEligible(ctx, turn)
	if err != nil {
		return err
	}
	if !eligible {
		return ErrTurnBackgroundUnavailable
	}
	checkpoint := turn.Checkpoint
	checkpoint.Background = true
	if _, err := orchestrator.service.SaveTurnCheckpoint(ctx, turn, orchestrator.service.TurnQueuedState(),
		checkpoint, false); err != nil {
		if errors.Is(err, ErrTurnCheckpointConflict) {
			// The Tasks finished and the turn woke, or a stop came first.
			return ErrTurnBackgroundUnavailable
		}
		return err
	}
	// A full queue leaves the queued turn to the waiting scanner.
	if err := orchestrator.Enqueue(ProcessTurn{OwnerID: ownerID, SessionID: sessionID,
		AssistantMessageID: turn.AssistantMessageID, Options: turn.Options}); err != nil {
		orchestrator.logger.Warn("后台继续的轮次入队暂失败，等待扫描重试",
			"assistant_message_id", turn.AssistantMessageID, "error", err)
	}
	return nil
}

// backgroundEligible reports whether a turn qualifies: it waits on Tasks, no
// stop was requested, every call it waits for is a paid-task tool the Schema
// allows with its Task already submitted, and at least one of those Tasks
// still runs and either sits in the Provider's own queue or has run past the
// Schema threshold. The allowed calls are generation steps and, when it shares
// the batch with one, the three-view SkillRun submitter; a successful lone
// SkillRun receipt does not wait, so it reaches this check only when verifying
// or binding that receipt failed and the call waits on its submitted Task. A
// Processing Plan is always refused.
func (orchestrator *Orchestrator) backgroundEligible(ctx context.Context, turn Turn) (bool, error) {
	policy := orchestrator.schema.Agent.BackgroundWait
	if policy == nil || orchestrator.taskGet == nil || turn.State != orchestrator.service.TurnWaitingTaskState() ||
		turn.StopRequested || turn.Checkpoint.Background {
		return false, nil
	}
	entries := turn.Checkpoint.WaitingCalls()
	if len(entries) == 0 {
		return false, nil
	}
	names := map[string]string{}
	for _, call := range turn.Checkpoint.Completion.ToolCalls {
		names[call.ID] = call.Name
	}
	for _, call := range turn.Checkpoint.Assistant.ToolCalls {
		names[call.ID] = call.Name
	}
	threshold := time.Duration(policy.AfterSeconds) * time.Second
	now := time.Now()
	qualifies := false
	for _, entry := range entries {
		// A submission queued for an admission retry has no Task that could
		// keep running: the turn must stay to submit it.
		if entry.TaskID == "" || !policy.Allows(names[entry.CallID]) {
			return false, nil
		}
		task, err := orchestrator.taskGet(ctx, turn.OwnerID, entry.TaskID)
		if generation.IsCode(err, generation.ErrNotFound) {
			// The waiting scanner ends a wait on a deleted Task at its deadline.
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if task.ID != generation.TaskID(entry.TaskID) || task.OwnerID != generation.OwnerID(turn.OwnerID) ||
			task.SessionID != turn.SessionID {
			return false, nil
		}
		if task.State.Terminal() {
			continue
		}
		if task.UpstreamQueue != nil || !task.CreatedAt.IsZero() && now.Sub(task.CreatedAt) >= threshold {
			qualifies = true
		}
	}
	return qualifies, nil
}

// backgroundFinalizeAttempts bounds how often one background turn's ending is
// tried (#429). Its steps are idempotent, so a write that failed once may
// succeed again; the caller ends the turn as failed after the last attempt,
// because nothing else would retry it in the live process.
const backgroundFinalizeAttempts = 3

// backgroundFinalizeRetryDelay spaces those attempts apart, so a transient
// storage failure (a locked database, a short outage) can clear.
const backgroundFinalizeRetryDelay = 100 * time.Millisecond

// finalizeBackgroundTurn ends a turn whose person stopped waiting while its
// Tasks keep running (#137). Nothing is cancelled: each waited call keeps its
// Task binding, is marked Background for later turns, and its consent claim
// is settled as submitted (the same settlement a bound Task gets on stop), so
// the step is neither refused nor released and the production-plan
// reservation stays until the kernel settles the Task. The turn closes as done
// with the Schema note; the results reach the task tray and the task center,
// never this conversation.
//
// #429: every step is attempted on a copy of the reply, so a failed attempt
// leaves nothing behind, and the whole ending is retried a bounded number of
// times before it is reported. The caller then ends the turn as failed; the
// Tasks keep running either way, since the durable background choice already
// took them out of this turn's hands.
func (orchestrator *Orchestrator) finalizeBackgroundTurn(ctx context.Context, command ProcessTurn, turn Turn,
	assistant *Message) error {
	var err error
	for attempt := 1; attempt <= backgroundFinalizeAttempts; attempt++ {
		candidate := copyMessage(*assistant)
		err = orchestrator.finalizeBackgroundTurnOnce(ctx, command, turn, &candidate)
		if err == nil {
			*assistant = candidate
			return nil
		}
		if ctx.Err() != nil || attempt == backgroundFinalizeAttempts {
			break
		}
		orchestrator.logger.Warn("后台继续的轮次收尾失败，准备重试",
			"session_id", command.SessionID,
			"assistant_message_id", command.AssistantMessageID,
			"attempt", attempt,
			"error", err)
		select {
		case <-ctx.Done():
			// 进程停机：不再尝试，轮次保持排队交给重启后的收尾。
			return err
		case <-time.After(backgroundFinalizeRetryDelay):
		}
	}
	return err
}

// finalizeBackgroundTurnOnce is one attempt of finalizeBackgroundTurn.
func (orchestrator *Orchestrator) finalizeBackgroundTurnOnce(ctx context.Context, command ProcessTurn, turn Turn,
	assistant *Message) error {
	ctx = catalog.WithLocale(context.WithoutCancel(ctx), command.Options.Locale)
	messages, err := orchestrator.service.ListMessages(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return err
	}
	for _, stored := range messages {
		if stored.ID != command.AssistantMessageID {
			continue
		}
		for index := range assistant.ToolCalls {
			for _, call := range stored.ToolCalls {
				if assistant.ToolCalls[index].ID == call.ID {
					mergeStoredToolCall(&assistant.ToolCalls[index], call)
				}
			}
		}
		break
	}
	for _, entry := range turn.Checkpoint.WaitingCalls() {
		if entry.TaskID == "" {
			continue
		}
		found := false
		for index := range assistant.ToolCalls {
			call := &assistant.ToolCalls[index]
			if call.ID != entry.CallID {
				continue
			}
			found = true
			if call.TaskID == "" {
				call.TaskID = entry.TaskID
			}
			if call.TaskID != entry.TaskID {
				return ErrTurnCheckpointConflict
			}
			call.Background = true
		}
		if !found {
			orchestrator.logger.Warn("后台继续的等待调用不在回复里",
				"assistant_message_id", command.AssistantMessageID, "call_id", entry.CallID)
		}
	}
	// Steps the turn finished before it went on in the background keep their
	// closing model line (#1087); the waiting steps have no model to report
	// yet. A finalizer that runs again (a retry, the restart) finds its own
	// line at the end and writes it once.
	modelNote := orchestrator.modelUsedNote(ctx, turn.Checkpoint.ModelUses)
	assistant.Content = withoutModelUsedNote(assistant.Content, modelNote)
	if policy := orchestrator.schema.Agent.BackgroundWait; policy != nil {
		note := orchestrator.text(ctx, policy.TurnContent)
		switch {
		case assistant.Content == "" || assistant.Content == orchestrator.schema.State.PendingContent:
			assistant.Content = note
		case !strings.HasSuffix(assistant.Content, note):
			assistant.Content += "\n" + note
		}
	}
	assistant.Content = withModelUsedNote(assistant.Content, modelNote)
	// Pictures that calls of this reply already returned stay with it.
	for _, url := range turn.Checkpoint.ImageURLs {
		known := false
		for _, existing := range assistant.ImageURLs {
			known = known || existing == url
		}
		if !known {
			assistant.ImageURLs = append(assistant.ImageURLs, url)
		}
	}
	orchestrator.attachAssistantResults(ctx, command.OwnerID, assistant)
	// The done event is the ending's (endTurn, #1092), written after this reply.
	return orchestrator.service.UpdateMessage(ctx, command.OwnerID, *assistant)
}

// failureReasonText is the Schema text of a reason the platform named itself
// (an import refusal, #1029) in the turn's language, or "" when the failure
// names none. Such a failure keeps only a diagnostic name in SafeDetail.
func (orchestrator *Orchestrator) failureReasonText(ctx context.Context, failure *generation.Failure) string {
	if failure == nil || !strings.HasPrefix(failure.Reason, "failure.reason.") {
		return ""
	}
	text := orchestrator.texts.Message(catalog.LocaleFrom(ctx), failure.Reason)
	if text == "" {
		return ""
	}
	return strings.ReplaceAll(text, "{detail}", failure.ReasonArg)
}

// backgroundTaskVisible reports whether a background Task belongs in the next
// prompt: running Tasks always do; a failed Task only when it finished after
// the Agent's last reply (otherwise that reply already had the failure).
func backgroundTaskVisible(task generation.Task, lastAssistantAt time.Time) bool {
	if !task.State.Terminal() {
		return true
	}
	// So is one the person stopped (#1444); one the provider canceled stays out.
	_, stopped := generation.UserCanceled(task)
	if !stopped && (task.State != generation.TaskFailed || task.Failure == nil) {
		return false
	}
	if task.FinishedAt == nil || lastAssistantAt.IsZero() {
		return true
	}
	return task.FinishedAt.After(lastAssistantAt)
}

// backgroundTasksPrompt lists, for the Agent, the Tasks of this session that
// the person stopped waiting for and that still run (#137), so a later turn
// looks them up instead of submitting the same paid generation again. Only the
// newest background calls are read (Schema max_listed_tasks), which bounds the
// Task reads of every turn; an unreadable Task is left out.
func (orchestrator *Orchestrator) backgroundTasksPrompt(ctx context.Context, ownerID, sessionID string,
	history []Message) string {
	policy := orchestrator.schema.Agent.BackgroundWait
	if policy == nil || orchestrator.taskGet == nil || ownerID == "" || sessionID == "" {
		return ""
	}
	// A background Task that failed after the Agent's last reply is news the Agent has not had a chance to
	// report; failed Tasks from before that reply were already available to it and are not repeated.
	lastAssistantAt := time.Time{}
	for index := len(history) - 1; index >= 0; index-- {
		if history[index].Role == "assistant" {
			lastAssistantAt = history[index].CreatedAt
			break
		}
	}
	var lines []string
	read := map[string]bool{}
	for index := len(history) - 1; index >= 0 && len(read) < policy.MaxListedTasks; index-- {
		calls := history[index].ToolCalls
		for callIndex := len(calls) - 1; callIndex >= 0 && len(read) < policy.MaxListedTasks; callIndex-- {
			call := calls[callIndex]
			if !call.Background || call.TaskID == "" || read[call.TaskID] {
				continue
			}
			read[call.TaskID] = true
			task, err := orchestrator.taskGet(ctx, ownerID, call.TaskID)
			if err != nil || task.ID != generation.TaskID(call.TaskID) ||
				task.OwnerID != generation.OwnerID(ownerID) || task.SessionID != sessionID {
				continue
			}
			if !backgroundTaskVisible(task, lastAssistantAt) {
				continue
			}
			status := string(task.State)
			if text := UserCanceledText(orchestrator.schema.Agent.UserCanceledTexts(), task,
				func(text string) string { return orchestrator.text(ctx, text) }); text != "" {
				status += ": " + text
			} else if task.State.Terminal() {
				status += " (" + string(task.Failure.Class) + ")"
				if reason := orchestrator.failureReasonText(ctx, task.Failure); reason != "" {
					status += ": " + reason
				} else if task.Failure.SafeDetail != "" {
					status += ": " + task.Failure.SafeDetail
				}
			} else if task.UpstreamQueue != nil {
				status += orchestrator.text(ctx, policy.UpstreamQueuedStatus)
			}
			model := task.Offering.ModelName
			if model == "" {
				model = task.Offering.ModelID
			}
			lines = append(lines, strings.NewReplacer(
				"{task_id}", string(task.ID),
				"{capability}", string(task.Capability),
				"{model}", model,
				"{status}", status,
			).Replace(orchestrator.text(ctx, policy.TaskLineTemplate)))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\n" + strings.ReplaceAll(orchestrator.text(ctx, policy.ContextTemplate), "{tasks}", strings.Join(lines, "\n"))
}
