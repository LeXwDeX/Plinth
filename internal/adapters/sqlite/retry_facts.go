package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

var _ generation.RetryFactsReader = (*Repository)(nil)

// RetryFacts reads what the retry judgment of failed Tasks needs of their
// sources (#1348), a whole page in five queries: judging every Task by its own
// reads made a page of failures some fifty times slower.
func (r *Repository) RetryFacts(ctx context.Context, owner generation.OwnerID, ids []generation.TaskID) (map[generation.TaskID]generation.RetryFacts, error) {
	facts := map[generation.TaskID]generation.RetryFacts{}
	if owner == "" || len(ids) == 0 {
		return facts, nil
	}
	args := []any{owner}
	for _, id := range ids {
		args = append(args, id)
	}
	in := ` IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	each := func(query string, read func(*sql.Rows) error) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := read(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := each(taskSelect+` WHERE owner_id = ? AND id`+in+`
		AND NOT EXISTS (SELECT 1 FROM generation_task_tombstones tombstone WHERE tombstone.task_id = generation_tasks.id)`,
		func(rows *sql.Rows) error {
			task, err := scanTask(rows)
			if err != nil {
				// One unreadable historical row is judged as absent instead of failing
				// the whole page, whose summaries do not read it (B17). A failing
				// database still surfaces through rows.Err.
				return nil
			}
			facts[task.ID] = generation.RetryFacts{Source: generation.Aggregate{Task: task}}
			return nil
		}); err != nil {
		return nil, err
	}
	if err := each(`SELECT task.id, attempt.id, attempt.last_observation_phase, attempt.last_observation_at, attempt.finished_at,
			attempt.upstream_provider_id, attempt.upstream_job_id
		FROM generation_tasks task JOIN generation_attempts attempt ON attempt.id = task.current_attempt_id
		WHERE task.owner_id = ? AND task.id`+in,
		func(rows *sql.Rows) error {
			var id generation.TaskID
			var attempt generation.Attempt
			var observedAt, finishedAt, provider, job sql.NullString
			if err := rows.Scan(&id, &attempt.ID, &attempt.LastObservationPhase, &observedAt, &finishedAt, &provider, &job); err != nil {
				return err
			}
			fact, found := facts[id]
			if !found {
				return nil
			}
			attempt.TaskID = id
			if observedAt.Valid {
				if attempt.LastObservationAt, err = parseTime(observedAt.String); err != nil {
					return err
				}
			}
			if finishedAt.Valid {
				finished, err := parseTime(finishedAt.String)
				if err != nil {
					return err
				}
				attempt.FinishedAt = &finished
			}
			if provider.Valid && job.Valid {
				attempt.UpstreamJob = &generation.UpstreamJob{ProviderID: provider.String, RemoteID: job.String}
			}
			fact.Source.CurrentAttempt = &attempt
			facts[id] = fact
			return nil
		}); err != nil {
		return nil, err
	}
	if err := each(`SELECT task.id, claim.expires_at
		FROM generation_tasks task JOIN generation_artifact_claims claim ON claim.attempt_id = task.current_attempt_id
		WHERE task.owner_id = ? AND task.id`+in+` AND claim.expires_at IS NOT NULL`,
		func(rows *sql.Rows) error {
			var id generation.TaskID
			var expires string
			if err := rows.Scan(&id, &expires); err != nil {
				return err
			}
			if fact, found := facts[id]; found {
				at, err := parseTime(expires)
				if err != nil {
					return err
				}
				fact.Source.Claims = append(fact.Source.Claims, generation.ArtifactClaim{ExpiresAt: &at})
				facts[id] = fact
			}
			return nil
		}); err != nil {
		return nil, err
	}
	// The refetches and the grant outlive a deleted source.
	if err := each(`SELECT binding.source_task_id, refetch.id, refetch.state, refetch.failure_json
		FROM generation_upstream_refetches binding JOIN generation_tasks refetch ON refetch.id = binding.task_id
		WHERE binding.owner_id = ? AND binding.source_task_id`+in+`
		  AND NOT EXISTS (SELECT 1 FROM generation_task_tombstones tombstone WHERE tombstone.task_id = refetch.id)
		ORDER BY binding.ordinal, rtrim(binding.created_at, 'Z'), binding.task_id`,
		func(rows *sql.Rows) error {
			var source generation.TaskID
			var refetch generation.Task
			var failure sql.NullString
			if err := rows.Scan(&source, &refetch.ID, &refetch.State, &failure); err != nil {
				return err
			}
			if failure.Valid && strings.TrimSpace(failure.String) != "null" {
				if err := json.Unmarshal([]byte(failure.String), &refetch.Failure); err != nil {
					return err
				}
			}
			fact := facts[source]
			fact.Refetches = append(fact.Refetches, refetch)
			facts[source] = fact
			return nil
		}); err != nil {
		return nil, err
	}
	if err := each(`SELECT grants.task_id, grants.plan_step_id, grants.idempotency_key,
			COALESCE(json_extract(prepared.payload_json, '$.retry_of'), '')
		FROM execution_grants grants LEFT JOIN generation_prepared_inputs prepared ON prepared.id = grants.prepared_input_id
		WHERE grants.owner_id = ? AND grants.task_id`+in+` AND grants.status = 'bound'`,
		func(rows *sql.Rows) error {
			var id, retryOf generation.TaskID
			var step, key string
			if err := rows.Scan(&id, &step, &key, &retryOf); err != nil {
				return err
			}
			fact := facts[id]
			fact.PlanStepID, fact.IdempotencyKey, fact.RetryOf = step, key, retryOf
			facts[id] = fact
			return nil
		}); err != nil {
		return nil, err
	}
	return facts, nil
}
