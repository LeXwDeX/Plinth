package generationtool_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1214: a step approved automatically has no card, so the picture an @canvasN
// handle resolved to is recorded on the frozen input when it is submitted; the
// handle itself means nothing after this turn. The same picture sent by the
// person without the board is recorded as nothing.
func TestAutomaticStepFreezesWhichReferenceCameFromTheBoard1214(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		arguments string
		change    func(command *chat.ToolCommand, url string)
		board     bool
	}{
		"board layer": {arguments: `{"reference_handles":["@canvas1"]}`, board: true},
		"flattened board of a canvas turn": {arguments: `{}`, board: true, change: func(command *chat.ToolCommand, url string) {
			command.History[0].Attachments = []chat.Attachment{{Handle: "@img1", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleCanvas, ImageSlot: 1}}
		}},
		"plain upload that also lies on the board": {arguments: `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			executor, command, gateway, repo := splatAgentHarness(t, "auto")
			url := command.History[0].ImageURLs[0]
			command.Call.Arguments = json.RawMessage(test.arguments)
			command.Options.CanvasContext = &chat.CanvasContext{Total: 1, Layers: []chat.CanvasLayerContext{
				{ID: "n1", Type: "image", Handle: "@canvas1", Picture: &chat.Attachment{Kind: chat.AttachmentKindImage, URL: url}}}}
			if test.change != nil {
				test.change(&command, url)
			}
			if result, err := executor.Execute(ctx, command, nil); err != nil || gateway.submitCount != 1 {
				t.Fatalf("submits=%d result=%+v err=%v", gateway.submitCount, result, err)
			}
			op, err := repo.LoadAgentOperation(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID, command.Call.ID)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := repo.GetPreparedInput(ctx, "owner-a", op.PreparedInputID)
			if err != nil {
				t.Fatal(err)
			}
			var want []generation.AssetID
			if test.board {
				want = []generation.AssetID{generation.AssetID(strings.TrimPrefix(url, "/inputs/"))}
			}
			if !reflect.DeepEqual(prepared.BoardAssets, want) {
				t.Fatalf("board assets = %v, want %v", prepared.BoardAssets, want)
			}
		})
	}
}
