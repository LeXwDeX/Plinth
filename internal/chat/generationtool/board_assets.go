package generationtool

import (
	"encoding/json"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// boardAssets names the resolved references of this call that came from the
// board (#1214). urls and assets are the final references in the same order,
// so a picture the step dropped or replaced (a model limit, a three-view side)
// is never recorded.
func (executor *Executor) boardAssets(command chat.ToolCommand, arguments map[string]json.RawMessage,
	urls []string, assets []generation.AssetID) []generation.AssetID {
	tokens, err := executor.handleTokens(command, arguments, executor.chat.Context.ReferenceHandlesArgument)
	if err != nil {
		return nil
	}
	return chat.BoardAssets(chat.BoardPictureURLs(executor.chat.CanvasLayers, command, tokens), urls, assets)
}
