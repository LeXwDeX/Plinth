package sqlite

import (
	"context"
	"database/sql"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

var _ generation.DeletedTaskReader = (*Repository)(nil)

// DeletedTasks reads the owner's tombstoned Tasks of one session that ran one
// of the Offerings, with their current Attempts, from one snapshot.
func (r *Repository) DeletedTasks(ctx context.Context, owner generation.OwnerID, session string, offerings []generation.OfferingID) ([]generation.Aggregate, error) {
	if owner == "" || session == "" || len(offerings) == 0 {
		return nil, nil
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	args := []any{owner, session}
	for _, id := range offerings {
		args = append(args, id)
	}
	// SQLite reads a negative LIMIT as no limit.
	ids, err := r.listTaskIDs(ctx, tx, []string{
		"EXISTS (SELECT 1 FROM generation_task_tombstones tombstone WHERE tombstone.task_id = generation_tasks.id)",
		"owner_id = ?", "session_id = ?",
		"json_extract(generation_tasks.offering_json, '$.id') IN (?" + strings.Repeat(",?", len(offerings)-1) + ")",
	}, args, taskListOrder, -1, 0)
	if err != nil {
		return nil, err
	}
	deleted := make([]generation.Aggregate, 0, len(ids))
	for _, id := range ids {
		task, err := scanTask(tx.QueryRowContext(ctx, taskSelect+` WHERE id = ?`, id))
		if err != nil {
			return nil, err
		}
		aggregate, err := r.loadAggregate(ctx, tx, task)
		if err != nil {
			return nil, err
		}
		deleted = append(deleted, aggregate)
	}
	return deleted, nil
}
