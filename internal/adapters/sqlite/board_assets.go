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
// Task binds the two; both rows are filtered by the owner.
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
		if err := r.boardAssetsOf(ctx, args, len(batch), result); err != nil {
			return nil, err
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

func (r *Repository) boardAssetsOf(ctx context.Context, args []any, count int, result map[generation.TaskID][]generation.AssetID) error {
	rows, err := r.db.QueryContext(ctx, boardAssetsSQL(count), args...)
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
