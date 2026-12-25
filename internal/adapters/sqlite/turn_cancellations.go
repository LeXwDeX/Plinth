package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// TurnUserCanceled reports whether the person stopped a Task of the session
// since the Agent turn began, or since they last approved a step of the Agent
// or a production plan there, whichever is later (#1444): a message, an answered
// choice card (both start a turn) and an approved card are each a new decision.
// A plan approved while the turn runs starts no turn; this one goes on with it. It reads only
// stored facts, so a turn resumed after a restart gets the same answer, and a
// deleted Task still counts. A Task the provider ended as canceled does not. A
// turn that does not exist has nothing to hold.
//
// Times are compared as instants: these columns trim trailing zeros, so their
// text order is not time order.
func (r *Repository) TurnUserCanceled(ctx context.Context, owner, session, turnID string) (bool, error) {
	if owner == "" || session == "" || turnID == "" {
		return false, executiongrant.ErrInvalid
	}
	var created string
	err := r.db.QueryRowContext(ctx, `SELECT created_at FROM go_chat_turns
 WHERE assistant_message_id = ? AND owner_id = ? AND session_id = ?`, turnID, owner, session).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	since, err := parseTime(created)
	if err != nil {
		return false, err
	}
	stopped, err := r.latestTime(ctx, `SELECT finished_at FROM generation_tasks
 WHERE owner_id = ? AND session_id = ? AND state = ? AND finished_at IS NOT NULL
 AND CASE WHEN json_valid(failure_json) THEN json_extract(failure_json, '$.reason') END IN (?, ?)`,
		owner, session, generation.TaskCanceled,
		generation.FailureReasonCanceledByUser, generation.FailureReasonCanceledByUserMayCharge)
	if err != nil || !stopped.After(since) {
		return false, err
	}
	approved, err := r.latestTime(ctx, `SELECT decided_at FROM execution_grants
 WHERE owner_id = ? AND session_id = ? AND status IN (?, ?, ?) AND decided_at IS NOT NULL
 AND (source = ? OR budget_eligible = 1)
 AND decided_by NOT LIKE '`+executiongrant.PolicyActorPrefix+`%' AND decided_by NOT LIKE '`+executiongrant.BudgetActorPrefix+`%' AND decided_by NOT LIKE 'system%'`,
		owner, session, executiongrant.Approved, executiongrant.Claimed, executiongrant.Bound, executiongrant.AgentPending)
	if err != nil || !stopped.After(approved) {
		return false, err
	}
	planned, err := r.latestTime(ctx, `SELECT decided_at FROM production_budgets
 WHERE owner_id = ? AND session_id = ? AND state IN (?, ?, ?) AND decided_at IS NOT NULL`,
		owner, session, budget.StateActive, budget.StateExhausted, budget.StateCompleted)
	return err == nil && stopped.After(planned), err
}

// latestTime is the latest instant of a one-column query, zero when it has none.
func (r *Repository) latestTime(ctx context.Context, query string, arguments ...any) (time.Time, error) {
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	var latest time.Time
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return time.Time{}, err
		}
		at, err := parseTime(value)
		if err != nil {
			return time.Time{}, err
		}
		if at.After(latest) {
			latest = at
		}
	}
	return latest, rows.Err()
}
