package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// sessionViewedSQL is the effective last viewed time of a session row. Rows the
// migration did not touch (written by an older binary) read as unviewed since
// creation, so the fallback never marks tasks older than the session itself.
const sessionViewedSQL = `COALESCE(NULLIF(%[1]s.last_viewed_at, ''), %[1]s.created_at)`

// sessionUnreadSQL counts the owner's unread items of one go_chat_sessions row
// aliased as s (#1174): the public Tasks that reached a terminal state after
// the session was last viewed, plus the execution grants still waiting for a
// decision that were requested after it. The terminal states come from the
// Product Schema task_states; the Task rows are only read, never rewritten.
// Only the grant sources a person decides count: access-key and delivery
// grants have no approval card and are settled by policy, so a pending one is
// never "waiting for the person". A deleted (tombstoned) Task keeps its row
// and state but is gone for the owner, so it never counts. Times compare
// through julianday because RFC3339Nano text trims trailing fractional zeros,
// so its byte order is not time order.
func sessionUnreadSQL(statePlaceholders string) string {
	viewed := fmt.Sprintf(sessionViewedSQL, "s")
	return `(SELECT COUNT(*) FROM generation_tasks AS t
			WHERE t.owner_id = s.owner_id AND t.session_id = s.id
			  AND t.state IN (` + statePlaceholders + `)
			  AND julianday(COALESCE(t.finished_at, t.updated_at)) > julianday(` + viewed + `)
			  AND NOT EXISTS (SELECT 1 FROM generation_task_tombstones AS d WHERE d.task_id = t.id))
		+ (SELECT COUNT(*) FROM execution_grants AS g
			WHERE g.owner_id = s.owner_id AND g.session_id = s.id AND g.status = 'pending'
			  AND g.source IN ('human_browser','agent_human_decision')
			  AND julianday(g.updated_at) > julianday(` + viewed + `))`
}

// unreadSessionBatch bounds the session IDs bound in one unread read, so the
// full (unpaged) session list stays under SQLite's bound-parameter limit.
const unreadSessionBatch = 500

func statePlaceholders(states []string) (string, []any) {
	if len(states) == 0 {
		// An empty IN list is valid SQLite and matches nothing, which keeps a
		// Catalog without terminal states from counting any Task.
		return "", nil
	}
	marks := make([]string, len(states))
	args := make([]any, len(states))
	for index, state := range states {
		marks[index] = "?"
		args[index] = state
	}
	return strings.Join(marks, ","), args
}

// MarkSessionViewed records that the owner opened the session at the given
// time. It touches only last_viewed_at: updated_at, the list order and the
// cursor stay as they were. found is false for a missing or foreign session.
func (r *Repository) MarkSessionViewed(ctx context.Context, ownerID, sessionID string, at time.Time) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET last_viewed_at = ? WHERE id = ? AND owner_id = ?`,
		formatTime(at), sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("mark chat session viewed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SessionUnreadCounts reads the unread item count of each requested session of
// the owner in one statement per batch of unreadSessionBatch IDs (one for a
// list page), so a list never queries tasks per session.
// Sessions with nothing unread are absent from the result.
func (r *Repository) SessionUnreadCounts(ctx context.Context, ownerID string, sessionIDs, terminalStates []string) (map[string]int, error) {
	counts := map[string]int{}
	for start := 0; start < len(sessionIDs); start += unreadSessionBatch {
		end := min(start+unreadSessionBatch, len(sessionIDs))
		if err := r.sessionUnreadCountsBatch(ctx, ownerID, sessionIDs[start:end], terminalStates, counts); err != nil {
			return nil, err
		}
	}
	return counts, nil
}

func (r *Repository) sessionUnreadCountsBatch(ctx context.Context, ownerID string, sessionIDs, terminalStates []string, counts map[string]int) error {
	marks, stateArgs := statePlaceholders(terminalStates)
	idMarks := make([]string, len(sessionIDs))
	args := make([]any, 0, len(stateArgs)+len(sessionIDs)+1)
	args = append(args, stateArgs...)
	args = append(args, ownerID)
	for index, id := range sessionIDs {
		idMarks[index] = "?"
		args = append(args, id)
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, `+sessionUnreadSQL(marks)+`
		FROM go_chat_sessions AS s
		WHERE s.owner_id = ? AND s.id IN (`+strings.Join(idMarks, ",")+`)`, args...)
	if err != nil {
		return fmt.Errorf("count unread chat sessions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return err
		}
		if count > 0 {
			counts[id] = count
		}
	}
	return rows.Err()
}

// UnreadSessionCount is the number of the owner's sessions with something
// unread, ignoring search and paging. A non-empty excludeID leaves that session
// out, so the caller can ask about the sessions other than the one being viewed.
func (r *Repository) UnreadSessionCount(ctx context.Context, ownerID, excludeID string, terminalStates []string) (int, error) {
	marks, stateArgs := statePlaceholders(terminalStates)
	args := append([]any{}, stateArgs...)
	args = append(args, ownerID, excludeID, excludeID)
	var total int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM (
			SELECT s.id, `+sessionUnreadSQL(marks)+` AS unread
			FROM go_chat_sessions AS s
			WHERE s.owner_id = ? AND (? = '' OR s.id <> ?)
		) WHERE unread > 0`, args...).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("count unread chat sessions: %w", err)
	}
	return total, nil
}
