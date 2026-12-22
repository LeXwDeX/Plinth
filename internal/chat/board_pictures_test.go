package chat_test

import (
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1214: a picture came from the board when the call named it by @canvasN or
// when it is the flattened board of a canvas turn; one that merely also lies
// on the board did not.
func TestBoardPictureURLsComeFromFrozenFactsOnly1214(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	layers := loaded.Application().Chat.CanvasLayers
	picture := func(url, role string) chat.Attachment {
		return chat.Attachment{Kind: chat.AttachmentKindImage, Role: role, URL: url}
	}
	command := chat.ToolCommand{
		History: []chat.Message{{ImageURLs: []string{"/board", "/upload"}, Attachments: []chat.Attachment{
			{Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleCanvas, ImageSlot: 1},
			{Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 2},
		}}},
		Options: chat.TurnOptions{Selection: []chat.Attachment{picture("/selected-board", chat.AttachmentRoleCanvas), picture("/selected", chat.AttachmentRoleGenerated)},
			CanvasContext: &chat.CanvasContext{Total: 2, Layers: []chat.CanvasLayerContext{
				{ID: "n1", Type: "image", Handle: "@canvas1", Picture: &chat.Attachment{Kind: "image", URL: "/layer"}},
				{ID: "n2", Type: "image", Handle: "@canvas2", Picture: &chat.Attachment{Kind: "image", URL: "/upload"}},
			}}},
	}
	board := chat.BoardPictureURLs(layers, command, []string{"@canvas1", "@img2", "@canvas9"})
	if want := map[string]bool{"/board": true, "/selected-board": true, "/layer": true}; !reflect.DeepEqual(board, want) {
		t.Fatalf("board = %v, want %v", board, want)
	}
	assets := chat.BoardAssets(board, []string{"/upload", "/layer", "/layer"}, []generation.AssetID{"in-1", "in-2", "in-2"})
	if !reflect.DeepEqual(assets, []generation.AssetID{"in-2"}) {
		t.Fatalf("assets = %v", assets)
	}
	if got := chat.BoardAssets(board, []string{"/layer"}, []generation.AssetID{"a", "b"}); got != nil {
		t.Fatalf("no one-to-one order, no claim: %v", got)
	}
	if got := chat.BoardPictureURLs(layers, chat.ToolCommand{}, []string{"@img1"}); got != nil {
		t.Fatalf("no board, no set: %v", got)
	}
}
