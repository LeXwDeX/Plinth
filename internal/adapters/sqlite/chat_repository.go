package sqlite

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

func (r *Repository) ListSessions(
	ctx context.Context,
	ownerID string,
) ([]chat.Session, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.owner_id, s.owner_name, s.title, s.created_at,
		       s.updated_at, COUNT(m.id), s.approval_mode, s.agent_scope, s.title_source,
		       s.brief, s.explicit_model_3d, s.explicit_model_image, s.style_lock_enabled, s.style_lock_text,
		       s.style_lock_references, s.visual_anchors, s.project_id, s.style_lock_source, s.parent_session_id, s.parent_message_id, s.parent_title, s.parent_deleted
		FROM go_chat_sessions AS s
		LEFT JOIN go_chat_messages AS m ON m.session_id = s.id
		WHERE s.owner_id = ?
		GROUP BY s.id
		ORDER BY rtrim(s.updated_at, 'Z') DESC, s.id DESC`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat sessions: %w", err)
	}
	defer rows.Close()
	var result []chat.Session
	for rows.Next() {
		session, err := scanChatSession(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, session)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := r.fillSessionCredits(ctx, ownerID, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Repository) ListSessionsPage(
	ctx context.Context,
	ownerID string,
	query chat.SessionListQuery,
) (chat.SessionPage, error) {
	pattern := "%" + escapeLike(strings.TrimSpace(query.Search)) + "%"
	// Count and page read in one explicit read transaction: the total repeats the owner and search
	// filter without the cursor, so an empty page after the cursor still reports the full list.
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return chat.SessionPage{}, fmt.Errorf("begin chat session page: %w", err)
	}
	defer tx.Rollback()
	var total int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM go_chat_sessions AS c
		WHERE c.owner_id = ? AND c.title LIKE ? ESCAPE '\' COLLATE NOCASE`,
		ownerID, pattern,
	).Scan(&total); err != nil {
		return chat.SessionPage{}, fmt.Errorf("count chat sessions: %w", err)
	}
	args := []any{ownerID, pattern}
	where := `s.owner_id = ? AND s.title LIKE ? ESCAPE '\' COLLATE NOCASE`
	if query.Cursor != "" {
		updatedAt, sessionID, err := decodeChatSessionCursor(query.Cursor)
		if err != nil {
			return chat.SessionPage{}, fmt.Errorf("%w: %v", chat.ErrInvalidSessionPage, err)
		}
		where += ` AND (rtrim(s.updated_at, 'Z') < rtrim(?, 'Z') OR (rtrim(s.updated_at, 'Z') = rtrim(?, 'Z') AND s.id < ?))`
		args = append(args, updatedAt, updatedAt, sessionID)
	}
	args = append(args, query.Limit+1)
	rows, err := tx.QueryContext(ctx, `
		SELECT s.id, s.owner_id, s.owner_name, s.title, s.created_at,
		       s.updated_at, COUNT(m.id), s.approval_mode, s.agent_scope, s.title_source,
		       s.brief, s.explicit_model_3d, s.explicit_model_image, s.style_lock_enabled, s.style_lock_text,
		       s.style_lock_references, s.visual_anchors, s.project_id, s.style_lock_source, s.parent_session_id, s.parent_message_id, s.parent_title, s.parent_deleted
		FROM go_chat_sessions AS s
		LEFT JOIN go_chat_messages AS m ON m.session_id = s.id
		WHERE `+where+`
		GROUP BY s.id
		ORDER BY rtrim(s.updated_at, 'Z') DESC, s.id DESC LIMIT ?`, args...)
	if err != nil {
		return chat.SessionPage{}, fmt.Errorf("page chat sessions: %w", err)
	}
	defer rows.Close()
	page := chat.SessionPage{Sessions: []chat.Session{}, Total: total}
	for rows.Next() {
		session, err := scanChatSession(rows)
		if err != nil {
			return chat.SessionPage{}, err
		}
		page.Sessions = append(page.Sessions, session)
	}
	if err := rows.Err(); err != nil {
		return chat.SessionPage{}, err
	}
	if len(page.Sessions) > query.Limit {
		page.Sessions = page.Sessions[:query.Limit]
		last := page.Sessions[len(page.Sessions)-1]
		page.NextCursor = encodeChatSessionCursor(last.UpdatedAt, last.ID)
	}
	if err := rows.Close(); err != nil {
		return chat.SessionPage{}, err
	}
	if err := tx.Commit(); err != nil {
		return chat.SessionPage{}, fmt.Errorf("commit chat session page: %w", err)
	}
	// Credits use their own statement after the transaction; no read transaction is left open.
	if err := r.fillSessionCredits(ctx, ownerID, page.Sessions); err != nil {
		return chat.SessionPage{}, err
	}
	return page, nil
}

func encodeChatSessionCursor(updatedAt time.Time, sessionID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(formatTime(updatedAt) + "\x00" + sessionID))
}

func decodeChatSessionCursor(cursor string) (string, string, error) {
	if len(cursor) > 1024 {
		return "", "", errors.New("chat session cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", err
	}
	parts := strings.SplitN(string(raw), "\x00", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", "", errors.New("invalid chat session cursor")
	}
	if _, err := parseTime(parts[0]); err != nil {
		return "", "", err
	}
	return parts[0], parts[1], nil
}

func (r *Repository) CreateSession(
	ctx context.Context,
	session chat.Session,
) (chat.Session, error) {
	if err := insertChatSession(ctx, r.db, session); err != nil {
		return chat.Session{}, err
	}
	return session, nil
}

// insertChatSession is the one INSERT of a chat session, run on the pool or on
// the connection of a transaction that stores something else with it.
func insertChatSession(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, session chat.Session) error {
	// A project's production defaults seed an empty session brief at creation
	// (#240), in the same INSERT so a new session never exists without it.
	storedBrief, err := chat.EncodeProductionBrief(session.Brief)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, `
		INSERT INTO go_chat_sessions (
			id, owner_id, owner_name, title, created_at, updated_at, approval_mode, agent_scope, title_source,
			parent_session_id, parent_message_id, parent_title, parent_deleted, project_id, style_lock_source, brief
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID,
		session.OwnerID,
		session.OwnerName,
		session.Title,
		formatTime(session.CreatedAt),
		formatTime(session.UpdatedAt),
		sessionApprovalModeOrManual(session.ApprovalMode),
		sessionAgentScopeOrAuto(session.AgentScope),
		sessionTitleSourceOrUser(session.TitleSource),
		session.ParentSessionID,
		session.ParentMessageID,
		session.ParentTitle,
		session.ParentDeleted,
		session.ProjectID,
		sessionStyleLockSourceOrProject(session.StyleLockSource),
		storedBrief,
	)
	if err != nil {
		return fmt.Errorf("create chat session: %w", err)
	}
	return nil
}

// RenameSession keeps updated_at: only new messages move a session in the
// (updated_at, id) ordering, so a rename never reorders or re-pages the list.
func (r *Repository) RenameSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
	title string,
	_ time.Time,
) (chat.Session, bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions
		SET title = ?, title_source = 'user'
		WHERE id = ? AND owner_id = ?`,
		title,
		sessionID,
		ownerID,
	)
	if err != nil {
		return chat.Session{}, false, fmt.Errorf("rename chat session: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return chat.Session{}, false, err
	}
	if affected == 0 {
		return chat.Session{}, false, nil
	}
	session, err := r.getChatSession(ctx, ownerID, sessionID)
	return session, true, err
}

// ApplyAutoTitle writes the automatic title only while the session's title is
// still pending. The condition is part of the UPDATE, so a rename that lands
// while the title is being generated always wins. It leaves updated_at alone:
// a summary is not new activity and must not reorder the session list.
func (r *Repository) ApplyAutoTitle(
	ctx context.Context,
	ownerID string,
	sessionID string,
	title string,
) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions
		SET title = ?, title_source = ?
		WHERE id = ? AND owner_id = ? AND title_source = ?`,
		title, chat.TitleSourceAuto, sessionID, ownerID, chat.TitleSourcePending,
	)
	if err != nil {
		return false, fmt.Errorf("apply auto title: %w", err)
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

func sessionTitleSourceOrUser(source string) string {
	if source == "" {
		return chat.TitleSourceUser
	}
	return source
}

// SessionNotes reads the settings summary of the owner's own session.
func (r *Repository) SessionNotes(ctx context.Context, ownerID, sessionID string) (string, bool, error) {
	var notes string
	err := r.db.QueryRowContext(ctx, `
		SELECT notes FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&notes)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read chat session notes: %w", err)
	}
	return notes, true, nil
}

// SetSessionNotes replaces the settings summary of the owner's own session. It
// keeps updated_at so editing the summary does not reorder the history list.
func (r *Repository) SetSessionNotes(ctx context.Context, ownerID, sessionID, notes string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET notes = ? WHERE id = ? AND owner_id = ?`,
		notes, sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("set chat session notes: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// StyleLock reads the session-level style lock of the owner's session.
func (r *Repository) StyleLock(ctx context.Context, ownerID, sessionID string) (chat.StyleLock, bool, error) {
	var enabled int
	var text, rawReferences, source string
	err := r.db.QueryRowContext(ctx, `
		SELECT style_lock_enabled, style_lock_text, style_lock_references, style_lock_source
		FROM go_chat_sessions WHERE id = ? AND owner_id = ?`, sessionID, ownerID).
		Scan(&enabled, &text, &rawReferences, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.StyleLock{}, false, nil
	}
	if err != nil {
		return chat.StyleLock{}, false, fmt.Errorf("read chat session style lock: %w", err)
	}
	return chat.StyleLock{Enabled: enabled != 0, Text: text, References: chat.DecodeStyleLockReferences(rawReferences), Source: source}, true, nil
}

// SetStyleLock replaces the session-level style lock in one transaction. It
// keeps updated_at unchanged so editing the setting does not reorder history.
func (r *Repository) SetStyleLock(ctx context.Context, ownerID, sessionID string, lock chat.StyleLock) (bool, error) {
	rawReferences, err := chat.EncodeStyleLockReferences(lock.References)
	if err != nil {
		return false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin set chat session style lock: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE go_chat_sessions
		SET style_lock_enabled = ?, style_lock_text = ?, style_lock_references = ?,
		    style_lock_source = COALESCE(NULLIF(?, ''), style_lock_source)
		WHERE id = ? AND owner_id = ?`, lock.Enabled, lock.Text, rawReferences, lock.Source, sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("set chat session style lock: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, nil
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit chat session style lock: %w", err)
	}
	return true, nil
}

// SetSessionProject assigns (or clears, with an empty project) the owner's
// project on a session (#240). It keeps updated_at so changing the project
// does not reorder history.
func (r *Repository) SetSessionProject(ctx context.Context, ownerID, sessionID, projectID string) (chat.Session, bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET project_id = ?
		WHERE id = ? AND owner_id = ?`, projectID, sessionID, ownerID)
	if err != nil {
		return chat.Session{}, false, fmt.Errorf("set chat session project: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return chat.Session{}, false, err
	}
	if affected == 0 {
		return chat.Session{}, false, nil
	}
	session, err := r.getChatSession(ctx, ownerID, sessionID)
	if err != nil {
		return chat.Session{}, false, err
	}
	return session, true, nil
}

// SessionProject reads the project the owner's session belongs to (#240).
// found is false for a missing or foreign session; an unassigned session
// reports found true with an empty project.
func (r *Repository) SessionProject(ctx context.Context, ownerID, sessionID string) (string, bool, error) {
	var projectID string
	err := r.db.QueryRowContext(ctx, `
		SELECT project_id FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read chat session project: %w", err)
	}
	return projectID, true, nil
}

// VisualAnchors reads the session-level visual anchors of the owner's session
// (#250).
func (r *Repository) VisualAnchors(ctx context.Context, ownerID, sessionID string) ([]chat.VisualAnchor, bool, error) {
	var stored string
	err := r.db.QueryRowContext(ctx, `
		SELECT visual_anchors FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read chat session visual anchors: %w", err)
	}
	return chat.DecodeVisualAnchors(stored), true, nil
}

// SetVisualAnchors replaces the session-level visual anchors in one
// transaction. It keeps updated_at unchanged so editing an anchor does not
// reorder history.
func (r *Repository) SetVisualAnchors(ctx context.Context, ownerID, sessionID string, anchors []chat.VisualAnchor) (bool, error) {
	encoded, err := chat.EncodeVisualAnchors(anchors)
	if err != nil {
		return false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin set chat session visual anchors: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE go_chat_sessions
		SET visual_anchors = ?
		WHERE id = ? AND owner_id = ?`, encoded, sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("set chat session visual anchors: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, nil
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit chat session visual anchors: %w", err)
	}
	return true, nil
}

// VisionExclusions reads the pictures the owner's session remembers as refused
// by the upstream (#522), oldest first.
func (r *Repository) VisionExclusions(ctx context.Context, ownerID, sessionID string) ([]string, bool, error) {
	var stored string
	err := r.db.QueryRowContext(ctx, `
		SELECT vision_excluded FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read chat session vision exclusions: %w", err)
	}
	return chat.DecodeVisionExclusions(stored), true, nil
}

// UpdateVisionExclusions replaces the session's remembered refused pictures
// with what change returns for the stored ones, in one transaction so two
// refusals of one session cannot drop each other. It keeps updated_at
// unchanged, like the other session-level settings.
func (r *Repository) UpdateVisionExclusions(
	ctx context.Context,
	ownerID, sessionID string,
	change func([]string) []string,
) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin update chat session vision exclusions: %w", err)
	}
	defer tx.Rollback()
	var stored string
	err = tx.QueryRowContext(ctx, `
		SELECT vision_excluded FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read chat session vision exclusions: %w", err)
	}
	encoded, err := chat.EncodeVisionExclusions(change(chat.DecodeVisionExclusions(stored)))
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE go_chat_sessions
		SET vision_excluded = ?
		WHERE id = ? AND owner_id = ?`, encoded, sessionID, ownerID); err != nil {
		return false, fmt.Errorf("update chat session vision exclusions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit chat session vision exclusions: %w", err)
	}
	return true, nil
}

// SessionBrief reads the production brief of the owner's own session (#103).
func (r *Repository) SessionBrief(ctx context.Context, ownerID, sessionID string) (chat.ProductionBrief, bool, error) {
	var stored string
	err := r.db.QueryRowContext(ctx, `
		SELECT brief FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.ProductionBrief{}, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read chat session brief: %w", err)
	}
	return chat.DecodeProductionBrief(stored), true, nil
}

// ReplaceSessionBrief writes the production brief of the owner's own session
// only while the stored value is still expected. A concurrent writer makes the
// second call report conflict instead of silently overwriting (#103 review
// C5). It keeps updated_at so editing the brief does not reorder the history
// list.
func (r *Repository) ReplaceSessionBrief(
	ctx context.Context,
	ownerID, sessionID string,
	expected, next chat.ProductionBrief,
) (found bool, conflict bool, err error) {
	before, err := chat.EncodeProductionBrief(expected)
	if err != nil {
		return false, false, err
	}
	stored, err := chat.EncodeProductionBrief(next)
	if err != nil {
		return false, false, err
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET brief = ? WHERE id = ? AND owner_id = ? AND brief = ?`,
		stored, sessionID, ownerID, before)
	if err != nil {
		return false, false, fmt.Errorf("replace chat session brief: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, false, err
	}
	if affected > 0 {
		return true, false, nil
	}
	var exists int
	err = r.db.QueryRowContext(ctx, `
		SELECT 1 FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("check chat session brief: %w", err)
	}
	return true, true, nil
}

// SessionExplicitModel3D reads the explicitly picked 3D model of the owner's
// own session (#103). An empty value means no explicit pick.
func (r *Repository) SessionExplicitModel3D(ctx context.Context, ownerID, sessionID string) (string, bool, error) {
	var model string
	err := r.db.QueryRowContext(ctx, `
		SELECT explicit_model_3d FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&model)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read chat session explicit 3d model: %w", err)
	}
	return model, true, nil
}

// SetSessionExplicitModel3D replaces (or, for an empty model, clears) the 3D
// model the person explicitly picked in the session. It keeps updated_at so
// picking does not reorder the history list.
func (r *Repository) SetSessionExplicitModel3D(ctx context.Context, ownerID, sessionID, model string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET explicit_model_3d = ? WHERE id = ? AND owner_id = ?`,
		model, sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("set chat session explicit 3d model: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SessionExplicitModelImage reads the explicitly picked 2D model of the
// owner's own session (#239). An empty value means no explicit pick.
func (r *Repository) SessionExplicitModelImage(ctx context.Context, ownerID, sessionID string) (string, bool, error) {
	var model string
	err := r.db.QueryRowContext(ctx, `
		SELECT explicit_model_image FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&model)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read chat session explicit image model: %w", err)
	}
	return model, true, nil
}

// SetSessionExplicitModelImage replaces (or, for an empty model, clears) the 2D
// model the person explicitly picked in the session. It keeps updated_at so
// picking does not reorder the history list.
func (r *Repository) SetSessionExplicitModelImage(ctx context.Context, ownerID, sessionID, model string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET explicit_model_image = ? WHERE id = ? AND owner_id = ?`,
		model, sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("set chat session explicit image model: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SessionPick reads the candidate the owner picked for the session. A zero
// Attachment means no pick; found is false for a missing or foreign session.
func (r *Repository) SessionPick(ctx context.Context, ownerID, sessionID string) (chat.Attachment, bool, error) {
	var raw string
	err := r.db.QueryRowContext(ctx, `
		SELECT picked FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Attachment{}, false, nil
	}
	if err != nil {
		return chat.Attachment{}, false, fmt.Errorf("read chat session pick: %w", err)
	}
	if raw == "" {
		return chat.Attachment{}, true, nil
	}
	var pick chat.Attachment
	if err := json.Unmarshal([]byte(raw), &pick); err != nil {
		// A pick that cannot be read is no pick; it never fails the session.
		return chat.Attachment{}, true, nil
	}
	return pick, true, nil
}

// SetSessionPick replaces (or, for a zero Attachment, clears) the session's
// pick. It keeps updated_at so picking does not reorder the history list.
func (r *Repository) SetSessionPick(ctx context.Context, ownerID, sessionID string, pick chat.Attachment) (bool, error) {
	raw := ""
	if pick.Kind != "" {
		encoded, err := json.Marshal(chat.Attachment{
			Kind: pick.Kind, Role: pick.Role, AssetID: pick.AssetID,
			TaskID: pick.TaskID, CaptureID: pick.CaptureID,
		})
		if err != nil {
			return false, fmt.Errorf("encode chat session pick: %w", err)
		}
		raw = string(encoded)
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET picked = ? WHERE id = ? AND owner_id = ?`,
		raw, sessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("set chat session pick: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func sessionApprovalModeOrManual(mode string) string {
	switch mode {
	case "auto", "budget":
		return mode
	}
	return "manual"
}

// sessionAgentScopeOrAuto stores an empty scope as the migration default.
// The Service has already checked a requested scope against the Schema.
func sessionAgentScopeOrAuto(scope string) string {
	if scope == "" {
		return "auto"
	}
	return scope
}

// sessionStyleLockSourceOrProject stores an empty source as the migration
// default: a new session inherits its project unless the person overrides it.
func sessionStyleLockSourceOrProject(source string) string {
	switch source {
	case chat.StyleLockSourceSession, chat.StyleLockSourceOff:
		return source
	}
	return chat.StyleLockSourceProject
}

// SessionAgentScope reads the Agent scope of the owner's session. found is
// false for a missing or foreign session.
func (r *Repository) SessionAgentScope(ctx context.Context, ownerID, sessionID string) (string, bool, error) {
	var scope string
	err := r.db.QueryRowContext(ctx, `
		SELECT agent_scope FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID, ownerID).Scan(&scope)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read chat session agent scope: %w", err)
	}
	return scope, true, nil
}

// SetSessionAgentScope updates only the owner's own session. Like the approval
// mode it keeps updated_at, so a scope switch does not reorder the history.
func (r *Repository) SetSessionAgentScope(
	ctx context.Context,
	ownerID string,
	sessionID string,
	scope string,
) (chat.Session, bool, error) {
	if scope == "" {
		return chat.Session{}, false, chat.ErrInvalidAgentScope
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET agent_scope = ?
		WHERE id = ? AND owner_id = ?`, scope, sessionID, ownerID)
	if err != nil {
		return chat.Session{}, false, fmt.Errorf("set chat session agent scope: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return chat.Session{}, false, err
	}
	if affected == 0 {
		return chat.Session{}, false, nil
	}
	session, err := r.getChatSession(ctx, ownerID, sessionID)
	if err != nil {
		return chat.Session{}, false, err
	}
	return r.sessionWithCredits(ctx, session)
}

// SetSessionApprovalMode updates only the owner's own session. It keeps
// updated_at so a mode switch does not reorder the history list.
func (r *Repository) SetSessionApprovalMode(
	ctx context.Context,
	ownerID string,
	sessionID string,
	mode string,
) (chat.Session, bool, error) {
	if mode != "auto" && mode != "manual" && mode != "budget" {
		return chat.Session{}, false, chat.ErrInvalidApprovalMode
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_sessions SET approval_mode = ?
		WHERE id = ? AND owner_id = ?`, mode, sessionID, ownerID)
	if err != nil {
		return chat.Session{}, false, fmt.Errorf("set chat session approval mode: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return chat.Session{}, false, err
	}
	if affected == 0 {
		return chat.Session{}, false, nil
	}
	session, err := r.getChatSession(ctx, ownerID, sessionID)
	if err != nil {
		return chat.Session{}, false, err
	}
	return r.sessionWithCredits(ctx, session)
}

func (r *Repository) sessionWithCredits(ctx context.Context, session chat.Session) (chat.Session, bool, error) {
	list := []chat.Session{session}
	if err := r.fillSessionCredits(ctx, session.OwnerID, list); err != nil {
		return chat.Session{}, false, err
	}
	return list[0], true, nil
}

// fillSessionCredits sets EstimatedCredits for each session to the sum of the
// estimated credits of the tasks the session accepted. The estimate is computed
// from the frozen Offering and input stored with each task, so a later catalog
// price change never rewrites history. It is owner-scoped.
//
// Only tasks that were or may still be charged count (#324), by the rule the
// usage statistics share (taskMayBeChargedSQL, #327).
func (r *Repository) fillSessionCredits(ctx context.Context, ownerID string, sessions []chat.Session) error {
	if len(sessions) == 0 {
		return nil
	}
	index := make(map[string][]int, len(sessions))
	args := []any{ownerID}
	placeholders := make([]string, 0, len(sessions))
	for position, session := range sessions {
		index[session.ID] = append(index[session.ID], position)
		placeholders = append(placeholders, "?")
		args = append(args, session.ID)
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT task.session_id, task.offering_json, task.input_json, task.native_quote_json FROM generation_tasks AS task
		WHERE task.owner_id = ? AND task.session_id IN (`+strings.Join(placeholders, ",")+`)
			AND `+taskMayBeChargedSQL("task"), args...)
	if err != nil {
		return fmt.Errorf("sum chat session credits: %w", err)
	}
	defer rows.Close()
	accumulators := map[string]*schema.PriceAccumulator{}
	for rows.Next() {
		var quoteJSON sql.NullString
		var sessionID, offeringJSON, inputJSON string
		if err := rows.Scan(&sessionID, &offeringJSON, &inputJSON, &quoteJSON); err != nil {
			return err
		}
		var offering generation.Offering
		if err := json.Unmarshal([]byte(offeringJSON), &offering); err != nil {
			return err
		}
		var q *schema.NativeQuote
		if quoteJSON.Valid {
			if err := json.Unmarshal([]byte(quoteJSON.String), &q); err != nil {
				return err
			}
			if err := q.Validate(); err != nil {
				return err
			}
		} else if offering.NativePricing != nil {
			return fmt.Errorf("native session task quote missing")
		}
		credits := 0
		if q == nil {
			credits = offering.EstimateTotalCredits(json.RawMessage(inputJSON))
		}
		a := accumulators[sessionID]
		if a == nil {
			a = &schema.PriceAccumulator{}
			accumulators[sessionID] = a
		}
		if err := a.Add(credits, q); err != nil {
			return err
		}

	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, a := range accumulators {
		totals, e := a.Totals()
		if e != nil {
			return e
		}
		for _, position := range index[id] {
			sessions[position].EstimatedCredits = a.Legacy
			sessions[position].PriceTotals = totals
		}
	}
	return nil
}

// The bulk rows of a session are deleted in batches of this many rows per
// transaction (#384). A message goes with its turn, whose checkpoint holds the
// whole model request and is the largest row of the database, so messages go
// in small batches; events are tiny.
const (
	sessionDeleteMessageBatchRows = 25
	sessionDeleteEventBatchRows   = 500
)

// drainSessionBulkRows deletes the stream replay and the messages (with their
// turns) of a session in short transactions of their own. The repository keeps
// one connection, so any open transaction makes every other read wait for it;
// one transaction over a large session held everyone for its whole length
// (4.6 to 7.6 seconds in the log of #384, readiness checks included). Each
// batch commits and frees the connection before the next begins. The session
// row and everything else go in DeleteSession's final transaction, which is
// small by then. A deletion that stops half way leaves a valid, shorter
// session, never an orphan, and running it again finishes the job.
func (r *Repository) drainSessionBulkRows(ctx context.Context, sessionID string) error {
	for _, bulk := range []struct {
		label string
		query string
		rows  int
	}{
		{"events", `DELETE FROM go_chat_events WHERE rowid IN (
			SELECT rowid FROM go_chat_events WHERE session_id = ? LIMIT ?)`, sessionDeleteEventBatchRows},
		{"messages", `DELETE FROM go_chat_messages WHERE rowid IN (
			SELECT rowid FROM go_chat_messages WHERE session_id = ? LIMIT ?)`, sessionDeleteMessageBatchRows},
	} {
		limit := bulk.rows
		if r.deleteBatchRows > 0 {
			limit = r.deleteBatchRows
		}
		for {
			result, err := r.db.ExecContext(ctx, bulk.query, sessionID, limit)
			if err != nil {
				return fmt.Errorf("delete chat session %s: %w", bulk.label, err)
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("chat session %s deletion rows: %w", bulk.label, err)
			}
			if affected == 0 {
				break
			}
			if r.afterDeleteBatch != nil {
				r.afterDeleteBatch()
			}
			if affected < int64(limit) {
				break
			}
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("delete chat session %s: %w", bulk.label, err)
			}
		}
	}
	return nil
}

// sessionSkillRunInFlight finds a step of the session's SkillRuns that has work
// in flight: a grant waiting for its decision or being claimed, a bound grant
// whose Task has not reached a terminal state, or a Task bound on the step that
// has not reached one. An approved grant is at rest: it has no Task and no
// transition of its own, and the turn that would submit it is the turn a
// deletion stops. It is skillrun.Step.InFlight as one query (a test holds the
// two together), and it reads the Task and the grant, the only authorities for
// their states, without writing either.
const sessionSkillRunInFlight = `
	SELECT 1
	FROM skill_runs sr
	JOIN skill_run_steps ss ON ss.run_id = sr.id
	LEFT JOIN generation_tasks t ON t.id = ss.task_id
	LEFT JOIN execution_grants g ON g.request_id = ss.grant_request_id
	LEFT JOIN generation_tasks gt ON gt.id = g.task_id
	WHERE sr.owner_id = ? AND sr.session_id = ?
	  AND ((ss.phase = ? AND g.status IN (?, ?))
	    OR (ss.phase = ? AND g.status = ? AND COALESCE(gt.state, '') NOT IN (?, ?, ?))
	    OR (ss.phase = ? AND COALESCE(t.state, '') NOT IN (?, ?, ?)))
	LIMIT 1`

// sessionSkillRunInFlightAt answers sessionSkillRunInFlight on the database or
// on one of its open transactions. The deletion checks it again inside its
// final transaction: a submission accepted after the preflight (a detached
// approval, not the turn the deletion stopped) must not lose the SkillRun it
// has just advanced.
func sessionSkillRunInFlightAt(ctx context.Context, db queryer, ownerID, sessionID string) (bool, error) {
	var found int
	err := db.QueryRowContext(ctx, sessionSkillRunInFlight, ownerID, sessionID,
		string(skillrun.GrantPending),
		string(executiongrant.Pending), string(executiongrant.Claimed),
		string(skillrun.GrantPending), string(executiongrant.Bound),
		string(schema.TaskSucceeded), string(schema.TaskFailed), string(schema.TaskCanceled),
		string(skillrun.TaskBound),
		string(schema.TaskSucceeded), string(schema.TaskFailed), string(schema.TaskCanceled),
	).Scan(&found)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("check chat session skill runs: %w", err)
	}
}

// PreflightSessionDeletion reports ErrSessionDeletionBlocked for a session
// whose SkillRun has work in flight, so that the deletion is refused before
// anything is stopped or deleted (#384). Resting SkillRuns do not block: they
// go with the session. The bulk rows are deleted by transactions of their own;
// running them first would lose the conversation of a session that then stays.
func (r *Repository) PreflightSessionDeletion(ctx context.Context, ownerID, sessionID string) error {
	inFlight, err := sessionSkillRunInFlightAt(ctx, r.db, ownerID, sessionID)
	switch {
	case err != nil:
		return err
	case inFlight:
		return fmt.Errorf("%w: a skill run has work in flight", chat.ErrSessionDeletionBlocked)
	default:
		return nil
	}
}

func (r *Repository) DeleteSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (bool, error) {
	owned, err := r.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return false, err
	}
	// A session that is not the owner's (or is gone) has no bulk rows to drain
	// and nothing to refuse; the final transaction still clears the
	// session-scoped rows the owner may have left under that ID, as it always
	// did.
	if owned {
		if err := r.PreflightSessionDeletion(ctx, ownerID, sessionID); err != nil {
			return false, err
		}
		if err := r.drainSessionBulkRows(ctx, sessionID); err != nil {
			return false, err
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin chat session deletion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Check again with the rows: the preflight ran before the turn was
	// stopped, and a detached submission can advance a step to a running Task
	// in between. The refusal rolls the transaction back, and the session and
	// its SkillRun stay.
	if inFlight, err := sessionSkillRunInFlightAt(ctx, tx, ownerID, sessionID); err != nil {
		return false, err
	} else if inFlight {
		return false, fmt.Errorf("%w: a skill run has work in flight", chat.ErrSessionDeletionBlocked)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM go_canvas_projects WHERE owner_id = ? AND session_id = ?`,
		ownerID, sessionID,
	); err != nil {
		return false, fmt.Errorf("delete chat session canvas: %w", err)
	}
	deleted, err := deleteSessionAndDependents(ctx, tx, ownerID, sessionID)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit chat session deletion: %w", err)
	}
	return deleted, nil
}

// sessionDependentDeletes clears the session-scoped tables that carry no
// foreign key to go_chat_sessions (tables with ON DELETE CASCADE clear
// themselves) and the SkillRun ledger, whose RESTRICT foreign key would
// otherwise refuse the session. Every path that deletes a chat session runs these in the same
// transaction so no deletion path leaves orphans behind (#334); a new
// session-scoped table without a cascading foreign key belongs here.
var sessionDependentDeletes = []struct {
	label string
	query string
}{
	// The SkillRun ledger has a RESTRICT foreign key to the session, so it does
	// not clear itself: a session whose runs are all at rest takes them with it
	// (the preflight refuses one with work in flight), steps before runs. A
	// step only points at its Task and assets; deleting it rewrites neither.
	{"skill run steps", `DELETE FROM skill_run_steps WHERE run_id IN (
		SELECT id FROM skill_runs WHERE owner_id = ? AND session_id = ?)`},
	{"skill runs", `DELETE FROM skill_runs WHERE owner_id = ? AND session_id = ?`},
	{"agent state", `DELETE FROM go_agent_state WHERE owner_id = ? AND scope = ?`},
	{"choices", `DELETE FROM chat_choices WHERE owner_id = ? AND session_id = ?`},
	{"preferences", `DELETE FROM chat_session_preferences WHERE owner_id = ? AND session_id = ?`},
	{"compactions", `DELETE FROM chat_context_compactions WHERE owner_id = ? AND session_id = ?`},
}

// deleteSessionAndDependents deletes one owner's chat session together with
// its session-scoped data inside the caller's transaction and reports whether
// the session row existed.
func deleteSessionAndDependents(
	ctx context.Context,
	tx *sql.Tx,
	ownerID string,
	sessionID string,
) (bool, error) {
	for _, dependent := range sessionDependentDeletes {
		if _, err := tx.ExecContext(ctx, dependent.query, ownerID, sessionID); err != nil {
			return false, fmt.Errorf("delete chat session %s: %w", dependent.label, err)
		}
	}
	// Immutable 3D evidence (scene, capture, render manifest) is deleted in
	// the same transaction behind the session_evidence_deletions control row
	// (#186). Without this an owner could never delete a session that has a
	// scene or a capture, and every copied branch would be undeletable.
	if err := deleteSessionEvidence(ctx, tx, ownerID, sessionID); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID,
		ownerID,
	)
	if err != nil {
		return false, fmt.Errorf("delete chat session: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("chat session deletion rows: %w", err)
	}
	if affected > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE go_chat_sessions SET parent_deleted = 1 WHERE owner_id = ? AND parent_session_id = ?`, ownerID, sessionID); err != nil {
			return false, fmt.Errorf("mark chat branch parent deleted: %w", err)
		}
	}
	// The control row is transaction-local: it exists only while evidence of
	// this session is being deleted, so a later UNDO or a bug cannot delete
	// evidence outside a session deletion.
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_evidence_deletions WHERE session_id = ? AND owner_id = ?`, sessionID, ownerID); err != nil {
		return false, fmt.Errorf("clear chat session evidence deletion: %w", err)
	}
	return affected > 0, nil
}

// deleteSessionEvidence removes the immutable evidence rows that reference a
// session with ON DELETE RESTRICT. session_evidence_deletions is inserted
// first so the immutable-delete triggers allow exactly these rows, then
// removed by the caller's transaction. defer_foreign_keys resolves the
// scene_representations self-reference in one batch (all rows are gone at
// commit).
func deleteSessionEvidence(ctx context.Context, tx *sql.Tx, ownerID, sessionID string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO session_evidence_deletions (session_id, owner_id, created_at)
		VALUES (?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET owner_id = excluded.owner_id, created_at = excluded.created_at`,
		sessionID, ownerID, formatTime(time.Now().UTC()),
	); err != nil {
		return fmt.Errorf("record chat session evidence deletion: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return fmt.Errorf("defer chat session evidence foreign keys: %w", err)
	}
	statements := []struct {
		label string
		query string
	}{
		{"scene representations", `DELETE FROM scene_representations WHERE object_id IN (
			SELECT id FROM scene_objects WHERE owner_id = ? AND session_id = ?)`},
		{"scene objects", `DELETE FROM scene_objects WHERE owner_id = ? AND session_id = ?`},
		{"scene revision", `DELETE FROM scene_revisions WHERE owner_id = ? AND session_id = ?`},
		{"model captures", `DELETE FROM model_captures WHERE owner_id = ? AND session_id = ?`},
		{"render manifests", `DELETE FROM render_manifests WHERE owner_id = ? AND session_id = ?`},
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.query, ownerID, sessionID); err != nil {
			return fmt.Errorf("delete chat session %s: %w", statement.label, err)
		}
	}
	return nil
}

func (r *Repository) OwnsSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (bool, error) {
	var found int
	err := r.db.QueryRowContext(ctx, `
		SELECT 1 FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID,
		ownerID,
	).Scan(&found)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("own chat session: %w", err)
	}
}

func (r *Repository) ListMessages(
	ctx context.Context,
	ownerID string,
	sessionID string,
) ([]chat.Message, error) {
	owned, err := r.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, chat.ErrSessionNotFound
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, session_id, role, content, image_urls, tool_calls, attachments, multiview, server_generated, created_at
		FROM go_chat_messages
		WHERE session_id = ?
		ORDER BY created_at ASC, rowid ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	defer rows.Close()
	var result []chat.Message
	for rows.Next() {
		message, err := scanChatMessage(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, message)
	}
	return messagesInTimeOrder(result), rows.Err()
}

// ListMessagesPage reads the newest query.Limit messages before query.Before
// in the ListMessages order (created_at, then rowid) and returns them oldest
// first. The cursor names the oldest message of the page by that same key, so
// a later page continues exactly where this one stopped even when newer
// messages arrive in between.
func (r *Repository) ListMessagesPage(
	ctx context.Context,
	ownerID string,
	sessionID string,
	query chat.MessageListQuery,
) (chat.MessagePage, error) {
	owned, err := r.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return chat.MessagePage{}, err
	}
	if !owned {
		return chat.MessagePage{}, chat.ErrSessionNotFound
	}
	args := []any{sessionID}
	where := `session_id = ?`
	if query.Before != "" {
		createdAt, rowID, err := decodeChatMessageCursor(query.Before)
		if err != nil {
			return chat.MessagePage{}, fmt.Errorf("%w: %v", chat.ErrInvalidMessagePage, err)
		}
		where += ` AND (rtrim(created_at, 'Z') < rtrim(?, 'Z') OR (rtrim(created_at, 'Z') = rtrim(?, 'Z') AND rowid < ?))`
		args = append(args, createdAt, createdAt, rowID)
	}
	args = append(args, query.Limit+1)
	rows, err := r.db.QueryContext(ctx, messagePageQuery(where), args...)
	if err != nil {
		return chat.MessagePage{}, fmt.Errorf("page chat messages: %w", err)
	}
	defer rows.Close()
	messages := []chat.Message{}
	rowIDs := []int64{}
	for rows.Next() {
		var rowID int64
		message, err := scanChatMessage(rowIDScanner{rows: rows, rowID: &rowID})
		if err != nil {
			return chat.MessagePage{}, err
		}
		messages = append(messages, message)
		rowIDs = append(rowIDs, rowID)
	}
	if err := rows.Err(); err != nil {
		return chat.MessagePage{}, err
	}
	page := chat.MessagePage{}
	if len(messages) > query.Limit {
		messages = messages[:query.Limit]
		oldest := len(messages) - 1
		page.NextCursor = encodeChatMessageCursor(messages[oldest].CreatedAt, rowIDs[oldest])
	}
	slices.Reverse(messages)
	page.Messages = messages
	return page, nil
}

// rowIDScanner reads a chat message row followed by its rowid.
type rowIDScanner struct {
	rows  *sql.Rows
	rowID *int64
}

func (s rowIDScanner) Scan(dest ...any) error {
	return s.rows.Scan(append(dest, s.rowID)...)
}

func encodeChatMessageCursor(createdAt time.Time, rowID int64) string {
	return base64.RawURLEncoding.EncodeToString(
		[]byte(formatTime(createdAt) + "\x00" + strconv.FormatInt(rowID, 10)),
	)
}

func decodeChatMessageCursor(cursor string) (string, int64, error) {
	if len(cursor) > 1024 {
		return "", 0, errors.New("chat message cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", 0, err
	}
	parts := strings.SplitN(string(raw), "\x00", 2)
	if len(parts) != 2 {
		return "", 0, errors.New("invalid chat message cursor")
	}
	if _, err := parseTime(parts[0]); err != nil {
		return "", 0, err
	}
	rowID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || rowID < 1 {
		return "", 0, errors.New("invalid chat message cursor")
	}
	return parts[0], rowID, nil
}

// InsertMessageIfAbsent adds one message to the owner's session outside a
// turn. The insert and the existence check of the session are one statement,
// so a foreign session never receives it.
func (r *Repository) InsertMessageIfAbsent(
	ctx context.Context,
	ownerID string,
	message chat.Message,
	updatedAt time.Time,
) (bool, error) {
	imagesJSON, err := json.Marshal(message.ImageURLs)
	if err != nil {
		return false, err
	}
	toolsJSON, err := marshalToolCalls(message.ToolCalls)
	if err != nil {
		return false, err
	}
	attachmentsJSON, err := marshalAttachments(message.Attachments)
	if err != nil {
		return false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	multiviewJSON, err := marshalMultiview(message.Multiview)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO go_chat_messages (
			id, session_id, role, content, image_urls, tool_calls, attachments, multiview, server_generated, created_at
		)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM go_chat_sessions WHERE id = ? AND owner_id = ?)
		ON CONFLICT(id) DO NOTHING`,
		message.ID, message.SessionID, message.Role, message.Content,
		string(imagesJSON), toolsJSON, attachmentsJSON, multiviewJSON, message.ServerGenerated, formatTime(message.CreatedAt),
		message.SessionID, ownerID)
	if err != nil {
		return false, fmt.Errorf("insert chat message: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		// Either the session is not the owner's, or the message exists. Only
		// a message of this very session counts as already posted.
		var found int
		err := tx.QueryRowContext(ctx, `
			SELECT 1 FROM go_chat_messages m
			JOIN go_chat_sessions s ON s.id = m.session_id
			WHERE m.id = ? AND m.session_id = ? AND s.owner_id = ?`,
			message.ID, message.SessionID, ownerID).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return false, chat.ErrSessionNotFound
		}
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE go_chat_sessions SET updated_at = ? WHERE id = ?`,
		formatTime(updatedAt), message.SessionID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (r *Repository) StartTurn(
	ctx context.Context,
	ownerID string,
	user chat.Message,
	assistant chat.Message,
	event chat.Event,
	stream chat.Stream,
	turn chat.Turn,
) (chat.Message, chat.Event, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	defer tx.Rollback()
	// #665: a keyed send first clears the expired records and looks for its
	// key. The DELETE is this transaction's first write, so the lookup reads
	// under the write lock: a copy of the same send in another transaction
	// either committed before it (and is found) or waits for this one.
	if key := turn.Key; key != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM go_chat_turn_keys WHERE expires_at <= ?`,
			formatTaskTime(key.CreatedAt)); err != nil {
			return chat.Message{}, chat.Event{}, err
		}
		existing, found, err := readTurnKey(ctx, tx, key.OwnerID, key.SessionID, key.Key, key.CreatedAt)
		if err != nil {
			return chat.Message{}, chat.Event{}, err
		}
		if found {
			return chat.Message{}, chat.Event{}, &chat.TurnKeyTakenError{Existing: existing}
		}
	}
	// The session is busy while the stream row is active and the turn that owns
	// it is in a busy state. A stream row the finished turn left active is
	// stale and gives way to the new turn (#384); without the states the stream
	// row alone decides, as before.
	turnBusy := `SELECT 1 FROM go_chat_turns WHERE assistant_message_id = go_chat_streams.assistant_message_id`
	args := []any{stream.SessionID, assistant.ID, stream.Status, user.SessionID, ownerID}
	if len(stream.BusyTurnStates) > 0 {
		turnBusy += ` AND state IN (` + strings.TrimSuffix(strings.Repeat("?,", len(stream.BusyTurnStates)), ",") + `)`
		for _, state := range stream.BusyTurnStates {
			args = append(args, state)
		}
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO go_chat_streams (session_id, assistant_message_id, status, cleanup_at)
		SELECT ?, ?, ?, NULL
		WHERE EXISTS (SELECT 1 FROM go_chat_sessions WHERE id = ? AND owner_id = ?)
		ON CONFLICT(session_id) DO UPDATE SET
			assistant_message_id = excluded.assistant_message_id,
			status = excluded.status, cleanup_at = NULL
		WHERE go_chat_streams.status <> excluded.status
		 OR NOT EXISTS (`+turnBusy+`)`,
		args...,
	)
	if err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if affected, err := result.RowsAffected(); err != nil {
		return chat.Message{}, chat.Event{}, err
	} else if affected == 0 {
		var found int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM go_chat_sessions WHERE id = ? AND owner_id = ?`, user.SessionID, ownerID).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return chat.Message{}, chat.Event{}, chat.ErrSessionNotFound
		}
		if err != nil {
			return chat.Message{}, chat.Event{}, err
		}
		return chat.Message{}, chat.Event{}, chat.ErrTurnActive
	}
	// #665: the new turn's events continue the session's numbering instead
	// of starting at 0 again. A client still holding the ended turn's last
	// event ID (a stream reconnect, Last-Event-ID) then resumes before the
	// new turn's first event, never past it; nothing else reads the numbers.
	var nextEventID int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(event_id) + 1, 0) FROM go_chat_events WHERE session_id = ?`,
		user.SessionID,
	).Scan(&nextEventID); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM go_chat_events WHERE session_id = ?`, user.SessionID); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if err := insertChatMessage(ctx, tx, user); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if err := insertChatMessage(ctx, tx, assistant); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	optionsJSON, err := json.Marshal(turn.Options)
	if err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO go_chat_turns (
			assistant_message_id, session_id, owner_id, options_json,
			state, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		turn.AssistantMessageID,
		turn.SessionID,
		turn.OwnerID,
		string(optionsJSON),
		turn.State,
		formatTime(turn.CreatedAt),
		formatTime(turn.UpdatedAt),
	); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if key := turn.Key; key != nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO go_chat_turn_keys (
				owner_id, session_id, idempotency_key, fingerprint,
				user_message_id, assistant_message_id, created_at, expires_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			key.OwnerID, key.SessionID, key.Key, key.Fingerprint,
			key.UserMessageID, key.AssistantMessageID,
			formatTaskTime(key.CreatedAt), formatTaskTime(key.ExpiresAt),
		); err != nil {
			return chat.Message{}, chat.Event{}, err
		}
	}
	storedEvent, err := appendChatEventFrom(ctx, tx, event, nextEventID)
	if err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE go_chat_sessions SET updated_at = ? WHERE id = ?`,
		formatTime(assistant.CreatedAt),
		user.SessionID,
	); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Message{}, chat.Event{}, err
	}
	return assistant, storedEvent, nil
}

// TurnKey reads the owner's live Idempotency-Key record of the session
// (#665); a record expired at now is not found.
func (r *Repository) TurnKey(
	ctx context.Context,
	ownerID, sessionID, key string,
	now time.Time,
) (chat.TurnKey, bool, error) {
	return readTurnKey(ctx, r.db, ownerID, sessionID, key, now)
}

// ReleaseTurnKey removes the owner's record of key in the session when it
// names assistantMessageID (#665).
func (r *Repository) ReleaseTurnKey(
	ctx context.Context,
	ownerID, sessionID, key, assistantMessageID string,
) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM go_chat_turn_keys
		WHERE owner_id = ? AND session_id = ? AND idempotency_key = ? AND assistant_message_id = ?`,
		ownerID, sessionID, key, assistantMessageID)
	return err
}

func readTurnKey(
	ctx context.Context,
	reader interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	},
	ownerID, sessionID, key string,
	now time.Time,
) (chat.TurnKey, bool, error) {
	record := chat.TurnKey{OwnerID: ownerID, SessionID: sessionID, Key: key}
	var createdAt, expiresAt string
	err := reader.QueryRowContext(ctx, `
		SELECT fingerprint, user_message_id, assistant_message_id, created_at, expires_at
		FROM go_chat_turn_keys
		WHERE owner_id = ? AND session_id = ? AND idempotency_key = ? AND expires_at > ?`,
		ownerID, sessionID, key, formatTaskTime(now),
	).Scan(&record.Fingerprint, &record.UserMessageID, &record.AssistantMessageID, &createdAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.TurnKey{}, false, nil
	}
	if err != nil {
		return chat.TurnKey{}, false, err
	}
	if record.CreatedAt, err = parseTime(createdAt); err != nil {
		return chat.TurnKey{}, false, err
	}
	if record.ExpiresAt, err = parseTime(expiresAt); err != nil {
		return chat.TurnKey{}, false, err
	}
	return record, true, nil
}

// ListSessionTurns 只列指定会话的活动轮次（B16 读路径修复：
// ListMessages 不再触发跨会话全局扫描）。
func (r *Repository) ListSessionTurns(
	ctx context.Context,
	ownerID string,
	sessionID string,
	states []string,
) ([]chat.Turn, error) {
	return r.listTurnsFiltered(ctx, states, " AND owner_id = ? AND session_id = ?", ownerID, sessionID)
}

// ListSessionTurnIDs lists the assistant message ids of the session's turns in
// the given states. A reader that only marks the session's messages (#403)
// reads this instead of ListSessionTurns: it never decodes an options blob or
// a checkpoint, and a session with many ended turns costs one column (#382).
func (r *Repository) ListSessionTurnIDs(
	ctx context.Context,
	ownerID string,
	sessionID string,
	states []string,
) ([]string, error) {
	if len(states) == 0 || ownerID == "" || sessionID == "" {
		return nil, nil
	}
	placeholders := make([]string, len(states))
	arguments := make([]any, 0, len(states)+2)
	for index, state := range states {
		placeholders[index] = "?"
		arguments = append(arguments, state)
	}
	arguments = append(arguments, ownerID, sessionID)
	rows, err := r.db.QueryContext(ctx, `SELECT assistant_message_id FROM go_chat_turns
		WHERE state IN (`+strings.Join(placeholders, ",")+`)
		AND owner_id = ? AND session_id = ?`, arguments...)
	if err != nil {
		return nil, fmt.Errorf("list chat session turn ids: %w", err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result = append(result, id)
	}
	return result, rows.Err()
}

// FinishTurn ends the turn and drops the request its checkpoint still holds
// (#382). A turn that reached a terminal state is never resumed, so the
// messages and their base64 pictures are dead weight in the row: the
// configuration snapshot, the round, the completions and the waiting list stay
// for the readers that still ask for them, and the row goes back to a few
// kilobytes. MarkTurnRunning keeps the checkpoint: a running turn resumes from
// it.
func (r *Repository) FinishTurn(
	ctx context.Context,
	assistantMessageID string,
	state string,
	endReason string,
	at time.Time,
) error {
	var encoded string
	err := r.db.QueryRowContext(ctx,
		`SELECT checkpoint_json FROM go_chat_turns WHERE assistant_message_id = ?`,
		assistantMessageID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.ErrMessageNotFound
	}
	if err != nil {
		return fmt.Errorf("read chat turn checkpoint: %w", err)
	}
	checkpoint := chat.TurnCheckpoint{}
	if strings.TrimSpace(encoded) != "" {
		if err := json.Unmarshal([]byte(encoded), &checkpoint); err != nil {
			// An unreadable checkpoint cannot be trimmed. The turn has ended,
			// so it is dropped whole rather than kept as a row nobody decodes.
			checkpoint = chat.TurnCheckpoint{}
		}
	}
	cleared, err := json.Marshal(checkpoint.WithoutRequests())
	if err != nil {
		return err
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_turns SET state = ?, end_reason = ?, updated_at = ?, checkpoint_json = ?
		WHERE assistant_message_id = ?`,
		state,
		endReason,
		formatTime(at),
		string(cleared),
		assistantMessageID,
	)
	if err != nil {
		return fmt.Errorf("finish chat turn: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return chat.ErrMessageNotFound
	}
	return nil
}

// PlanTaskFacts 只列指定会话里制作计划步骤要配对的 Task 事实（#410），
// 以及该会话是否仍有未结束的回合。一次批量查询服务整个列表，
// 会话清单投影不必逐会话查一次。activeTurnStates 由调用方给出
// （Catalog 声明的排队/运行/等待任务三态），与 ListSessionTurns 同源。
func (r *Repository) PlanTaskFacts(
	ctx context.Context,
	ownerID string,
	sessionIDs []string,
	activeTurnStates []string,
) (map[string]chat.PlanTaskFacts, error) {
	facts := make(map[string]chat.PlanTaskFacts, len(sessionIDs))
	if ownerID == "" || len(sessionIDs) == 0 {
		return facts, nil
	}
	for start := 0; start < len(sessionIDs); start += productionBudgetSummaryBatch {
		end := min(start+productionBudgetSummaryBatch, len(sessionIDs))
		chunk := sessionIDs[start:end]
		args := []any{ownerID}
		for _, sessionID := range chunk {
			args = append(args, sessionID)
		}
		rows, err := r.db.QueryContext(ctx, planTaskSelect+`
 WHERE owner_id = ? AND session_id IN (`+queryPlaceholders(len(chunk))+`)
 ORDER BY rtrim(created_at, 'Z'), id`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var (
				sessionID  string
				task       budget.StepTask
				offeringID sql.NullString
				created    string
			)
			if err := rows.Scan(&sessionID, &task.TaskID, &task.Capability, &offeringID, &task.State, &created); err != nil {
				rows.Close()
				return nil, err
			}
			task.OfferingID = offeringID.String
			task.Succeeded = task.State == string(generation.TaskSucceeded)
			task.Finished = task.State == string(generation.TaskSucceeded) ||
				task.State == string(generation.TaskFailed) || task.State == string(generation.TaskCanceled)
			if when, err := parseTime(created); err == nil {
				task.CreatedAt = when
			}
			entry := facts[sessionID]
			entry.Tasks = append(entry.Tasks, task)
			facts[sessionID] = entry
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	if len(activeTurnStates) == 0 {
		return facts, nil
	}
	for start := 0; start < len(sessionIDs); start += productionBudgetSummaryBatch {
		end := min(start+productionBudgetSummaryBatch, len(sessionIDs))
		chunk := sessionIDs[start:end]
		args := []any{ownerID}
		for _, sessionID := range chunk {
			args = append(args, sessionID)
		}
		for _, state := range activeTurnStates {
			args = append(args, state)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(activeTurnStates)), ",")
		rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT session_id FROM go_chat_turns
 WHERE owner_id = ? AND session_id IN (`+queryPlaceholders(len(chunk))+`)
 AND state IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sessionID string
			if err := rows.Scan(&sessionID); err != nil {
				rows.Close()
				return nil, err
			}
			entry := facts[sessionID]
			entry.TurnRunning = true
			facts[sessionID] = entry
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return facts, nil
}

// RecentSessionTurnOptions returns the options of the session's newest turns,
// newest first, at most limit of them, in any state (#318).
func (r *Repository) RecentSessionTurnOptions(
	ctx context.Context,
	ownerID string,
	sessionID string,
	limit int,
) ([]chat.TurnOptions, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT options_json FROM go_chat_turns
		WHERE session_id = ? AND owner_id = ?
		ORDER BY rtrim(created_at, 'Z') DESC, rowid DESC
		LIMIT ?`, sessionID, ownerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent chat turn options: %w", err)
	}
	defer rows.Close()
	var result []chat.TurnOptions
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil {
			return nil, err
		}
		var options chat.TurnOptions
		if err := json.Unmarshal([]byte(encoded), &options); err != nil {
			return nil, fmt.Errorf("decode chat turn options: %w", err)
		}
		result = append(result, options)
	}
	return result, rows.Err()
}

func (r *Repository) ListTurns(
	ctx context.Context,
	states []string,
) ([]chat.Turn, error) {
	return r.listTurnsFiltered(ctx, states, "", "")
}

func (r *Repository) listTurnsFiltered(
	ctx context.Context,
	states []string,
	extraWhere string,
	extraArgs ...any,
) ([]chat.Turn, error) {
	if len(states) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(states))
	arguments := make([]any, len(states))
	for index, state := range states {
		placeholders[index] = "?"
		arguments[index] = state
	}
	arguments = append(arguments, extraArgs...)
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT `+turnColumns+`
		 FROM go_chat_turns
		 WHERE state IN (`+strings.Join(placeholders, ",")+")"+extraWhere+`
		 ORDER BY rtrim(created_at, 'Z') ASC, rowid ASC`,
		arguments...,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat turns: %w", err)
	}
	defer rows.Close()
	var result []chat.Turn
	for rows.Next() {
		turn, err := scanTurn(rows.Scan)
		if err != nil {
			return nil, err
		}
		result = append(result, turn)
	}
	return result, rows.Err()
}

// RequestTurnStop records the owner/session-scoped stop intent atomically
// before the caller cancels a worker. A terminal turn cannot be marked again.
func (r *Repository) RequestTurnStop(
	ctx context.Context, ownerID, sessionID string, activeStates []string, updatedAt time.Time,
) (chat.Turn, bool, error) {
	if ownerID == "" || sessionID == "" || len(activeStates) == 0 {
		return chat.Turn{}, false, nil
	}
	placeholders := make([]string, len(activeStates))
	args := []any{formatTime(updatedAt), ownerID, sessionID}
	for index, state := range activeStates {
		placeholders[index] = "?"
		args = append(args, state)
	}
	args = append(args, ownerID, sessionID)
	for _, state := range activeStates {
		args = append(args, state)
	}
	query := `UPDATE go_chat_turns SET stop_requested = 1, updated_at = ?
		WHERE assistant_message_id = (
			SELECT assistant_message_id FROM go_chat_turns
			WHERE owner_id = ? AND session_id = ? AND state IN (` + strings.Join(placeholders, ",") + `)
			ORDER BY rtrim(created_at, 'Z') DESC, rowid DESC LIMIT 1
		) AND owner_id = ? AND session_id = ? AND state IN (` + strings.Join(placeholders, ",") + `)
		RETURNING assistant_message_id, options_json, state`
	var turn chat.Turn
	var optionsJSON string
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&turn.AssistantMessageID, &optionsJSON, &turn.State)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Turn{}, false, nil
	}
	if err != nil {
		return chat.Turn{}, false, fmt.Errorf("request chat turn stop: %w", err)
	}
	if err := json.Unmarshal([]byte(optionsJSON), &turn.Options); err != nil {
		return chat.Turn{}, false, fmt.Errorf("decode stopped chat turn options: %w", err)
	}
	turn.OwnerID, turn.SessionID, turn.StopRequested = ownerID, sessionID, true
	return turn, true, nil
}

func (r *Repository) TurnStopRequested(ctx context.Context, ownerID, sessionID, assistantMessageID string) (bool, error) {
	var requested int
	err := r.db.QueryRowContext(ctx, `SELECT stop_requested FROM go_chat_turns
		WHERE owner_id = ? AND session_id = ? AND assistant_message_id = ?`,
		ownerID, sessionID, assistantMessageID).Scan(&requested)
	if errors.Is(err, sql.ErrNoRows) {
		return false, chat.ErrMessageNotFound
	}
	return requested != 0, err
}

func (r *Repository) UpdateTurnState(
	ctx context.Context,
	assistantMessageID string,
	state string,
	endReason string,
	updatedAt time.Time,
	from ...string,
) error {
	query := `UPDATE go_chat_turns SET state = ?, end_reason = ?, updated_at = ?
		WHERE assistant_message_id = ?`
	arguments := []any{state, endReason, formatTime(updatedAt), assistantMessageID}
	if len(from) > 0 {
		// #665: the state guard and the write are one statement.
		query += ` AND state IN (?` + strings.Repeat(`, ?`, len(from)-1) + `)`
		for _, allowed := range from {
			arguments = append(arguments, allowed)
		}
	}
	result, err := r.db.ExecContext(ctx, query, arguments...)
	if err != nil {
		return fmt.Errorf("update chat turn state: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if len(from) > 0 {
			var found int
			err := r.db.QueryRowContext(ctx, `SELECT 1 FROM go_chat_turns WHERE assistant_message_id = ?`,
				assistantMessageID).Scan(&found)
			if err == nil {
				return chat.ErrTurnStateChanged
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		return chat.ErrMessageNotFound
	}
	return nil
}

func (r *Repository) DeleteMessage(
	ctx context.Context,
	ownerID string,
	sessionID string,
	messageID string,
) (bool, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()
	var found int
	err = tx.QueryRowContext(ctx, `
		SELECT 1 FROM go_chat_sessions WHERE id = ? AND owner_id = ?`,
		sessionID,
		ownerID,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM go_chat_messages WHERE id = ? AND session_id = ?
		AND NOT EXISTS (SELECT 1 FROM go_chat_streams WHERE session_id = go_chat_messages.session_id
		 AND assistant_message_id = go_chat_messages.id AND cleanup_at IS NULL)`,
		messageID,
		sessionID,
	)
	if err != nil {
		return true, false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return true, false, err
	}
	if affected == 0 {
		var found int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM go_chat_messages WHERE id=? AND session_id=?`, messageID, sessionID).Scan(&found); err == nil {
			return true, false, chat.ErrTurnActive
		} else if !errors.Is(err, sql.ErrNoRows) {
			return true, false, err
		}
	}
	if affected > 0 {
		// #645: the cards the reply asked go with it, so no card stays open
		// without the message it belongs to.
		if _, err := tx.ExecContext(ctx, `DELETE FROM chat_choices WHERE owner_id = ? AND session_id = ? AND assistant_message_id = ?`,
			ownerID, sessionID, messageID); err != nil {
			return true, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return true, false, err
	}
	return true, affected > 0, nil
}

func (r *Repository) UpdateMessage(
	ctx context.Context,
	ownerID string,
	message chat.Message,
	updatedAt time.Time,
) (bool, error) {
	imagesJSON, err := json.Marshal(message.ImageURLs)
	if err != nil {
		return false, err
	}
	toolsJSON, err := marshalToolCalls(message.ToolCalls)
	if err != nil {
		return false, err
	}
	attachmentsJSON, err := marshalAttachments(message.Attachments)
	if err != nil {
		return false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE go_chat_messages
		SET role = ?, content = ?, image_urls = ?, tool_calls = ?, attachments = ?
		WHERE id = ? AND session_id = ?
		  AND EXISTS (
			SELECT 1 FROM go_chat_sessions
			WHERE id = ? AND owner_id = ?
		  )`,
		message.Role,
		message.Content,
		string(imagesJSON),
		toolsJSON,
		attachmentsJSON,
		message.ID,
		message.SessionID,
		message.SessionID,
		ownerID,
	)
	if err != nil {
		return false, fmt.Errorf("update chat message: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE go_chat_sessions SET updated_at = ? WHERE id = ?`,
		formatTime(updatedAt),
		message.SessionID,
	); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (r *Repository) AppendEvent(
	ctx context.Context,
	event chat.Event,
) (chat.Event, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Event{}, err
	}
	defer tx.Rollback()
	stored, err := appendChatEvent(ctx, tx, event)
	if err != nil {
		return chat.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Event{}, err
	}
	return stored, nil
}

func (r *Repository) ListEvents(
	ctx context.Context,
	ownerID string,
	sessionID string,
	fromID int64,
) ([]chat.Event, bool, error) {
	owned, err := r.OwnsSession(ctx, ownerID, sessionID)
	if err != nil || !owned {
		return nil, owned, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT event_id, session_id, data_json, created_at
		FROM go_chat_events
		WHERE session_id = ? AND event_id >= ?
		ORDER BY event_id ASC`,
		sessionID,
		fromID,
	)
	if err != nil {
		return nil, true, fmt.Errorf("list chat events: %w", err)
	}
	defer rows.Close()
	var result []chat.Event
	for rows.Next() {
		var event chat.Event
		var dataJSON string
		var createdAt string
		if err := rows.Scan(
			&event.ID,
			&event.SessionID,
			&dataJSON,
			&createdAt,
		); err != nil {
			return nil, true, err
		}
		if err := json.Unmarshal([]byte(dataJSON), &event.Data); err != nil {
			return nil, true, fmt.Errorf("decode chat event: %w", err)
		}
		event.CreatedAt, err = parseTime(createdAt)
		if err != nil {
			return nil, true, err
		}
		result = append(result, event)
	}
	return result, true, rows.Err()
}

func (r *Repository) ReadStream(
	ctx context.Context,
	ownerID string,
	sessionID string,
	fromID int64,
	now time.Time,
) (chat.Stream, []chat.Event, bool, bool, error) {
	owned, err := r.OwnsSession(ctx, ownerID, sessionID)
	if err != nil || !owned {
		return chat.Stream{}, nil, owned, false, err
	}
	var stream chat.Stream
	var cleanupAt sql.NullString
	err = r.db.QueryRowContext(ctx, `
		SELECT session_id, status, cleanup_at
		FROM go_chat_streams WHERE session_id = ?`,
		sessionID,
	).Scan(&stream.SessionID, &stream.Status, &cleanupAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return chat.Stream{}, nil, true, false, nil
	case err != nil:
		return chat.Stream{}, nil, true, false, err
	}
	if cleanupAt.Valid {
		parsed, err := parseTime(cleanupAt.String)
		if err != nil {
			return chat.Stream{}, nil, true, false, err
		}
		stream.CleanupAt = &parsed
		if !parsed.After(now) {
			return chat.Stream{}, nil, true, false, nil
		}
	}
	events, _, err := r.ListEvents(ctx, ownerID, sessionID, fromID)
	return stream, events, true, true, err
}

func (r *Repository) FinishStream(
	ctx context.Context,
	sessionID string,
	assistantMessageID string,
	status string,
	cleanupAt time.Time,
) error {
	result, err := r.db.ExecContext(ctx, `
		UPDATE go_chat_streams
		SET status = ?, cleanup_at = ?
		WHERE session_id = ? AND assistant_message_id = ?`,
		status,
		formatTime(cleanupAt),
		sessionID,
		assistantMessageID,
	)
	if err != nil {
		return fmt.Errorf("finish chat stream: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return chat.ErrStreamNotFound
	}
	return nil
}

// FinishTurnStream ends a turn together with its stream (#1092): the stream
// row's end state, the turn row's end state (with FinishTurn's checkpoint
// trim) and the done event are one transaction, so a reader that sees done
// finds the turn ended, and a crash leaves either all of it or none.
//
// The first statement is a write, so the transaction takes the write lock
// before it reads anything and cannot fail on a read-to-write upgrade. It
// finishes the stream only while the stream row still belongs to this turn and
// is not finished (cleanup_at IS NULL): a stream already owned by the next
// turn, an already finished one, or none, gets no event and no change, and
// the turn still ends. A missing turn row is ErrMessageNotFound and nothing is
// committed.
func (r *Repository) FinishTurnStream(
	ctx context.Context,
	finish chat.TurnFinish,
) (chat.Event, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Event{}, false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE go_chat_streams
		SET status = ?, cleanup_at = ?
		WHERE session_id = ? AND assistant_message_id = ? AND cleanup_at IS NULL`,
		finish.StreamStatus,
		formatTime(finish.CleanupAt),
		finish.SessionID,
		finish.AssistantMessageID,
	)
	if err != nil {
		return chat.Event{}, false, fmt.Errorf("finish chat stream: %w", err)
	}
	streamFinished, err := result.RowsAffected()
	if err != nil {
		return chat.Event{}, false, err
	}
	var encoded string
	err = tx.QueryRowContext(ctx,
		`SELECT checkpoint_json FROM go_chat_turns WHERE assistant_message_id = ?`,
		finish.AssistantMessageID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Event{}, false, chat.ErrMessageNotFound
	}
	if err != nil {
		return chat.Event{}, false, fmt.Errorf("read chat turn checkpoint: %w", err)
	}
	checkpoint := chat.TurnCheckpoint{}
	if strings.TrimSpace(encoded) != "" {
		if err := json.Unmarshal([]byte(encoded), &checkpoint); err != nil {
			// As FinishTurn: an unreadable checkpoint of an ended turn is
			// dropped whole.
			checkpoint = chat.TurnCheckpoint{}
		}
	}
	cleared, err := json.Marshal(checkpoint.WithoutRequests())
	if err != nil {
		return chat.Event{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE go_chat_turns SET state = ?, end_reason = ?, updated_at = ?, checkpoint_json = ?
		WHERE assistant_message_id = ?`,
		finish.TurnState,
		finish.EndReason,
		formatTime(finish.At),
		string(cleared),
		finish.AssistantMessageID,
	); err != nil {
		return chat.Event{}, false, fmt.Errorf("finish chat turn: %w", err)
	}
	var stored chat.Event
	if streamFinished > 0 {
		if stored, err = appendChatEvent(ctx, tx, finish.Done); err != nil {
			return chat.Event{}, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return chat.Event{}, false, err
	}
	return stored, streamFinished > 0, nil
}

// ParentSession returns the session this one was branched from (#153); empty
// when it has no parent or does not belong to the owner.
func (r *Repository) ParentSession(ctx context.Context, ownerID, sessionID string) (string, error) {
	var parent sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT parent_session_id FROM go_chat_sessions WHERE id = ? AND owner_id = ?`, sessionID, ownerID).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return parent.String, nil
}

// Session 读取 owner 自己的单个会话（B16 标题限流用，
// 替代旧的 ListSessions 全量扫描）。
func (r *Repository) Session(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (chat.Session, bool, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT s.id, s.owner_id, s.owner_name, s.title, s.created_at,
		       s.updated_at, COUNT(m.id), s.approval_mode, s.agent_scope, s.title_source,
		       s.brief, s.explicit_model_3d, s.explicit_model_image, s.style_lock_enabled, s.style_lock_text,
		       s.style_lock_references, s.visual_anchors, s.project_id, s.style_lock_source, s.parent_session_id, s.parent_message_id, s.parent_title, s.parent_deleted
		FROM go_chat_sessions AS s
		LEFT JOIN go_chat_messages AS m ON m.session_id = s.id
		WHERE s.id = ? AND s.owner_id = ?
		GROUP BY s.id`,
		sessionID,
		ownerID,
	)
	session, err := scanChatSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Session{}, false, nil
	}
	if err != nil {
		return chat.Session{}, false, err
	}
	return r.sessionWithCredits(ctx, session)
}

func (r *Repository) getChatSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (chat.Session, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT s.id, s.owner_id, s.owner_name, s.title, s.created_at,
		       s.updated_at, COUNT(m.id), s.approval_mode, s.agent_scope, s.title_source,
		       s.brief, s.explicit_model_3d, s.explicit_model_image, s.style_lock_enabled, s.style_lock_text,
		       s.style_lock_references, s.visual_anchors, s.project_id, s.style_lock_source, s.parent_session_id, s.parent_message_id, s.parent_title, s.parent_deleted
		FROM go_chat_sessions AS s
		LEFT JOIN go_chat_messages AS m ON m.session_id = s.id
		WHERE s.id = ? AND s.owner_id = ?
		GROUP BY s.id`,
		sessionID,
		ownerID,
	)
	return scanChatSession(row)
}

type chatSessionScanner interface {
	Scan(...any) error
}

func scanChatSession(scanner chatSessionScanner) (chat.Session, error) {
	var session chat.Session
	var createdAt string
	var updatedAt string
	var brief string
	var styleLockEnabled int
	var styleLockText, styleLockReferences, visualAnchors string
	if err := scanner.Scan(
		&session.ID,
		&session.OwnerID,
		&session.OwnerName,
		&session.Title,
		&createdAt,
		&updatedAt,
		&session.Messages,
		&session.ApprovalMode,
		&session.AgentScope,
		&session.TitleSource,
		&brief,
		&session.ExplicitModel3D,
		&session.ExplicitModelImage,
		&styleLockEnabled,
		&styleLockText,
		&styleLockReferences,
		&visualAnchors,
		&session.ProjectID,
		&session.StyleLockSource,
		&session.ParentSessionID,
		&session.ParentMessageID,
		&session.ParentTitle,
		&session.ParentDeleted,
	); err != nil {
		return chat.Session{}, err
	}
	session.Brief = chat.DecodeProductionBrief(brief)
	session.StyleLock = chat.StyleLock{
		Enabled:    styleLockEnabled != 0,
		Text:       styleLockText,
		References: chat.DecodeStyleLockReferences(styleLockReferences),
		Source:     session.StyleLockSource,
	}
	session.VisualAnchors = chat.DecodeVisualAnchors(visualAnchors)
	var err error
	session.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return chat.Session{}, err
	}
	session.UpdatedAt, err = parseTime(updatedAt)
	return session, err
}

// marshalAttachments stores a message's structured attachments; an absent list
// is the empty JSON array so the column stays decodable.
func marshalAttachments(attachments []chat.Attachment) (string, error) {
	if len(attachments) == 0 {
		return "[]", nil
	}
	encoded, err := json.Marshal(attachments)
	if err != nil {
		return "", fmt.Errorf("encode chat attachments: %w", err)
	}
	return string(encoded), nil
}

// marshalMultiview stores a message's structured multiview request (#65); a
// message without one stores the empty string.
func marshalMultiview(request *chat.MultiviewRequest) (string, error) {
	if request == nil {
		return "", nil
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode chat multiview: %w", err)
	}
	return string(encoded), nil
}

type chatMessageScanner interface {
	Scan(...any) error
}

func scanChatMessage(scanner chatMessageScanner) (chat.Message, error) {
	var message chat.Message
	var imagesJSON string
	var toolsJSON string
	var attachmentsJSON string
	var multiviewJSON string
	var createdAt string
	if err := scanner.Scan(
		&message.ID,
		&message.SessionID,
		&message.Role,
		&message.Content,
		&imagesJSON,
		&toolsJSON,
		&attachmentsJSON,
		&multiviewJSON,
		&message.ServerGenerated,
		&createdAt,
	); err != nil {
		return chat.Message{}, err
	}
	if err := json.Unmarshal([]byte(imagesJSON), &message.ImageURLs); err != nil {
		return chat.Message{}, fmt.Errorf("decode chat images: %w", err)
	}
	if err := unmarshalToolCalls(toolsJSON, &message.ToolCalls); err != nil {
		return chat.Message{}, err
	}
	if err := json.Unmarshal([]byte(attachmentsJSON), &message.Attachments); err != nil {
		return chat.Message{}, fmt.Errorf("decode chat attachments: %w", err)
	}
	if multiviewJSON != "" {
		message.Multiview = &chat.MultiviewRequest{}
		if err := json.Unmarshal([]byte(multiviewJSON), message.Multiview); err != nil {
			return chat.Message{}, fmt.Errorf("decode chat multiview: %w", err)
		}
	}
	var err error
	message.CreatedAt, err = parseTime(createdAt)
	return message, err
}

func insertChatMessage(
	ctx context.Context,
	tx *sql.Tx,
	message chat.Message,
) error {
	imagesJSON, err := json.Marshal(message.ImageURLs)
	if err != nil {
		return err
	}
	toolsJSON, err := marshalToolCalls(message.ToolCalls)
	if err != nil {
		return err
	}
	attachmentsJSON, err := marshalAttachments(message.Attachments)
	if err != nil {
		return err
	}
	multiviewJSON, err := marshalMultiview(message.Multiview)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO go_chat_messages (
			id, session_id, role, content, image_urls, tool_calls, attachments, multiview, server_generated, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		message.ID,
		message.SessionID,
		message.Role,
		message.Content,
		string(imagesJSON),
		toolsJSON,
		attachmentsJSON,
		multiviewJSON,
		message.ServerGenerated,
		formatTime(message.CreatedAt),
	)
	return err
}

func appendChatEvent(
	ctx context.Context,
	tx *sql.Tx,
	event chat.Event,
) (chat.Event, error) {
	return appendChatEventFrom(ctx, tx, event, 0)
}

// appendChatEventFrom appends an event numbered after the session's newest
// one, and never below floor (#665: a new turn's first event continues the
// numbering of the turn whose events it replaced).
func appendChatEventFrom(
	ctx context.Context,
	tx *sql.Tx,
	event chat.Event,
	floor int64,
) (chat.Event, error) {
	if err := tx.QueryRowContext(ctx, `
		SELECT MAX(COALESCE(MAX(event_id) + 1, 0), ?)
		FROM go_chat_events WHERE session_id = ?`,
		floor,
		event.SessionID,
	).Scan(&event.ID); err != nil {
		return chat.Event{}, err
	}
	dataJSON, err := json.Marshal(event.Data)
	if err != nil {
		return chat.Event{}, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO go_chat_events (
			session_id, event_id, data_json, created_at
		) VALUES (?, ?, ?, ?)`,
		event.SessionID,
		event.ID,
		string(dataJSON),
		formatTime(event.CreatedAt),
	)
	return event, err
}

type storedToolCall struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Arguments      string `json:"arguments"`
	TaskID         string `json:"task_id,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	// EstimatedCredits and ApprovalSource are stored with the call when its
	// paid step is accepted; older rows simply omit them.
	EstimatedCredits int                     `json:"estimated_credits,omitempty"`
	NativeQuote      *generation.NativeQuote `json:"native_quote,omitempty"`
	ApprovalSource   string                  `json:"approval_source,omitempty"`
	// Summary is the compact result of a read-only tool (#103); older rows
	// omit it.
	Summary json.RawMessage `json:"summary,omitempty"`
	// Background marks a call whose Task kept running after the person
	// stopped waiting (#137); older rows omit it.
	Background bool `json:"background,omitempty"`
}

func marshalToolCalls(calls []chat.ToolCall) (string, error) {
	stored := make([]storedToolCall, 0, len(calls))
	for _, call := range calls {
		stored = append(stored, storedToolCall{
			ID:               call.ID,
			Name:             call.Name,
			Arguments:        string(call.Arguments),
			TaskID:           call.TaskID,
			IdempotencyKey:   call.IdempotencyKey,
			EstimatedCredits: call.EstimatedCredits,
			NativeQuote:      call.NativeQuote,
			ApprovalSource:   call.ApprovalSource,
			Summary:          call.Summary,
			Background:       call.Background,
		})
	}
	encoded, err := json.Marshal(stored)
	return string(encoded), err
}

func unmarshalToolCalls(raw string, target *[]chat.ToolCall) error {
	var stored []storedToolCall
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return fmt.Errorf("decode chat tools: %w", err)
	}
	result := make([]chat.ToolCall, 0, len(stored))
	for _, call := range stored {
		result = append(result, chat.ToolCall{
			ID:               call.ID,
			Name:             call.Name,
			Arguments:        []byte(call.Arguments),
			TaskID:           call.TaskID,
			IdempotencyKey:   call.IdempotencyKey,
			EstimatedCredits: call.EstimatedCredits,
			NativeQuote:      call.NativeQuote,
			ApprovalSource:   call.ApprovalSource,
			Summary:          call.Summary,
			Background:       call.Background,
		})
	}
	*target = result
	return nil
}

// SaveAgentState / DeleteAgentState / LoadAgentState 实现
// agentparams.StatePersister：会话级 agent 状态（参数、绑定、同意）
// 写穿透到 SQLite，重启后同意门禁与参数仍然生效。
func (r *Repository) SaveAgentState(
	ownerID string,
	scope string,
	key string,
	value json.RawMessage,
) error {
	_, err := r.db.ExecContext(context.Background(), `
		INSERT INTO go_agent_state (owner_id, scope, state_key, value_json, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (owner_id, scope, state_key) DO UPDATE SET
			value_json = excluded.value_json,
			updated_at = excluded.updated_at`,
		ownerID, scope, key, string(value), time.Now(),
	)
	if err != nil {
		return fmt.Errorf("save agent state: %w", err)
	}
	return nil
}

func (r *Repository) DeleteAgentState(
	ownerID string,
	scope string,
	keys ...string,
) error {
	if len(keys) == 0 {
		if _, err := r.db.ExecContext(context.Background(), `
			DELETE FROM go_agent_state WHERE owner_id = ? AND scope = ?`,
			ownerID, scope,
		); err != nil {
			return fmt.Errorf("delete agent state scope: %w", err)
		}
		return nil
	}
	for _, key := range keys {
		if _, err := r.db.ExecContext(context.Background(), `
			DELETE FROM go_agent_state
			WHERE owner_id = ? AND scope = ? AND state_key = ?`,
			ownerID, scope, key,
		); err != nil {
			return fmt.Errorf("delete agent state key: %w", err)
		}
	}
	return nil
}

func (r *Repository) LoadAgentState(
	ownerID string,
	scope string,
) (map[string]json.RawMessage, error) {
	rows, err := r.db.QueryContext(context.Background(), `
		SELECT state_key, value_json FROM go_agent_state
		WHERE owner_id = ? AND scope = ?`,
		ownerID, scope,
	)
	if err != nil {
		return nil, fmt.Errorf("load agent state: %w", err)
	}
	defer rows.Close()
	state := map[string]json.RawMessage{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("scan agent state: %w", err)
		}
		state[key] = json.RawMessage(value)
	}
	return state, rows.Err()
}
