package chat

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

// TurnFinish is the one write that ends a turn and its stream (#1092): the
// turn row's end state, the stream row's end state and the done event that
// closes the stream are stored together or not at all.
type TurnFinish struct {
	SessionID          string
	AssistantMessageID string
	// TurnState and EndReason are what FinishTurn stores; the checkpoint's
	// requests are dropped with it (#382).
	TurnState string
	EndReason string
	At        time.Time
	// StreamStatus and CleanupAt are what FinishStream stores.
	StreamStatus string
	CleanupAt    time.Time
	// Done is the event that closes the stream. It is stored only when the
	// session's stream still belongs to this turn and is not finished yet; a
	// stream that already belongs to the next turn, is finished or is gone
	// keeps its events, and the turn still ends.
	Done Event
}

// FinishTurnStream ends the turn, finishes its stream and appends the done
// event in one transaction under the session's stream lock, then publishes the
// event (#1092). A client that reads done therefore already finds the turn
// ended: nothing it sends next meets the turn as still active. appended says
// whether the done event was stored; it is false for a stream that is not the
// turn's or is already finished.
func (service *Service) FinishTurnStream(
	ctx context.Context,
	sessionID string,
	assistantMessageID string,
	reason TurnEndReason,
	done map[string]any,
) (appended bool, err error) {
	text, ok := service.turnEndReasonText(reason)
	if !ok {
		return false, fmt.Errorf("chat: unknown turn end reason %d", reason)
	}
	turnState, streamStatus := service.turnDone, service.streamDone
	if reason == TurnEndError {
		turnState, streamStatus = service.turnError, service.streamError
	}
	now := service.clock()
	unlock, err := service.lockStreamSession(ctx, sessionID)
	if err != nil {
		return false, err
	}
	defer unlock()
	stored, appended, err := service.repository.FinishTurnStream(ctx, TurnFinish{
		SessionID:          sessionID,
		AssistantMessageID: assistantMessageID,
		TurnState:          turnState,
		EndReason:          text,
		At:                 now,
		StreamStatus:       streamStatus,
		CleanupAt:          now.Add(service.streamCleanupTTL),
		Done:               Event{SessionID: sessionID, Data: done, CreatedAt: now},
	})
	if err != nil {
		return false, err
	}
	if appended {
		service.streamMu.Lock()
		service.publishLocked(stored)
		service.streamMu.Unlock()
	}
	return appended, nil
}

// finishOwnStreamWithDone is the ending's fallback for the stream (#1092),
// used after FinishTurnStream kept failing or found the turn row gone (its
// rollback leaves the stream unfinished). Under the session's stream
// lock, which StartTurn takes too, it finishes the stream and appends the done
// event only while the stream is not finished and still belongs to this turn:
// a next turn cannot take the stream over between the two writes and receive
// this turn's done, and a stream an earlier ending already finished gets no
// second done. A stream that is gone or the next turn's is left as it is.
func (service *Service) finishOwnStreamWithDone(
	ctx context.Context,
	ownerID string,
	sessionID string,
	assistantMessageID string,
	failed bool,
	done map[string]any,
) error {
	status := service.streamDone
	if failed {
		status = service.streamError
	}
	unlock, err := service.lockStreamSession(ctx, sessionID)
	if err != nil {
		return err
	}
	defer unlock()
	now := service.clock()
	// Only the stream row is wanted: no stored event is after MaxInt64.
	stream, _, sessionFound, streamFound, err := service.repository.ReadStream(
		ctx, ownerID, sessionID, math.MaxInt64, now)
	if err != nil {
		return err
	}
	if !sessionFound {
		return ErrSessionNotFound
	}
	if !streamFound || stream.CleanupAt != nil {
		return nil
	}
	// The update matches this turn's stream only; ErrStreamNotFound is a
	// stream the next turn already holds.
	if err := service.repository.FinishStream(
		ctx, sessionID, assistantMessageID, status, now.Add(service.streamCleanupTTL),
	); err != nil {
		if errors.Is(err, ErrStreamNotFound) {
			return nil
		}
		return err
	}
	stored, err := service.repository.AppendEvent(ctx, Event{SessionID: sessionID, Data: done, CreatedAt: now})
	if err != nil {
		return err
	}
	service.streamMu.Lock()
	service.publishLocked(stored)
	service.streamMu.Unlock()
	return nil
}
