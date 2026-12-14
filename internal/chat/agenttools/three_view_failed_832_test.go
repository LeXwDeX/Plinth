package agenttools

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

type noThreeViewOfferings struct{}

func (noThreeViewOfferings) Offerings(generation.Capability) []generation.Offering { return nil }
func (noThreeViewOfferings) OfferingAvailable(generation.OfferingID) bool          { return false }

// #832: a three-view call that cannot start because no model can draw it is a
// failed step (nothing was done and the person did not ask for that); a call
// that only needs the person to pick one image is not.
func TestThreeViewWithoutAModelIsAFailedStepButAMissingImageIsNot_832(t *testing.T) {
	runs, err := skillrun.NewService(noExistingThreeViewRun{}, unusedThreeViewRecipes{})
	if err != nil {
		t.Fatal(err)
	}
	build := func(offerings SkillOfferingResolver) *Executor {
		executor := &Executor{
			skillRuntime: &skillrun.Runtime{Runs: runs}, skillReferences: unusedThreeViewReferences{},
			skillOfferings:   offerings,
			skillTurnStopped: func(context.Context, string, string, string) (bool, error) { return false, nil },
		}
		executor.SetThreeView(catalog.ChatThreeViewSchema{Messages: catalog.ChatThreeViewMessages{
			ModelUnavailable: "configured: no model can draw the views", ReferenceRequired: "configured: select one image",
		}})
		return executor
	}
	command := chat.ToolCommand{
		OwnerID: "owner", SessionID: "session", AssistantMessageID: "turn",
		Call:    agents.ToolCall{ID: "call", Name: ToolCreateThreeView, Arguments: []byte(`{}`)},
		Options: chat.TurnOptions{CreativeDomain: "image", AIModel: "selected-image-model"},
	}
	result, err := build(noThreeViewOfferings{}).createThreeView(context.Background(), command, nil)
	if err != nil || result.AgentContent != "configured: no model can draw the views" || !result.Failed {
		t.Fatalf("no model: result=%+v error=%v, want the model refusal marked Failed", result, err)
	}
	result, err = build(referenceSelectionOfferings{}).createThreeView(context.Background(), command, nil)
	if err != nil || result.AgentContent != "configured: select one image" || result.Failed {
		t.Fatalf("no image: result=%+v error=%v, want the reference refusal not marked Failed", result, err)
	}
}

// #1156: without a generation executor, a lock on a model no usable Offering
// carries is refused as the model refusal, not run on the selector's model.
func TestThreeViewLockOnAnUnusableModelIsRefusedNotReplaced_1156(t *testing.T) {
	runs, err := skillrun.NewService(noExistingThreeViewRun{}, unusedThreeViewRecipes{})
	if err != nil {
		t.Fatal(err)
	}
	executor := &Executor{
		skillRuntime: &skillrun.Runtime{Runs: runs}, skillReferences: unusedThreeViewReferences{},
		skillOfferings:   referenceSelectionOfferings{},
		skillTurnStopped: func(context.Context, string, string, string) (bool, error) { return false, nil },
	}
	executor.SetThreeView(catalog.ChatThreeViewSchema{Messages: catalog.ChatThreeViewMessages{
		ModelUnavailable: "configured: no model can draw the views", ReferenceRequired: "configured: select one image",
	}})
	command := chat.ToolCommand{
		OwnerID: "owner", SessionID: "session", AssistantMessageID: "turn",
		Call: agents.ToolCall{ID: "call", Name: ToolCreateThreeView, Arguments: []byte(`{}`)},
		Options: chat.TurnOptions{CreativeDomain: "image", AIModel: "selected-image-model",
			ExplicitModelImage: "another-model"},
	}
	result, err := executor.createThreeView(context.Background(), command, nil)
	if err != nil || result.AgentContent != "configured: no model can draw the views" || !result.Failed {
		t.Fatalf("lock on an unusable model: result=%+v error=%v, want the model refusal marked Failed", result, err)
	}
}
