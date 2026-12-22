package sqlite

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

var _ generation.BoardAssetsReader = (*Repository)(nil)

// boardAssetsBatch keeps one read well below SQLite's variable limit.
const boardAssetsBatch = 200

// BoardAssets reads, for owner's listed Tasks, the board assets recorded on
// the prepared input each was admitted from (#1214). The grant that admitted a
// Task binds the two; both rows are filtered by the owner. A refetch (#295) has
// no grant of its own and copies its source Task's input, so it answers what
// the source's prepared input recorded.
func (r *Repository) BoardAssets(ctx context.Context, owner generation.OwnerID, ids []generation.TaskID) (map[generation.TaskID][]generation.AssetID, error) {
	result := map[generation.TaskID][]generation.AssetID{}
	if owner == "" {
		return result, nil
	}
	for start := 0; start < len(ids); start += boardAssetsBatch {
		batch := ids[start:min(start+boardAssetsBatch, len(ids))]
		args := []any{owner, owner}
		for _, id := range batch {
			args = append(args, id)
		}
		for _, query := range []string{boardAssetsSQL(len(batch)), refetchBoardAssetsSQL(len(batch))} {
			if err := r.boardAssetsOf(ctx, query, args, result); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

// boardAssetsSQL starts from the listed Tasks through the unique index of
// task_id. The unary plus keeps the owner filter from choosing the index: with
// more than a few Tasks SQLite would read every grant the owner ever had, and
// grants are never deleted.
func boardAssetsSQL(count int) string {
	return `SELECT grants.task_id, json_extract(prepared.payload_json, '$.board_assets')
		FROM execution_grants grants JOIN generation_prepared_inputs prepared ON prepared.id = grants.prepared_input_id
		WHERE +grants.owner_id = ? AND prepared.owner_id = ? AND grants.status = 'bound'
		AND grants.task_id IN (` + queryPlaceholders(count) + `)
		AND json_type(prepared.payload_json, '$.board_assets') = 'array'`
}

// refetchBoardAssetsSQL is the same read for the listed Tasks that are a
// refetch, through the grant of the Task each one reads again.
func refetchBoardAssetsSQL(count int) string {
	return `SELECT refetch.task_id, json_extract(prepared.payload_json, '$.board_assets')
		FROM generation_upstream_refetches refetch
		JOIN execution_grants grants ON grants.task_id = refetch.source_task_id AND +grants.owner_id = refetch.owner_id
		JOIN generation_prepared_inputs prepared ON prepared.id = grants.prepared_input_id
		WHERE +refetch.owner_id = ? AND prepared.owner_id = ? AND grants.status = 'bound'
		AND refetch.task_id IN (` + queryPlaceholders(count) + `)
		AND json_type(prepared.payload_json, '$.board_assets') = 'array'`
}

func (r *Repository) boardAssetsOf(ctx context.Context, query string, args []any, result map[generation.TaskID][]generation.AssetID) error {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("read board assets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, encoded string
		if err := rows.Scan(&id, &encoded); err != nil {
			return err
		}
		var assets []generation.AssetID
		if err := json.Unmarshal([]byte(encoded), &assets); err != nil {
			return fmt.Errorf("decode board assets: %w", err)
		}
		if len(assets) > 0 {
			result[generation.TaskID(id)] = assets
		}
	}
	return rows.Err()
}
