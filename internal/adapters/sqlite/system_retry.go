package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// systemRetryColumn derives what the system retried by itself (#1309) from the
// marks its scheduling commits left on the earlier Attempts: how many, and the
// failure of the last one (SQLite takes the bare failure_json from the row that
// holds MAX(ordinal)). No task column: Attempts from before the mark have none.
const systemRetryColumn = `(SELECT json_object('retries', COUNT(*), 'last', MAX(retried.ordinal), 'failure', json(retried.failure_json))
			FROM generation_attempts retried
			WHERE retried.task_id = generation_tasks.id
			  AND CASE WHEN json_valid(retried.failure_json) THEN json_extract(retried.failure_json, '$.system_retry') END IS NOT NULL)`

// failedJobRetriesColumn counts how often the Attempt's Task already sent a
// failed job again (#1215). It reads the committed marks, so a restarted
// process sees the retries the previous one scheduled.
const failedJobRetriesColumn = `(SELECT COUNT(*) FROM generation_attempts retried
			WHERE retried.task_id = generation_attempts.task_id
			  AND CASE WHEN json_valid(retried.failure_json) THEN json_extract(retried.failure_json, '$.system_retry') END = '` +
	string(generation.SystemRetryFailedJob) + `')`

// decodeSystemRetry reads systemRetryColumn; no retry is nil.
func decodeSystemRetry(raw sql.NullString) (*generation.SystemRetry, error) {
	if !raw.Valid {
		return nil, nil
	}
	var stored struct {
		Retries int                 `json:"retries"`
		Failure *generation.Failure `json:"failure"`
	}
	if err := json.Unmarshal([]byte(raw.String), &stored); err != nil {
		return nil, fmt.Errorf("解析系统自动重试记录: %w", err)
	}
	if stored.Retries == 0 {
		return nil, nil
	}
	return &generation.SystemRetry{Attempt: stored.Retries + 1, LastFailure: stored.Failure}, nil
}
