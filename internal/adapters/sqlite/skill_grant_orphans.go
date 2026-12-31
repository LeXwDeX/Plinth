package sqlite

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// A three-view card is a pending Agent grant on a SkillRun step that waits on
// it (phase grant_pending). It has no agent_generation_operations row, so the
// pending-approval sweep never saw it: a card whose turn was stopped or ended
// stayed pending for good, kept the session from being deleted (#384) and, as
// the oldest pending grant of the session, hid every later card (#765).
//
// #1478 adds two more grants nothing can finish. A Stop that lands between the
// approval and the submission leaves an approved grant that cannot be claimed any
// more (ClaimExecutionGrantOnConn refuses a stopped turn's), and its view read
// "starting" for good. And a policy that failed after the grant was stored leaves
// a grant no step names, which refuses every later start of the view.
//
// These two methods are the sweep's whole access to such cards. A step stays on
// its denied grant, or is put on it when it did not name it yet, so a person
// restarts it; no Task is touched, nor any claimed or bound grant.

// skillCardTurnCanAnswer holds for a grant whose trigger turn still exists, was
// not stopped and has not ended: the turn replays its call and takes the
// decision. The ended states are the Schema's names, passed as arguments.
func skillCardTurnCanAnswer(endedStates int) string {
	states := ""
	if endedStates > 0 {
		states = ` AND t.state NOT IN (` + queryPlaceholders(endedStates) + `)`
	}
	return `EXISTS (SELECT 1 FROM go_chat_turns t
  WHERE t.assistant_message_id=g.trigger_turn_id AND t.owner_id=g.owner_id AND t.session_id=g.session_id
  AND t.stop_requested=0` + states + `)`
}

// skillGrantUnowned holds for a grant no Agent operation carries (a detached
// operation's card belongs to the other sweep kinds). The non-empty
// grant_request_id term lets SQLite use the partial index
// agent_generation_operations_grant instead of scanning every operation of the
// owner for each card.
const skillGrantUnowned = `g.source='agent_human_decision'
 AND NOT EXISTS (SELECT 1 FROM agent_generation_operations o
  WHERE o.owner_id=g.owner_id AND o.grant_request_id<>'' AND o.grant_request_id=g.request_id)`

// skillCardWaiting is the card itself: a pending Agent grant a waiting step holds.
const skillCardWaiting = `g.status='pending' AND ` + skillGrantUnowned + `
 AND EXISTS (SELECT 1 FROM skill_run_steps ss WHERE ss.grant_request_id=g.request_id AND ss.phase='grant_pending')`

// skillTurnStopped holds for a grant whose trigger turn was stopped.
const skillTurnStopped = `EXISTS (SELECT 1 FROM go_chat_turns t
  WHERE t.assistant_message_id=g.trigger_turn_id AND t.owner_id=g.owner_id AND t.session_id=g.session_id
  AND t.stop_requested<>0)`

// approvedSkillStep is a step whose approved grant was not submitted.
const approvedSkillStep = `ss.task_id IS NULL AND ss.phase='grant_pending'
 AND ss.grant_request_id=g.request_id AND g.status='approved'`

// unnamedSkillGrantStep is a prepared step whose current attempt has a grant it
// does not name.
const unnamedSkillGrantStep = `ss.grant_request_id IS NULL AND ss.phase='prepared'
 AND g.operation_id=ss.operation_id AND g.plan_step_id=ss.plan_step_id AND g.idempotency_key=ss.idempotency_key
 AND g.prepared_input_id=ss.prepared_input_id AND g.prepared_input_hash=ss.prepared_input_hash
 AND g.status IN ('pending','approved')
 AND EXISTS (SELECT 1 FROM skill_runs sr WHERE sr.id=ss.run_id AND sr.owner_id=g.owner_id AND sr.session_id=g.session_id)`

const skillGrantColumns = `g.request_id, g.owner_id, g.session_id, g.offering_id,
 g.offering_revision, g.prepared_input_id, g.prepared_input_hash, g.idempotency_key,
 g.operation_id, g.plan_step_id, g.trigger_turn_id, g.status, g.task_id, g.source, g.request_version,
 g.decided_by, g.decided_at, g.created_at, g.updated_at, g.harness_revision, g.harness_digest,
 g.budget_eligible, g.access_key_id`

func stateArguments(states []string) []any {
	arguments := make([]any, len(states))
	for index, state := range states {
		arguments[index] = state
	}
	return arguments
}

// unansweredSkillGrantsSQL is the sweep's read of the cards nobody can answer. It
// walks the request IDs after the cursor in batches, and the pending Agent grants
// are a small part of a grant table that only grows, so its terms
// (status='pending' AND source='agent_human_decision') are the ones the partial
// index execution_grants_pending_agent (0120) is declared with (#906).
func unansweredSkillGrantsSQL(endedStates int) string {
	return `SELECT ` + skillGrantColumns + `
 FROM execution_grants g
 WHERE g.request_id>? AND ` + skillCardWaiting + `
 AND (NOT ` + skillCardTurnCanAnswer(endedStates) + `
  OR (?<>'' AND julianday(g.updated_at)<=julianday(?)))
 ORDER BY g.request_id ASC LIMIT ?`
}

// unsubmittedSkillGrantsSQL is the sweep's read of the other grants nothing can
// finish (#1478). It walks the steps without a Task, never the grant table.
func unsubmittedSkillGrantsSQL(endedStates int) string {
	return `SELECT ` + skillGrantColumns + `
 FROM skill_run_steps ss CROSS JOIN execution_grants g
 WHERE ` + approvedSkillStep + ` AND g.request_id>? AND ` + skillGrantUnowned + ` AND ` + skillTurnStopped + `
 UNION ALL
 SELECT ` + skillGrantColumns + `
 FROM skill_run_steps ss CROSS JOIN skill_runs run ON run.id=ss.run_id
 CROSS JOIN execution_grants g ON g.owner_id=run.owner_id AND g.idempotency_key=ss.idempotency_key
 WHERE ` + unnamedSkillGrantStep + ` AND g.request_id>? AND ` + skillGrantUnowned + `
 AND NOT ` + skillCardTurnCanAnswer(endedStates) + `
 ORDER BY 1 ASC LIMIT ?`
}

// ListUnansweredSkillGrants returns, in request ID order after afterRequestID,
// the pending three-view cards that nobody can answer any more: those whose
// trigger turn was stopped, has ended (one of endedTurnStates) or no longer
// exists, and, when expiredBefore is not zero, those that started waiting at or
// before it (the caller expires them). A card of a turn that still runs and has
// not expired is left out. It also returns the approved, unsubmitted grants of a
// stopped turn and the grants no step names whose turn is over (#1478).
func (r *Repository) ListUnansweredSkillGrants(ctx context.Context, afterRequestID string, limit int,
	endedTurnStates []string, expiredBefore time.Time) ([]executiongrant.Grant, error) {
	if limit <= 0 {
		return nil, nil
	}
	bound := ""
	if !expiredBefore.IsZero() {
		bound = expiredBefore.UTC().Format(time.RFC3339Nano)
	}
	arguments := append([]any{afterRequestID}, stateArguments(endedTurnStates)...)
	arguments = append(arguments, bound, bound, limit)
	grants, err := r.skillGrants(ctx, unansweredSkillGrantsSQL(len(endedTurnStates)), arguments...)
	if err != nil {
		return nil, err
	}
	arguments = append([]any{afterRequestID, afterRequestID}, stateArguments(endedTurnStates)...)
	unsubmitted, err := r.skillGrants(ctx, unsubmittedSkillGrantsSQL(len(endedTurnStates)), append(arguments, limit)...)
	if err != nil {
		return nil, err
	}
	grants = append(grants, unsubmitted...)
	slices.SortFunc(grants, func(a, b executiongrant.Grant) int { return strings.Compare(a.RequestID, b.RequestID) })
	return grants[:min(limit, len(grants))], nil
}

func (r *Repository) skillGrants(ctx context.Context, query string, arguments ...any) ([]executiongrant.Grant, error) {
	rows, err := r.db.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var grants []executiongrant.Grant
	for rows.Next() {
		grant, err := scanGrant(rows)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// CancelUnansweredSkillGrant denies such a card as the system, audited: as
// executiongrant.StoppedActor when its turn was stopped, as
// executiongrant.TurnEndedActor when the turn ended (done or error) or is gone
// without a stop, so nothing can answer it. It is one conditional statement, so a
// decision or a claim that committed first wins and the cancel reports false,
// changing nothing; a claimed or bound grant is never touched. A grant its step
// does not name yet is put on that step in the same transaction, so the person's
// restart finds it. An expired card is denied by
// executiongrant.Service.ExpirePending instead.
func (r *Repository) CancelUnansweredSkillGrant(ctx context.Context, grant executiongrant.Grant,
	endedTurnStates []string) (bool, error) {
	if grant.OwnerID == "" || grant.RequestID == "" {
		return false, executiongrant.ErrInvalid
	}
	conn, err := r.grantWriteConn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	arguments := []any{executiongrant.StoppedActor, executiongrant.TurnEndedActor, now, now, grant.OwnerID, grant.RequestID}
	arguments = append(arguments, stateArguments(endedTurnStates)...)
	arguments = append(arguments, stateArguments(endedTurnStates)...)
	// A stop wins the label: a stopped turn may also have reached an ended
	// state by now.
	result, err := conn.ExecContext(ctx, `UPDATE execution_grants AS g SET status='denied',
 decided_by=CASE WHEN `+skillTurnStopped+` THEN ? ELSE ? END,
 decided_at=?, updated_at=?
 WHERE g.owner_id=? AND g.request_id=? AND (
 (`+skillCardWaiting+` AND NOT `+skillCardTurnCanAnswer(len(endedTurnStates))+`)
 OR (`+skillGrantUnowned+` AND `+skillTurnStopped+`
  AND EXISTS (SELECT 1 FROM skill_run_steps ss WHERE `+approvedSkillStep+`))
 OR (`+skillGrantUnowned+` AND NOT `+skillCardTurnCanAnswer(len(endedTurnStates))+`
  AND EXISTS (SELECT 1 FROM skill_run_steps ss WHERE `+unnamedSkillGrantStep+`)))`, arguments...)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if n != 1 {
		return false, nil
	}
	denied, err := grantByRequest(ctx, conn, grant.OwnerID, grant.RequestID)
	if err != nil {
		return false, err
	}
	if _, err := conn.ExecContext(ctx, `UPDATE skill_run_steps SET phase='grant_pending', grant_request_id=?
 WHERE operation_id=? AND phase='prepared' AND grant_request_id IS NULL`,
		denied.RequestID, denied.OperationID); err != nil {
		return false, err
	}
	identityJSON, err := json.Marshal(denied.Identity)
	if err != nil {
		return false, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO execution_grant_audit
		(request_id,owner_id,request_version,event,actor_id,identity_json,occurred_at) VALUES (?,?,?,?,?,?,?)`,
		denied.RequestID, denied.OwnerID, denied.RequestVersion, executiongrant.Denied,
		denied.DecidedBy, string(identityJSON), now); err != nil {
		return false, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return false, err
	}
	committed = true
	return true, nil
}
