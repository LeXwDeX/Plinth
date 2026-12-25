package sqlite

import (
	"context"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var _ generation.PersonTasksReader = (*Repository)(nil)

// PersonTasks reads which of owner's listed Tasks the person started
// themselves (#1430), from the grant that admitted each one. A refetch (#295)
// has no grant and brings its source Task's result, so it answers as its source.
func (r *Repository) PersonTasks(ctx context.Context, owner generation.OwnerID, ids []generation.TaskID) (map[generation.TaskID]bool, error) {
	result := map[generation.TaskID]bool{}
	if owner == "" {
		return result, nil
	}
	for start := 0; start < len(ids); start += boardAssetsBatch {
		batch := ids[start:min(start+boardAssetsBatch, len(ids))]
		args := []any{owner}
		for _, id := range batch {
			args = append(args, id)
		}
		for _, query := range []string{personTasksSQL(len(batch)), refetchPersonTasksSQL(len(batch))} {
			if err := r.personTasksOf(ctx, query, args, result); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

// personGrant is a bound grant the person's own page asked for. An Agent's step
// has another source, also when the person approved it on its card; a step of a
// plan or a skill run (a three-view view) names its plan step, and an
// Agent-made plan's step is budget eligible.
const personGrant = `grants.status = 'bound' AND grants.source = '` + executiongrant.HumanBrowser + `'
		AND grants.plan_step_id = '' AND grants.budget_eligible = 0`

// personTasksSQL starts from the listed Tasks like boardAssetsSQL, which says
// why the owner filter carries a unary plus.
func personTasksSQL(count int) string {
	return `SELECT grants.task_id FROM execution_grants grants
		WHERE +grants.owner_id = ? AND ` + personGrant + `
		AND grants.task_id IN (` + queryPlaceholders(count) + `)`
}

func refetchPersonTasksSQL(count int) string {
	return `SELECT refetch.task_id FROM generation_upstream_refetches refetch
		JOIN execution_grants grants ON grants.task_id = refetch.source_task_id AND +grants.owner_id = refetch.owner_id
		WHERE +refetch.owner_id = ? AND ` + personGrant + `
		AND refetch.task_id IN (` + queryPlaceholders(count) + `)`
}

func (r *Repository) personTasksOf(ctx context.Context, query string, args []any, result map[generation.TaskID]bool) error {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("read person tasks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id generation.TaskID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		result[id] = true
	}
	return rows.Err()
}
