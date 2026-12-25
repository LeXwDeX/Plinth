package lineage

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// failingBoardTasks answers every read of the chain except the board marks.
type failingBoardTasks struct {
	*fakeTasks
	fail func() error
}

func (f failingBoardTasks) BoardAssets(context.Context, generation.OwnerID, []generation.TaskID) (map[generation.TaskID][]generation.AssetID, error) {
	return nil, f.fail()
}

// #1264: a mark only words where a picture came from, so failing to read the
// marks must not take the version chain away. Both reads answer the chain
// without marks and hand the caller the reason to log. A read that ended with
// its request, and every other failed read, still fails.
func TestChainAnswersWithoutMarksWhenTheirReadFails1264(t *testing.T) {
	unreadable := errors.New("board marks unreadable")
	reads := map[string]func(context.Context, *Service) (Graph, error){
		"page": func(ctx context.Context, svc *Service) (Graph, error) {
			return svc.SessionPage(ctx, "owner-a", "session-1", "", 50)
		},
		"session": func(ctx context.Context, svc *Service) (Graph, error) {
			return svc.Session(ctx, "owner-a", "session-1")
		},
	}
	build := func(tasks *fakeTasks, fail func() error) *Service {
		svc, err := New(failingBoardTasks{fakeTasks: tasks, fail: fail}, nil, fakeInputs{"layer-1": upload("layer-1", "h-layer")}, Config{MaxTasks: 50})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	chain := func() *fakeTasks {
		return &fakeTasks{tasks: []generation.Task{task("mdl-1", 0, modelOffering, input(t, map[string]any{"image": "layer-1"}), modelAsset("mdl-1-a", "h-mdl"))}}
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			graph, err := read(context.Background(), build(chain(), func() error { return unreadable }))
			if err != nil || !errors.Is(graph.BoardMarksError, unreadable) {
				t.Fatalf("err = %v, reported = %v", err, graph.BoardMarksError)
			}
			if got, want := inputsOf(t, graph, "mdl-1"), []Input{{AssetID: "layer-1", Source: InputUpload}}; !reflect.DeepEqual(got, want) || len(graph.Edges) != 1 {
				t.Fatalf("inputs = %+v, want %+v; edges = %+v", got, want, graph.Edges)
			}

			// The driver may word the interruption its own way.
			ctx, cancel := context.WithCancel(context.Background())
			if _, err := read(ctx, build(chain(), func() error { cancel(); return errors.New("interrupted") })); !errors.Is(err, context.Canceled) {
				t.Fatalf("a canceled request answered %v", err)
			}
			wrapped := &generation.Error{Code: generation.ErrUnavailable, Operation: "board_assets", Cause: context.Canceled}
			if _, err := read(context.Background(), build(chain(), func() error { return wrapped })); !errors.Is(err, context.Canceled) {
				t.Fatalf("a canceled read answered %v", err)
			}

			broken := chain()
			broken.err = errors.New("tasks unreadable")
			if _, err := read(context.Background(), build(broken, func() error { return nil })); err == nil || !strings.Contains(err.Error(), "tasks unreadable") {
				t.Fatalf("a failed task read answered %v", err)
			}
		})
	}
}

// halfReadTasks answers the board marks and fails who started the tasks.
type halfReadTasks struct {
	*fakeTasks
	fail error
}

func (h halfReadTasks) BoardAssets(context.Context, generation.OwnerID, []generation.TaskID) (map[generation.TaskID][]generation.AssetID, error) {
	return map[generation.TaskID][]generation.AssetID{"mdl-1": {"layer-1"}}, nil
}

func (h halfReadTasks) PersonTasks(context.Context, generation.OwnerID, []generation.TaskID) (map[generation.TaskID]bool, error) {
	return map[generation.TaskID]bool{"mdl-1": true}, h.fail
}

// #1430: who started a task is read like the board marks: a failure keeps the
// chain and the marks that were read, and is handed to the caller to log.
func TestChainAnswersWhenWhoStartedATaskIsUnreadable1430(t *testing.T) {
	for _, unreadable := range []error{nil, errors.New("grants unreadable")} {
		tasks := &fakeTasks{tasks: []generation.Task{task("mdl-1", 0, modelOffering, input(t, map[string]any{"image": "layer-1"}), modelAsset("mdl-1-a", "h-mdl"))}}
		svc, err := New(halfReadTasks{fakeTasks: tasks, fail: unreadable}, nil, fakeInputs{"layer-1": upload("layer-1", "h-layer")}, Config{MaxTasks: 50})
		if err != nil {
			t.Fatal(err)
		}
		graph, err := svc.Session(context.Background(), "owner-a", "session-1")
		if err != nil || !errors.Is(graph.BoardMarksError, unreadable) {
			t.Fatalf("err = %v, reported = %v, want %v", err, graph.BoardMarksError, unreadable)
		}
		if got := inputsOf(t, graph, "mdl-1"); len(got) != 1 || !got[0].Board {
			t.Fatalf("the board mark is lost: %+v", got)
		}
		for _, node := range graph.Nodes {
			if node.StartedByPerson != (unreadable == nil && node.TaskID == "mdl-1") {
				t.Fatalf("with %v the chain says %+v", unreadable, node)
			}
		}
	}
}
