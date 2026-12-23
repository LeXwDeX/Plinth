package sqlite

import (
	"context"
	"encoding/json"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providerstatus"
)

// providerTaskEventSlack is how far an event's time may lie behind the events
// appended before it: a commit takes its time before it writes, and waits for
// the database. The walk back over the events goes this much past the window,
// so one late event cannot end it early.
const providerTaskEventSlack = 5 * time.Minute

// providerTaskCountsSQL counts the Tasks of every owner by provider (#1263).
//
// Waiting and executing Tasks are found by state. A deleted Task keeps the
// state it had and is never claimed again, so it is neither. QUEUED holds the
// wait for a free worker, for a retry and for the upstream's rate limit
// (rateLimitQueuedColumn is a part of it); a RUNNING Task whose upstream still
// reports its own queue (upstreamQueueColumn) waits as well.
//
// finished_at has no index and the Task table only grows, so the finished ones
// are found through their events: every commit that ends a Task appends one in
// the same transaction, and event sequences grow with time. NOT INDEXED leaves
// the primary key usable and keeps the planner from walking the whole
// (task_id, sequence) index instead. finished_at then
// decides exactly; it is compared as a time because the stored text does not
// sort by time within a second. A Task deleted after it ended still counts.
//
// A Task without a provider_id is counted under the empty provider (#1289), so
// one bad record does not hide every provider's row.
const providerTaskCountsSQL = `
	SELECT COALESCE(json_extract(summary.offering_json, '$.provider_id'), ''),
		CASE WHEN generation_tasks.state = 'QUEUED'
			OR COALESCE(` + upstreamQueueColumn + `, 'null') NOT IN ('', 'null')
			THEN 'queued' ELSE 'running' END AS bucket,
		COUNT(*)
	FROM generation_tasks
	JOIN generation_task_summaries summary ON summary.task_id = generation_tasks.id
	WHERE generation_tasks.state IN ('QUEUED', 'RUNNING', 'MATERIALIZING')
	  AND NOT EXISTS (SELECT 1 FROM generation_task_tombstones tombstone WHERE tombstone.task_id = generation_tasks.id)
	GROUP BY 1, 2
	UNION ALL
	SELECT COALESCE(json_extract(summary.offering_json, '$.provider_id'), ''),
		CASE WHEN ended.state = 'SUCCEEDED' THEN 'succeeded'
			WHEN json_extract(ended.failure_json, '$.class') IN (SELECT value FROM json_each(?)) THEN 'user_failed'
			ELSE 'failed' END AS bucket,
		COUNT(*)
	FROM (
		SELECT DISTINCT recent.task_id FROM generation_task_events recent NOT INDEXED
		WHERE recent.sequence > COALESCE((
			SELECT older.sequence FROM generation_task_events older
			WHERE unixepoch(older.created_at, 'subsec') < unixepoch(?, 'subsec')
			ORDER BY older.sequence DESC LIMIT 1), 0)
	) touched
	CROSS JOIN generation_tasks ended ON ended.id = touched.task_id
	JOIN generation_task_summaries summary ON summary.task_id = ended.id
	WHERE ended.state IN ('SUCCEEDED', 'FAILED')
	  AND unixepoch(ended.finished_at, 'subsec') >= unixepoch(?, 'subsec')
	GROUP BY 1, 2`

func providerTaskCountsArgs(since time.Time, userFailures []generation.FailureClass) ([]any, error) {
	classes, err := json.Marshal(userFailures)
	if err != nil {
		return nil, err
	}
	return []any{string(classes), formatTime(since.Add(-providerTaskEventSlack)), formatTime(since)}, nil
}

// ProviderTaskCounts implements providerstatus.Source: per provider, the Tasks
// waiting and executing now and those that ended at or after since. It reads
// one snapshot and returns numbers only.
func (r *Repository) ProviderTaskCounts(ctx context.Context, since time.Time, userFailures []generation.FailureClass) (map[string]providerstatus.Counts, error) {
	args, err := providerTaskCountsArgs(since, userFailures)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, providerTaskCountsSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]providerstatus.Counts{}
	for rows.Next() {
		var provider, bucket string
		var count int
		if err := rows.Scan(&provider, &bucket, &count); err != nil {
			return nil, err
		}
		counts := result[provider]
		switch bucket {
		case "queued":
			counts.Queued = count
		case "running":
			counts.Running = count
		case "succeeded":
			counts.Succeeded = count
		case "failed":
			counts.Failed += count
		case "user_failed":
			counts.Failed += count
			counts.UserFailed = count
		}
		result[provider] = counts
	}
	return result, rows.Err()
}

var _ providerstatus.Source = (*Repository)(nil)
