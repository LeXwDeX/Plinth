package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// The chat call keeps the Task it started with (persistToolCallBinding only
// fills an empty binding), so after the consistency check had the front view
// redrawn, every replay and every Stop still names the first attempt's Task.
// These tests replay with that Task, as the orchestrator does; before the fix
// both answered a checkpoint conflict, the turn stopped going on after the
// redraw and could not be stopped either.

// startRedrawnFront runs the call until the front view, rejected once, is being
// drawn again. The returned command names the first attempt's Task.
func startRedrawnFront(t *testing.T, mode string) (*continuationFixture, func(chat.ToolCommand) (chat.ToolResult, error),
	func(chat.ToolCommand) (chat.ToolTaskIdentity, error), chat.ToolCommand, string) {
	t.Helper()
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, mode)
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	execute := func(command chat.ToolCommand) (chat.ToolResult, error) {
		return executor.Execute(ctx, command, func(chat.ToolObservation) error { return nil })
	}
	first, err := execute(command)
	if err == nil && first.Suspend { // the strict mode asks for the front view
		f.approveByPerson(t, f.toolRun(t).Steps[0].GrantRequestID)
		first, err = execute(command)
	}
	if err != nil || !first.AwaitTask || first.TaskID == "" {
		t.Fatalf("front: %+v err=%v", first, err)
	}
	command.BoundTaskID = first.TaskID
	f.rejectFront(t, first.TaskID)
	redraw, err := execute(command)
	if err != nil || !redraw.AwaitTask || redraw.TaskID == "" || redraw.TaskID == first.TaskID {
		t.Fatalf("redraw: %+v err=%v", redraw, err)
	}
	return f, execute, func(command chat.ToolCommand) (chat.ToolTaskIdentity, error) {
		return executor.TaskIdentityForCall(ctx, command)
	}, command, redraw.TaskID
}

func TestReplayAfterTheFrontRedrawGoesOnWithTheFirstTask(t *testing.T) {
	for _, mode := range []string{"auto", "manual"} {
		for arguments, views := range map[string][]string{
			`{"subject_type":"humanoid"}`:                      {"left", "back"},
			`{"subject_type":"humanoid","include_right":true}`: {"left", "back", "right"},
		} {
			t.Run(fmt.Sprintf("%s/%d views", mode, len(views)+1), func(t *testing.T) {
				f, execute, _, command, redraw := startRedrawnFront(t, mode)
				command.Call.Arguments = []byte(arguments)
				f.finish(t, redraw, "asset-front-redrawn")
				for _, view := range views {
					result, err := execute(command)
					if err != nil || !result.AwaitTask || result.TaskID == "" {
						t.Fatalf("%s: %+v err=%v, want the next view submitted", view, result, err)
					}
					f.finish(t, result.TaskID, "asset-"+view)
				}
				final, err := execute(command)
				if err != nil || final.AwaitTask || !strings.Contains(final.AgentContent, "completed") ||
					f.gateway.submits != len(views)+2 {
					t.Fatalf("final: %+v err=%v submits=%d, want one redraw and every view once", final, err, f.gateway.submits)
				}
			})
		}
	}
}

// A redraw the check refuses again ends the call with the exhausted text.
func TestReplayAfterTheFrontRedrawIsRejectedAgainEndsTheCall(t *testing.T) {
	f, execute, _, command, redraw := startRedrawnFront(t, "auto")
	f.finish(t, redraw, "asset-front-again")
	f.assets.bad["asset-front-again"] = continuationPicture(t, 64, 64, 0, 0, 40)
	final, err := execute(command)
	if err != nil || final.AwaitTask || !final.Failed || !strings.HasPrefix(final.AgentContent, "failed") || f.gateway.submits != 2 {
		t.Fatalf("final: %+v err=%v submits=%d", final, err, f.gateway.submits)
	}
}

func TestStopFindsTheFrontRedraw(t *testing.T) {
	f, _, identify, command, redraw := startRedrawnFront(t, "auto")
	run := f.toolRun(t)
	_, original, _ := skillrun.StepIdentityAt(run.ID, "front", 0)
	_, redrawn, _ := skillrun.StepIdentityAt(run.ID, "front", 1)
	inFlight := chat.ToolTaskIdentity{TaskID: redraw, IdempotencyKey: redrawn}

	// In flight: the redraw is what Stop cancels. A Stop that is tried again
	// carries the identity the first try froze; both attempts' are the run's.
	for _, key := range []string{"", original, redrawn} {
		command.FrozenIdempotencyKey = key
		if identity, err := identify(command); err != nil || identity != inFlight {
			t.Fatalf("stop with key %q = %+v err=%v, want %+v", key, identity, err, inFlight)
		}
	}
	command.FrozenIdempotencyKey = ""

	// Finished: the call's own Task, which has ended, so nothing is canceled.
	f.finish(t, redraw, "asset-front-redrawn")
	want := chat.ToolTaskIdentity{TaskID: command.BoundTaskID, IdempotencyKey: original}
	if identity, err := identify(command); err != nil || identity != want {
		t.Fatalf("stop after the redraw = %+v err=%v, want %+v", identity, err, want)
	}

	// Another turn, another run's Task and another key stay conflicts.
	for name, change := range map[string]func(*chat.ToolCommand){
		"foreign turn": func(c *chat.ToolCommand) { c.AssistantMessageID = "turn-other" },
		"foreign task": func(c *chat.ToolCommand) { c.BoundTaskID = "task-other" },
		"foreign key":  func(c *chat.ToolCommand) { c.FrozenIdempotencyKey = "skill_submit_other" },
	} {
		foreign := command
		change(&foreign)
		if identity, err := identify(foreign); !errors.Is(err, chat.ErrTurnCheckpointConflict) {
			t.Fatalf("%s = %+v err=%v, want a conflict", name, identity, err)
		}
	}
}

// A view the person started on the card while the turn runs is theirs: Stop
// neither cancels it nor gets stuck on it.
func TestStopPassesOverAViewThePersonStarted(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	observe := func(chat.ToolObservation) error { return nil }
	front, err := executor.Execute(ctx, command, observe)
	if err != nil {
		t.Fatal(err)
	}
	command.BoundTaskID = front.TaskID
	f.finish(t, front.TaskID, "asset-front")
	left, err := executor.Execute(ctx, command, observe)
	if err != nil || left.TaskID == "" {
		t.Fatalf("left: %+v err=%v", left, err)
	}
	run := f.toolRun(t).ID
	if _, err := f.views.Advance(ctx, perspectivePerson, "session-a", run, "back", threeview.Start, 0); err != nil {
		t.Fatal(err)
	}
	if identity, err := executor.TaskIdentityForCall(ctx, command); err != nil || identity.TaskID != left.TaskID {
		t.Fatalf("stop = %+v err=%v, want the turn's own left view %s", identity, err, left.TaskID)
	}
	f.finish(t, left.TaskID, "asset-left")
	identity, err := executor.TaskIdentityForCall(ctx, command)
	if err != nil || identity.TaskID != front.TaskID {
		t.Fatalf("stop = %+v err=%v, want the call's own ended Task %s", identity, err, front.TaskID)
	}
	if task, err := f.runtime.Generation.Get(ctx, "owner-a", generation.TaskID(identity.TaskID)); err != nil || !task.State.Terminal() {
		t.Fatalf("task = %+v err=%v, want an ended Task", task, err)
	}
}

// The redraw's Task was accepted, but the run's step never recorded it (the
// process ended, or the write failed, between the two): its grant still names
// the Task, so Stop finds the redraw instead of the ended first attempt.
func TestStopFindsARedrawTheStepDidNotRecord(t *testing.T) {
	f, _, identify, command, redraw := startRedrawnFront(t, "auto")
	run := f.toolRun(t)
	if _, err := f.repo.db.Exec(`UPDATE skill_run_steps SET task_id=NULL, phase=? WHERE run_id=? AND step_key='front'`,
		skillrun.GrantPending, run.ID); err != nil {
		t.Fatal(err)
	}
	_, redrawn, _ := skillrun.StepIdentityAt(run.ID, "front", 1)
	want := chat.ToolTaskIdentity{TaskID: redraw, IdempotencyKey: redrawn}
	if identity, err := identify(command); err != nil || identity != want {
		t.Fatalf("stop = %+v err=%v, want the redraw in flight %+v", identity, err, want)
	}
}

// The person refused the front view's card and then started that view on the
// card themselves while the turn still runs: the call never had a Task, and the
// view is the person's, so Stop has nothing to cancel and does not get stuck.
func TestStopAfterThePersonRestartsADeniedFront(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "manual")
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	observe := func(chat.ToolObservation) error { return nil }
	if asked, err := executor.Execute(ctx, command, observe); err != nil || !asked.Suspend {
		t.Fatalf("front: %+v err=%v, want a card", asked, err)
	}
	run := f.toolRun(t)
	if _, err := f.repo.DecideExecutionGrant(ctx, "owner-a", run.Steps[0].GrantRequestID, "owner-a", executiongrant.Deny); err != nil {
		t.Fatal(err)
	}
	if denied, err := executor.Execute(ctx, command, observe); err != nil || denied.Suspend || denied.AwaitTask {
		t.Fatalf("denied front: %+v err=%v, want the call ended", denied, err)
	}
	group, err := f.views.Advance(ctx, perspectivePerson, "session-a", run.ID, "front", threeview.Retry, 0)
	if err != nil {
		t.Fatal(err)
	}
	if front := slotOf(group, "front"); front.TaskID == "" {
		t.Fatalf("front = %+v, want the person's own Task", front)
	}
	_, denied, _ := skillrun.StepIdentityAt(run.ID, "front", 0)
	// The first stop, and one tried again with the identity the first recorded.
	for _, key := range []string{"", denied} {
		command.FrozenIdempotencyKey = key
		identity, err := executor.TaskIdentityForCall(ctx, command)
		if err != nil || identity.TaskID != "" {
			t.Fatalf("stop with key %q = %+v err=%v, want no Task", key, identity, err)
		}
		if key != "" && identity.IdempotencyKey != denied {
			t.Fatalf("stop with key %q = %+v, want the denied attempt's identity", key, identity)
		}
	}
}
