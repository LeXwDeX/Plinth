package chat

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// BoardPictureURLs is the set of picture URLs of one tool call that came from
// the board (#1214): the layers its @canvasN tokens name in the snapshot
// frozen with the turn (#709), and the flattened board of a canvas turn
// (AttachmentRoleCanvas, #272). A picture that merely also lies on the board
// is not in it: the call named it as a picture of the conversation. Nil when
// there is none.
func BoardPictureURLs(schema catalog.ChatCanvasLayersSchema, command ToolCommand, tokens []string) map[string]bool {
	var urls map[string]bool
	add := func(url string) {
		if url == "" {
			return
		}
		if urls == nil {
			urls = map[string]bool{}
		}
		urls[url] = true
	}
	for _, token := range tokens {
		if picture, matched, err := ResolveCanvasHandle(schema, command.Options, token); matched && err == nil {
			add(picture.URL)
		}
	}
	for _, message := range command.ReferenceHistory() {
		for _, attachment := range message.Attachments {
			if attachment.Kind == AttachmentKindImage && attachment.Role == AttachmentRoleCanvas {
				add(AttachmentURL(message, attachment))
			}
		}
	}
	for _, attachment := range command.Options.Selection {
		if attachment.Kind == AttachmentKindImage && attachment.Role == AttachmentRoleCanvas {
			add(attachment.URL)
		}
	}
	return urls
}

// BoardAssets keeps the assets whose picture URL came from the board. urls and
// assets are parallel, as a reference resolver answers them; without that
// one-to-one correspondence nothing is claimed. Each asset is named once.
func BoardAssets[ID ~string](board map[string]bool, urls []string, assets []ID) []ID {
	if len(board) == 0 || len(urls) != len(assets) {
		return nil
	}
	var kept []ID
	for index, url := range urls {
		if board[url] && !slices.Contains(kept, assets[index]) {
			kept = append(kept, assets[index])
		}
	}
	return kept
}
