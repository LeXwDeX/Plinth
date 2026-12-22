package generation

import "context"

// BoardAssetsReader is implemented by the durable repository: for each listed
// Task of owner, the input assets its frozen input took from the board
// (PreparedInput.BoardAssets, #1214). A Task without any is left out.
type BoardAssetsReader interface {
	BoardAssets(ctx context.Context, owner OwnerID, ids []TaskID) (map[TaskID][]AssetID, error)
}

// BoardAssets reads which input assets of owner's Tasks came from the board.
// A repository that does not record it, and a Task admitted before the fact
// was recorded, answer nothing: the caller shows no mark and never guesses.
func (m *Module) BoardAssets(ctx context.Context, owner OwnerID, ids []TaskID) (map[TaskID][]AssetID, error) {
	reader, ok := m.repository.(BoardAssetsReader)
	if !ok || owner == "" || len(ids) == 0 {
		return nil, nil
	}
	assets, err := reader.BoardAssets(ctx, owner, ids)
	if err != nil {
		return nil, mapRepositoryError("board_assets", err)
	}
	return assets, nil
}
