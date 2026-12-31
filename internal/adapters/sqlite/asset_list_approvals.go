package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// ApprovedStepRunning reports whether a step approved on a card of the session
// is not over (#1422): its Task was not submitted yet or has not ended. The
// approval is settled together with the message that reports its outcome.
func (r *Repository) ApprovedStepRunning(ctx context.Context, ownerID, sessionID string) (bool, error) {
	var running bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM agent_generation_operations o
 JOIN execution_grants g ON g.owner_id=o.owner_id AND g.request_id=o.grant_request_id
 WHERE o.owner_id=? AND o.session_id=? AND o.detached_at<>'' AND o.settled_at=''
  AND g.status IN ('approved','claimed','bound'))`, ownerID, sessionID).Scan(&running)
	if err != nil {
		return false, fmt.Errorf("read running approved step: %w", err)
	}
	return running, nil
}

// RefusedApproval returns the newest approval card of the turn, a step's or a
// production plan's, that ended without an approval (#1422). A card still
// pending is returned as Undecided, for the caller that knows it expired. A
// refusal at the 3D step cap is no card.
func (r *Repository) RefusedApproval(ctx context.Context, ownerID, sessionID, assistantMessageID string) (assetlist.ApprovalRefusal, bool, error) {
	var status, decidedBy, at string
	err := r.db.QueryRowContext(ctx, `SELECT status, decided_by, at FROM (
 SELECT g.status AS status, COALESCE(g.decided_by, '') AS decided_by, COALESCE(NULLIF(g.decided_at, ''), g.updated_at) AS at
 FROM agent_generation_operations o
 JOIN execution_grants g ON g.owner_id=o.owner_id AND g.request_id=o.grant_request_id
 WHERE o.owner_id=? AND o.session_id=? AND o.assistant_message_id=? AND o.detached_at<>''
  AND g.status IN ('denied','pending') AND COALESCE(g.decided_by, '') NOT IN (?, ?)
 UNION ALL
 SELECT state, decided_by, COALESCE(NULLIF(decided_at, ''), created_at) FROM production_budgets
 WHERE owner_id=? AND session_id=? AND message_id=? AND state IN ('denied','pending')
) ORDER BY julianday(at) DESC LIMIT 1`,
		ownerID, sessionID, assistantMessageID, executiongrant.StepsActor, executiongrant.AccessKeyActor,
		ownerID, sessionID, assistantMessageID).Scan(&status, &decidedBy, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return assetlist.ApprovalRefusal{}, false, nil
	}
	if err != nil {
		return assetlist.ApprovalRefusal{}, false, fmt.Errorf("read refused approval: %w", err)
	}
	refusal := assetlist.ApprovalRefusal{Undecided: status == budget.StatePending}
	refusal.Expired = refusal.Undecided || decidedBy == executiongrant.ExpiredActor || decidedBy == budget.SystemActor
	refusal.At, err = parseTime(at)
	return refusal, err == nil, err
}
