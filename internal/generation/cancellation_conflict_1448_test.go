package generation_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// racingRepo1448 lets a background write win right before each of the first
// writes of a cancellation.
type racingRepo1448 struct {
	generation.Repository
	races   int
	commits int
	write   func()
}

func (r *racingRepo1448) Commit(ctx context.Context, commit generation.Commit) error {
	if len(commit.Events) > 0 && commit.Events[0].Type == "task.canceled" {
		r.commits++
		if r.commits <= r.races {
			r.write()
		}
	}
	return r.Repository.Commit(ctx, commit)
}

func startedCancellation1448(t *testing.T, races int) (*generation.Module, *racingRepo1448, *cancelAdapter, *harness, generation.TaskID) {
	t.Helper()
	adapter := &cancelAdapter{}
	h := newHarness(t, adapter, nil)
	repo := &racingRepo1448{Repository: h.repository, races: races}
	m := remediationModuleWithClock(t, h, repo, adapter, h.clock)
	id := submitRemediation(t, m, h.repository, h.clock, "fast")
	h.clock.Advance(time.Second)
	if n, err := m.ReconcileOnce(context.Background(), generation.CoordinatorConfig{}); err != nil || n != 1 {
		t.Fatalf("reconcile = %d, %v", n, err)
	}
	return m, repo, adapter, h, id
}

func (r *racingRepo1448) background(t *testing.T, h *harness, id generation.TaskID, change func(*generation.Task)) {
	r.write = func() {
		stored, err := h.repository.Load(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		task := stored.Task
		task.Version++
		change(&task)
		if err := h.repository.Commit(context.Background(), generation.Commit{ExpectedVersion: stored.Task.Version, Task: task}); err != nil {
			t.Fatal(err)
		}
	}
}

// One click cancels although background writes keep winning the race, and the
// provider is asked to cancel once.
func TestCancelSurvivesBackgroundWrites1448(t *testing.T) {
	t.Parallel()
	m, repo, adapter, h, id := startedCancellation1448(t, 3)
	repo.background(t, h, id, func(task *generation.Task) { task.Progress++ })
	task, err := m.Cancel(context.Background(), "audit", id)
	if err != nil || task.State != generation.TaskCanceled || adapter.calls.Load() != 1 || repo.commits != 4 {
		t.Fatalf("cancel = %s, %v; %d provider calls, %d commits", task.State, err, adapter.calls.Load(), repo.commits)
	}
}

// A Task that ended meanwhile is answered as it ended.
func TestCancelAnswersTheEndThatCameFirst1448(t *testing.T) {
	t.Parallel()
	m, repo, adapter, h, id := startedCancellation1448(t, 1)
	repo.background(t, h, id, func(task *generation.Task) {
		now := h.clock.Now()
		task.State, task.FinishedAt = generation.TaskFailed, &now
		task.Failure = &generation.Failure{Class: generation.FailureRejected, SafeDetail: "ended first"}
	})
	task, err := m.Cancel(context.Background(), "audit", id)
	if err != nil || task.State != generation.TaskFailed || task.Failure.SafeDetail != "ended first" || adapter.calls.Load() != 0 {
		t.Fatalf("cancel = %s %+v, %v; %d provider calls", task.State, task.Failure, err, adapter.calls.Load())
	}
}

// Losing every time ends with the conflict instead of going on forever.
func TestCancelGivesUpAfterBoundedConflicts1448(t *testing.T) {
	t.Parallel()
	m, repo, adapter, h, id := startedCancellation1448(t, 1000)
	repo.background(t, h, id, func(task *generation.Task) { task.Progress++ })
	if _, err := m.Cancel(context.Background(), "audit", id); !generation.IsCode(err, generation.ErrConflict) || adapter.calls.Load() != 0 || repo.commits > 20 {
		t.Fatalf("cancel = %v; %d provider calls, %d commits", err, adapter.calls.Load(), repo.commits)
	}
}
