package chat

import (
	"context"
	"time"
)

// SessionReadState is the narrow port of the per-owner session read state
// (#1174): when the owner last viewed each session and how many items of a
// session happened after that. The read state is session data. Counting reads
// the public Task and execution grant rows but never rewrites them, so the Task
// state machine and its public projection stay as they are.
type SessionReadState interface {
	// MarkSessionViewed sets the owner's last viewed time of the session and
	// reports whether the session exists for that owner.
	MarkSessionViewed(ctx context.Context, ownerID, sessionID string, at time.Time) (bool, error)
	// SessionUnreadCounts returns the unread item count of each listed session
	// in one read; sessions with nothing unread are absent. terminalStates are
	// the Task states the Product Schema declares terminal.
	SessionUnreadCounts(ctx context.Context, ownerID string, sessionIDs, terminalStates []string) (map[string]int, error)
	// UnreadSessionCount is the number of the owner's sessions with something
	// unread, leaving excludeID out when it is not empty.
	UnreadSessionCount(ctx context.Context, ownerID, excludeID string, terminalStates []string) (int, error)
}

// MarkSessionViewed records that the owner opened the session. A missing or
// foreign session reports ErrSessionNotFound. Without a read-state port the
// call only checks ownership, because there is nothing to record.
func (service *Service) MarkSessionViewed(ctx context.Context, ownerID, sessionID string) error {
	if service.readState == nil {
		owned, err := service.repository.OwnsSession(ctx, ownerID, sessionID)
		if err != nil {
			return err
		}
		if !owned {
			return ErrSessionNotFound
		}
		return nil
	}
	found, err := service.readState.MarkSessionViewed(ctx, ownerID, sessionID, service.clock())
	if err != nil {
		return err
	}
	if !found {
		return ErrSessionNotFound
	}
	return nil
}

// fillUnread sets the unread count of each listed session with one read.
func (service *Service) fillUnread(ctx context.Context, ownerID string, sessions []Session) error {
	if service.readState == nil || len(sessions) == 0 {
		return nil
	}
	ids := make([]string, len(sessions))
	for index, session := range sessions {
		ids[index] = session.ID
	}
	counts, err := service.readState.SessionUnreadCounts(ctx, ownerID, ids, service.terminalTaskStates)
	if err != nil {
		return err
	}
	for index := range sessions {
		sessions[index].UnreadTasks = counts[sessions[index].ID]
	}
	return nil
}
