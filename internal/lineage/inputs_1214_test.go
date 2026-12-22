package lineage

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/capture"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/listcrop"
)

// boardTasks also answers which input assets came from the board, like the
// generation kernel does (generation.BoardAssetsReader).
type boardTasks struct {
	*fakeTasks
	board map[generation.TaskID][]generation.AssetID
	owner generation.OwnerID
}

func (f *boardTasks) BoardAssets(_ context.Context, owner generation.OwnerID, ids []generation.TaskID) (map[generation.TaskID][]generation.AssetID, error) {
	f.owner = owner
	result := map[generation.TaskID][]generation.AssetID{}
	for _, id := range ids {
		if assets := f.board[id]; len(assets) > 0 {
			result[id] = assets
		}
	}
	return result, nil
}

func inputsOf(t *testing.T, graph Graph, id string) []Input {
	t.Helper()
	node, ok := nodeOf(graph, id)
	if !ok {
		t.Fatalf("no node %s in %+v", id, graph.Nodes)
	}
	return node.Inputs
}

func upload(id, hash string) generation.InputAsset {
	return generation.InputAsset{ID: generation.AssetID(id), OwnerID: "owner-a", AssetType: "image", MediaType: "image/png", SHA256: hash}
}

// #1214: in automatic approval nobody sees a card, so the chain says which
// pictures a step used, what each is and whether it came from the board, from
// the moment the step is submitted. Read again it says the same.
func TestStepInputsNameEachPictureAndItsBoardMark1214(t *testing.T) {
	running := task("mdl-run", 9, modelOffering, input(t, map[string]any{"image": "layer-1"}))
	running.State = generation.TaskRunning
	tasks := []generation.Task{
		task("img-1", 0, imageOffering, input(t, map[string]any{"prompt": "a fox"}), imageAsset("img-1-a", "h-img1")),
		task("mdl-0", 1, modelOffering, input(t, map[string]any{"image": "img-1-a"}), modelAsset("mdl-0-a", "h-mdl0")),
		// A copy of the version (from the board), a screenshot, a crop, an upload; the mask is no source picture.
		task("img-2", 5, imageOffering, input(t, map[string]any{
			"reference_images": []string{"copy-1", "shot-1", "crop-1", "up-1"}, "mask": "mask-1",
		}), imageAsset("img-2-a", "h-img2")),
		running,
	}
	records := []capture.Record{{Command: capture.Command{ID: "cap-1", OwnerID: "owner-a", SessionID: "session-1",
		SourceTaskID: "mdl-0", ModelAssetID: "mdl-0-a", ScreenshotAssetID: "shot-1"}, CreatedAt: start.Add(2 * time.Minute)}}
	crop := upload("crop-1", "h-crop")
	crop.AssetType = listcrop.CropAssetType
	inputs := fakeInputs{"copy-1": upload("copy-1", "h-img1"), "shot-1": upload("shot-1", "h-shot"), "crop-1": crop,
		"up-1": upload("up-1", "h-up"), "mask-1": upload("mask-1", "h-mask"), "layer-1": upload("layer-1", "h-layer")}
	source := &boardTasks{fakeTasks: &fakeTasks{tasks: tasks},
		board: map[generation.TaskID][]generation.AssetID{"img-2": {"copy-1"}, "mdl-run": {"layer-1"}}}
	svc, err := New(source, fakeCaptures{records: records}, inputs, Config{MaxTasks: 50})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		graph := pageOf(t, svc)
		if got := inputsOf(t, graph, "img-1"); got != nil {
			t.Fatalf("a text step uses no picture: %+v", got)
		}
		if got, want := inputsOf(t, graph, "mdl-0"), []Input{{AssetID: "img-1-a", TaskID: "img-1", Source: InputTask}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("mdl-0 = %+v, want %+v", got, want)
		}
		want := []Input{
			{AssetID: "img-1-a", TaskID: "img-1", Source: InputTask, Board: true},
			{AssetID: "shot-1", Source: InputCapture},
			{AssetID: "crop-1", Source: InputCrop},
			{AssetID: "up-1", Source: InputUpload},
		}
		if got := inputsOf(t, graph, "img-2"); !reflect.DeepEqual(got, want) {
			t.Fatalf("img-2 = %+v, want %+v", got, want)
		}
		if got, want := inputsOf(t, graph, "mdl-run"), []Input{{AssetID: "layer-1", Source: InputUpload, Board: true}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("running step = %+v, want %+v", got, want)
		}
	}
	if source.owner != "owner-a" {
		t.Fatalf("the board fact was read as %q", source.owner)
	}
}

// The kernel may freeze a fitted copy (#276); the board fact names the asset
// before fitting, and the copy still carries it.
func TestStepInputKeepsTheBoardMarkThroughAFittedCopy1214(t *testing.T) {
	inputs := derivingInputs{fakeInputs: fakeInputs{"fit-1": upload("fit-1", "h-fit"), "layer-1": upload("layer-1", "h-layer")},
		derived: map[generation.AssetID]generation.InputAssetDerivation{"fit-1": {SourceAssetID: "layer-1"}}}
	svc, err := New(&boardTasks{fakeTasks: &fakeTasks{tasks: []generation.Task{
		task("mdl-1", 0, modelOffering, input(t, map[string]any{"image": "fit-1"}), modelAsset("mdl-1-a", "h-mdl"))}},
		board: map[generation.TaskID][]generation.AssetID{"mdl-1": {"layer-1"}}}, nil, inputs, Config{MaxTasks: 50})
	if err != nil {
		t.Fatal(err)
	}
	want := []Input{{AssetID: "layer-1", Source: InputUpload, Board: true}}
	if got := inputsOf(t, pageOf(t, svc), "mdl-1"); !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs = %+v, want %+v", got, want)
	}
}

// A chain whose Tasks source records no board fact (or a task from before it)
// shows the picture without a mark; another owner's asset is not shown at all,
// and a copy of an ambiguous version is a conversation picture, not a guess.
func TestStepInputsWithoutAFactOrAnOwnedAsset1214(t *testing.T) {
	foreign := upload("theirs", "h-theirs")
	foreign.OwnerID = "owner-b"
	// A result of a task of another session of the same owner.
	elsewhere := generation.InputAsset{ID: "other-a", OwnerID: "owner-a", MediaType: "image/png", SHA256: "h-other",
		Role: "image", TaskID: "other-task", SessionID: "session-2"}
	graph := pageOf(t, service(t, []generation.Task{
		task("img-1", 0, imageOffering, input(t, map[string]any{}), imageAsset("img-1-a", "same")),
		task("img-2", 1, imageOffering, input(t, map[string]any{}), imageAsset("img-2-a", "same")),
		task("mdl-old", 2, modelOffering, input(t, map[string]any{"image": "up-1"}), modelAsset("mdl-old-a", "h1")),
		task("mdl-foreign", 3, modelOffering, input(t, map[string]any{"image": "theirs"}), modelAsset("mdl-foreign-a", "h2")),
		task("mdl-copy", 4, modelOffering, input(t, map[string]any{"image": "copy"}), modelAsset("mdl-copy-a", "h3")),
		task("tex", 5, processOffering, input(t, map[string]any{"source_task": "mdl-old"}), modelAsset("tex-a", "h4")),
		task("mdl-elsewhere", 6, modelOffering, input(t, map[string]any{"image": "other-a"}), modelAsset("mdl-elsewhere-a", "h5")),
	}, nil, fakeInputs{"other-a": elsewhere, "up-1": upload("up-1", "h-up"), "theirs": foreign, "copy": upload("copy", "same")}))
	for id, want := range map[string][]Input{
		"mdl-old": {{AssetID: "up-1", Source: InputUpload}}, "mdl-foreign": nil, "mdl-elsewhere": nil,
		"mdl-copy": {{AssetID: "copy", Source: InputTask}}, "tex": nil,
	} {
		if got := inputsOf(t, graph, id); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s = %+v, want %+v", id, got, want)
		}
	}
}
