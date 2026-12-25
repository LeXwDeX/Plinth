package lineage

import (
	"context"
	"errors"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/listcrop"
)

// Input sources say what a step's input picture is.
const (
	// InputTask is a picture a task of the session made. TaskID names that
	// task when it is certain, and is empty for a copy whose bytes several
	// versions have.
	InputTask    = "task"
	InputUpload  = "upload"
	InputCapture = "capture"
	InputCrop    = "crop"
	// InputUnknown is an owned picture whose origin the session cannot tell.
	InputUnknown = "unknown"
)

// Input is one picture a step used (#1214), read from the step's frozen input.
// AssetID is an asset of TaskID when that is set, else an asset the owner holds
// (an upload, a screenshot, a copy). Board says the picture was taken from the
// board, as the step's prepared input recorded it; Source then still says what
// the picture is. A mask and a model file are not listed.
type Input struct {
	AssetID string
	TaskID  string
	Source  string
	Board   bool
}

// loadBoardAssets reads which input assets of tasks came from the board. A
// Tasks source that does not know, and a task without the fact, mark nothing.
func (s *Service) loadBoardAssets(ctx context.Context, owner string, tasks []generation.Task) (map[string]map[string]bool, error) {
	reader, ok := s.tasks.(generation.BoardAssetsReader)
	if !ok || len(tasks) == 0 {
		return nil, nil
	}
	ids := make([]generation.TaskID, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	found, err := reader.BoardAssets(ctx, generation.OwnerID(owner), ids)
	if err != nil {
		return nil, err
	}
	result := make(map[string]map[string]bool, len(found))
	for task, assets := range found {
		set := make(map[string]bool, len(assets))
		for _, asset := range assets {
			set[string(asset)] = true
		}
		result[string(task)] = set
	}
	return result, nil
}

// loadPersonTasks reads which of tasks the person started themselves (#1430).
// A Tasks source that does not know, and an older task, mark nothing.
func (s *Service) loadPersonTasks(ctx context.Context, owner string, tasks []generation.Task) (map[generation.TaskID]bool, error) {
	reader, ok := s.tasks.(generation.PersonTasksReader)
	if !ok || len(tasks) == 0 {
		return nil, nil
	}
	ids := make([]generation.TaskID, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	found, err := reader.PersonTasks(ctx, generation.OwnerID(owner), ids)
	if err != nil {
		return nil, err
	}
	return found, nil
}

// addBoardMarks puts the board marks of tasks on b, and who started them
// (#1430). A mark only words where a picture came from, so a failed read
// (failed) leaves the chain without that mark instead of without an answer
// (#1264). A read that ended because the request did is returned as err, like
// every other read.
func (s *Service) addBoardMarks(ctx context.Context, owner string, b *builder, tasks []generation.Task) (failed, err error) {
	var boardFailed, personFailed error
	b.boardAssets, boardFailed = s.loadBoardAssets(ctx, owner, tasks)
	b.personTasks, personFailed = s.loadPersonTasks(ctx, owner, tasks)
	failed = errors.Join(boardFailed, personFailed)
	if failed == nil {
		return nil, nil
	}
	if ended := ctx.Err(); ended != nil {
		return nil, ended
	}
	if errors.Is(failed, context.Canceled) || errors.Is(failed, context.DeadlineExceeded) {
		return nil, failed
	}
	return failed, nil
}

// addStepInput records the picture a resolved reference stands for on its
// step. It follows the edge the chain already decided, so a step's picture and
// its connector never name two sources.
func (b *builder) addStepInput(reference reference, edge Edge, inputs map[generation.AssetID]generation.InputAsset) {
	if reference.uploadedModel {
		return
	}
	input, ok := b.stepInput(reference, edge, inputs)
	if !ok {
		return
	}
	input.Board = b.fromBoard(reference.child, reference.assetID)
	for index, listed := range b.stepInputs[reference.child] {
		if listed.AssetID == input.AssetID && listed.TaskID == input.TaskID {
			b.stepInputs[reference.child][index].Board = listed.Board || input.Board
			return
		}
	}
	if b.stepInputs == nil {
		b.stepInputs = map[string][]Input{}
	}
	b.stepInputs[reference.child] = append(b.stepInputs[reference.child], input)
}

func (b *builder) stepInput(reference reference, edge Edge, inputs map[generation.AssetID]generation.InputAsset) (Input, bool) {
	if parent, ok := b.byTask[edge.From]; ok {
		asset, ok := taskPicture(parent, edge.AssetID)
		return Input{AssetID: asset, TaskID: edge.From, Source: InputTask}, ok
	}
	if reference.assetID == "" {
		return Input{}, false // a task of another session: nothing of it is named
	}
	origin := b.origin(reference.assetID)
	if record, ok := b.captureBy[origin]; ok {
		return Input{AssetID: record.ScreenshotAssetID, Source: InputCapture}, true
	}
	// Only an input asset loaded for this owner is ever named. A result of a
	// task that is not in the session has a TaskID: it is not listed, and the
	// input asset route could not open it.
	asset, ok := inputs[generation.AssetID(origin)]
	if !ok || asset.TaskID != "" || !strings.HasPrefix(strings.ToLower(asset.MediaType), "image/") {
		return Input{}, false
	}
	source := InputUnknown
	switch {
	case asset.AssetType == listcrop.CropAssetType:
		source = InputCrop
	case edge.Evidence != EvidenceUnknown:
		source = InputUpload
	case asset.SHA256 != "" && len(b.sourceTasks(asset.SHA256, reference)) > 0:
		source = InputTask
	}
	return Input{AssetID: origin, Source: source}, true
}

// taskPicture is the stored picture a reference to a task means: the named
// asset, or the task's only picture when the reference names just the task.
func taskPicture(task generation.Task, asset string) (string, bool) {
	picture := ""
	for _, candidate := range task.Assets {
		if asset == "" && candidate.Role == "model" {
			return "", false // the step used the model, not its preview
		}
		if candidate.StorageKey == "" || !strings.HasPrefix(strings.ToLower(candidate.MediaType), "image/") {
			continue
		}
		if string(candidate.ID) == asset {
			return asset, true
		}
		if asset == "" && candidate.Role == "image" {
			if picture != "" {
				return "", false
			}
			picture = string(candidate.ID)
		}
	}
	return picture, picture != ""
}

// fromBoard follows a frozen asset through its fitted copies (#276): the board
// fact names the asset as it was before the kernel fitted it.
func (b *builder) fromBoard(task, asset string) bool {
	board := b.boardAssets[task]
	if len(board) == 0 || asset == "" {
		return false
	}
	for range maxDerivationDepth + 1 {
		if board[asset] {
			return true
		}
		source, ok := b.derivedFrom[asset]
		if !ok || source == "" || source == asset {
			return false
		}
		asset = source
	}
	return false
}

func (b *builder) attachStepInputs() {
	for index := range b.nodes {
		if b.nodes[index].Kind == KindTask {
			b.nodes[index].Inputs = b.stepInputs[b.nodes[index].TaskID]
		}
	}
}
