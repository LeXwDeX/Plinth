package agenttools

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1214: a three-view run made from a board layer freezes that on its steps,
// so its views say where their picture came from.
func TestThreeViewRunKeepsThatItsSourceCameFromTheBoard1214(t *testing.T) {
	for _, board := range []bool{true, false} {
		ctx := context.Background()
		executor, gateway, _, command, _ := threeViewHarnessFixture(t)
		loaded, err := catalog.LoadDefault()
		if err != nil {
			t.Fatal(err)
		}
		executor.canvasLayers, executor.context = loaded.Application().Chat.CanvasLayers, loaded.Application().Chat.Context
		command.Options.CanvasContext = &chat.CanvasContext{Total: 1, Layers: []chat.CanvasLayerContext{
			{ID: "n1", Type: "image", Handle: "@canvas1", Picture: &chat.Attachment{Kind: chat.AttachmentKindImage, URL: "source-image"}}}}
		var want []generation.AssetID
		if board {
			command.Call.Arguments = json.RawMessage(`{"reference_handles":["@canvas1"]}`)
			want = []generation.AssetID{"source"}
		}
		if result, err := executor.Execute(ctx, command, nil); err != nil || gateway.prepares != 1 {
			t.Fatalf("prepare %+v %v", result, err)
		}
		run, _, _, err := executor.existingThreeView(ctx, command)
		if err != nil || run.Steps[0].Spec.SourceFromBoard != board {
			t.Fatalf("board=%v run = %+v err=%v", board, run.Steps, err)
		}
		prepared, err := gateway.repo.GetPreparedInput(ctx, "owner", "prepared")
		if err != nil || !reflect.DeepEqual(prepared.BoardAssets, want) {
			t.Fatalf("board assets = %v, want %v (%v)", prepared.BoardAssets, want, err)
		}
	}
}
