package generationtool

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

type groupReplayThreeViews struct{ views []GroupView }

func (f groupReplayThreeViews) ModelSource(context.Context, string, string, string) (ModelSource, bool, error) {
	return ModelSource{}, false, nil
}

func (f groupReplayThreeViews) GroupViews(_ context.Context, owner, session, runID string) ([]GroupView, error) {
	if owner != "owner-a" || session != "session-a" || runID != "run-1" {
		return nil, ErrThreeViewGroupNotFound
	}
	return f.views, nil
}

func (f groupReplayThreeViews) Groups(context.Context, string, string) ([]chat.ThreeViewGroupFact, error) {
	return nil, nil
}

// #813 review: a labelled multiview Offering run on a group that still holds a
// view it does not take (a legacy "side") froze only the views it kept. The
// prompt-report replay must rebuild that same filtered list, or the counts
// differ and the report is lost on resume.
func TestPromptReplayOfAGroupKeepsOnlyTheViewsTheOfferingTook(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	var tool catalog.ChatToolSchema
	for _, candidate := range application.Chat.Tools {
		if candidate.Name == application.Chat.ThreeView.Multiview.Tool {
			tool = candidate
		}
	}
	offering, found := product.Get("tripo/tripo-v3.1-multiview/image-to-3d")
	if tool.Name == "" || !found {
		t.Fatal("the shipped multiview tool or Tripo multiview Offering is missing")
	}
	executor := &Executor{
		chat:       application.Chat,
		inputAsset: application.Runtime.HTTP.Routes.AssetItem,
		threeViews: groupReplayThreeViews{views: []GroupView{
			{View: "front", TaskID: "task-front", AssetID: "asset-front"},
			{View: "left", TaskID: "task-left", AssetID: "asset-left"},
			{View: "side", TaskID: "task-side", AssetID: "asset-side"},
		}},
	}
	group := application.Chat.ThreeView.Multiview.GroupArgument
	arguments := map[string]json.RawMessage{group: json.RawMessage(`"run-1"`)}
	command := chat.ToolCommand{
		OwnerID: "owner-a", SessionID: "session-a", Tool: tool,
		Call: agents.ToolCall{ID: "call-views", Name: tool.Name, Arguments: []byte(`{"` + group + `":"run-1"}`)},
	}
	urls, _, ok := executor.replayReferenceURLs(context.Background(), command, offering, arguments, 2, true)
	if !ok {
		t.Fatal("the replay must rebuild the two views the first submission froze")
	}
	want := []string{executor.assetURL("task-front", "asset-front"), executor.assetURL("task-left", "asset-left")}
	if !reflect.DeepEqual(urls, want) {
		t.Fatalf("replayed references = %v, want %v (the side view left out)", urls, want)
	}
}
