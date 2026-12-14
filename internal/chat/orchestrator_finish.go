package chat

import (
	"context"
	"errors"
	"time"
)

// finishTurnAttempts is how often the ending transaction is tried before the
// ending falls back to separate writes (#1092).
const finishTurnAttempts = 3

// finishTurnRetryDelay is the pause between two attempts; a variable so tests
// do not wait for it.
var finishTurnRetryDelay = 25 * time.Millisecond

// doneEventData is the stream's done event. Only the ending of a turn writes
// it (#1092).
func (orchestrator *Orchestrator) doneEventData() map[string]any {
	return map[string]any{
		orchestrator.schema.Stream.EventFields.Type: orchestrator.schema.Stream.EventTypes.Done,
	}
}

// endTurn ends the turn, its stream and the stream's done event in one
// transaction (#1092): a client that reads done finds the turn ended, so the
// next message, card answer, compaction, branch or deletion is not refused
// as a turn still active, and a crash before the commit leaves a turn whose
// recovery ends it with its one done event.
//
// A failed transaction is tried again (finishTurnAttempts). If it still fails
// the ending falls back to separate writes, the stream first and then, only
// when that stream was this turn's, its done event, then the turn: the stream
// still ends (#665) and the turn is ended or left running for its reclaim, but
// the old window between done and the turn row is open again on this path.
// A turn or session that is gone is nothing to retry: a session that is gone
// returns at once, and a turn row that is gone (the transaction rolled back
// the stream's finish with it) still finishes the turn's own unfinished
// stream with its done event before returning ErrMessageNotFound.
func (orchestrator *Orchestrator) endTurn(
	ctx context.Context,
	command ProcessTurn,
	reason TurnEndReason,
) error {
	ctx = context.WithoutCancel(ctx)
	done := orchestrator.doneEventData()
	var err error
	for attempt := 0; attempt < finishTurnAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(finishTurnRetryDelay)
		}
		_, err = orchestrator.service.FinishTurnStream(
			ctx, command.SessionID, command.AssistantMessageID, reason, done)
		if err == nil || errors.Is(err, ErrSessionNotFound) {
			return err
		}
		if errors.Is(err, ErrMessageNotFound) {
			// The turn row is gone, and the transaction rolled back the
			// stream's finish with it: the turn's own stream still ends with
			// its done event, so no client waits on it (#665).
			return errors.Join(err, orchestrator.service.finishOwnStreamWithDone(
				ctx, command.OwnerID, command.SessionID, command.AssistantMessageID,
				reason == TurnEndError, done))
		}
		orchestrator.logger.Warn("轮次收尾事务失败",
			"session_id", command.SessionID,
			"assistant_message_id", command.AssistantMessageID,
			"attempt", attempt+1,
			"error", err,
		)
	}
	orchestrator.logger.Error("轮次收尾事务重试后仍失败，改为分别写入流与轮次",
		"session_id", command.SessionID,
		"assistant_message_id", command.AssistantMessageID,
		"error", err,
	)
	// Only the turn's own unfinished stream is finished and gets the event,
	// under the stream lock that StartTurn takes too: a next turn cannot take
	// the stream over between the two writes, and a stream finished before
	// (an earlier fallback whose turn write failed) gets no second done.
	streamErr := orchestrator.service.finishOwnStreamWithDone(
		ctx, command.OwnerID, command.SessionID, command.AssistantMessageID,
		reason == TurnEndError, done)
	return errors.Join(streamErr, orchestrator.service.FinishTurnWithReason(
		ctx, command.AssistantMessageID, reason))
}
