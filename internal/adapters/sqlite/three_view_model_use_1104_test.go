package sqlite

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// #1104 (#810): a three-view group the server finishes in one call reports the
// model its views ran on, so the reply ends with the same "model used" line a
// generation step gets. Only the call's final result reports: the started-view
// receipts and the awaiting results have delivered nothing yet.
func TestAgentToolReportsTheModelOfTheFinishedThreeViews1104(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	// "Your explicit choice" needs the session's lock for the model (#1128): the
	// selector's own value is only a default.
	command.Options.ExplicitModelImage = "original-model"
	_, final := f.runTool(t, executor, command)
	want := chat.ModelUse{Model: "original-model", Source: "user"}
	if final.ModelUse == nil || *final.ModelUse != want {
		t.Fatalf("final result model line = %+v, want %+v", final.ModelUse, want)
	}
}

// #1104 review: a call that pauses after a view was delivered reports the model
// that view ran on too. A pause never fills the continuation's Completed list
// (only a complete group does), so the line must come from the group's views.
func TestAgentToolReportsTheModelOfAPausedThreeViewWithDeliveredViews1104(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	command.Options.ExplicitModelImage = "original-model" // the person's lock (#1128)
	ctx := context.Background()
	observe := func(chat.ToolObservation) error { return nil }
	front, err := executor.Execute(ctx, command, observe)
	if err != nil || !front.AwaitTask || front.TaskID == "" {
		t.Fatalf("front: %+v err=%v", front, err)
	}
	// The person switches the session to strict before the front view ends:
	// the server no longer carries the group on by itself, so the call pauses
	// with the front view delivered.
	f.runtime.Grants.Modes = fixedModes{mode: "manual"}
	command.BoundTaskID, command.FrozenIdempotencyKey = front.TaskID, ""
	f.finish(t, front.TaskID, "asset-front")
	paused, err := executor.Execute(ctx, command, observe)
	if err != nil || paused.AwaitTask || paused.Failed || !strings.Contains(paused.AgentContent, "paused") {
		t.Fatalf("paused call: %+v err=%v", paused, err)
	}
	want := chat.ModelUse{Model: "original-model", Source: "user"}
	if paused.ModelUse == nil || *paused.ModelUse != want {
		t.Fatalf("paused result model line = %+v, want %+v", paused.ModelUse, want)
	}
}

// #1115 (#1104 review): a group whose every view the person replaced with a
// picture of their own ran on no model, so the finished call names none. The
// same group with one generated view still names the model, which keeps the
// test honest: the guard, not the absence of a model, is what is asserted.
func TestAgentToolNamesNoModelWhenThePersonReplacedEveryThreeView1115(t *testing.T) {
	for _, test := range []struct {
		name     string
		replaced []string
		want     bool
	}{
		{name: "every view replaced", replaced: []string{"front", "left", "back"}, want: false},
		{name: "one view generated", replaced: []string{"left", "back"}, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newContinuationFixtureWithMode(t, false, "auto")
			executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
			command.Options.ExplicitModelImage = "original-model" // the person's lock (#1128)
			ctx := context.Background()
			observe := func(chat.ToolObservation) error { return nil }
			person := executiongrant.Principal{Source: executiongrant.HumanBrowser, OwnerID: "owner-a", ActorID: "owner-a"}
			result, err := executor.Execute(ctx, command, observe)
			if err != nil || !result.AwaitTask {
				t.Fatalf("front: %+v err=%v", result, err)
			}
			for index, view := range []string{"front", "left", "back"} {
				command.BoundTaskID, command.FrozenIdempotencyKey = result.TaskID, ""
				f.finish(t, command.BoundTaskID, "asset-replaced-"+strconv.Itoa(index))
				for _, key := range test.replaced {
					if key == view {
						if _, err := f.views.Replace(ctx, person, "session-a", f.toolRun(t).ID, view, "source-a"); err != nil {
							t.Fatalf("replace %s: %v", view, err)
						}
					}
				}
				result, err = executor.Execute(ctx, command, observe)
				if err != nil {
					t.Fatalf("replay after %s: %v", view, err)
				}
			}
			if result.AwaitTask || result.Failed || !strings.Contains(result.AgentContent, "completed") {
				t.Fatalf("the group did not finish: %+v", result)
			}
			if got := result.ModelUse != nil; got != test.want {
				t.Fatalf("model line = %+v, want one: %v", result.ModelUse, test.want)
			}
		})
	}
}
