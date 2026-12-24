package chat_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1376: "use Tripo for the texture" showed 15 Meshy credits. A processing
// option whose text names another service of its step goes back to the Agent
// once, as an option that names another model does (#1361).
func TestAProcessingCardThatOnlyWritesTheServiceIsHandedBackOnce_1376(t *testing.T) {
	service, ctx := openModelService1361(t)
	step := chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture"}
	arguments := modelCard1361("用 Tripo 换贴图", step)
	command := oneStepCommand("turn-1")
	command.Call.Arguments = []byte(`{"kind":"next_step","options":[{"id":"again"}]}`)
	result, err := service.AskChoice(ctx, command, modelKind1361(), arguments)
	if err != nil || result.Error != strings.ReplaceAll(missingModel1361, "{options}", "again (step.model: tripo/processing/texture)") || !result.NoSubmission ||
		!result.NotFailure || len(storedCards1202(t, service)) != 0 {
		t.Fatalf("first call = %+v %v; want the correction and no card", result, err)
	}
	earlier := command
	command.EarlierCalls = []chat.ToolCall{{ID: command.Call.ID, Name: "ask_choice", Arguments: command.Call.Arguments}}
	command.Call = agents.ToolCall{ID: "call-again", Name: "ask_choice", Arguments: command.Call.Arguments}
	if result, err = service.AskChoice(ctx, command, modelKind1361(), arguments); err != nil || !result.ChoiceOpened {
		t.Fatalf("unchanged second call = %+v %v; want an open card", result, err)
	}

	// With the service in the step the card shows its price, and it is
	// answered once: a second click starts no second turn.
	service, ctx = openModelService1361(t)
	step.Model = "tripo/processing/texture"
	if result, err = service.AskChoice(ctx, earlier, modelKind1361(), modelCard1361("用 Tripo 换贴图", step)); err != nil || !result.ChoiceOpened {
		t.Fatalf("named service = %+v %v; want an open card", result, err)
	}
	card := storedCards1202(t, service)[0]
	if quote := card.Options[0].NativeQuote; quote == nil || quote.Unit != "tripo.credit" {
		t.Fatalf("quote = %+v, want Tripo credits", quote)
	}
	click := func() error {
		_, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: "session-a", Content: "选择：用 Tripo 换贴图",
			ChoiceAnswer: &chat.ChoiceAnswer{ChoiceID: card.ID, OptionID: "again"}})
		return err
	}
	if err := click(); err != nil {
		t.Fatal(err)
	}
	if err := click(); !errors.Is(err, chat.ErrChoiceClosed) {
		t.Fatalf("second click = %v, want a closed card", err)
	}
}

// One click on a processing option submits one step, even when the Agent calls
// the tool again in the same reply, with the same arguments or others.
func TestAProcessingOptionRunsOnce_1376(t *testing.T) {
	call := func(id, prompt string) agents.Completion {
		return agents.Completion{ToolCalls: []agents.ToolCall{{ID: id, Name: "retexture_model", Arguments: []byte(`{"prompt":"` + prompt + `"}`)}}}
	}
	rig := newOneStepRig(t, nil, call("call-1", "stone"), call("call-2", "stone"), call("call-3", "wood"), agents.Completion{Content: "已换贴图。"})
	executor := &stepToolExecutor{}
	rig.executor = executor
	step := &chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture"}
	rig.options = []chat.ChoiceOption{{ID: "texture", Label: "换贴图", Step: step, EstimatedCredits: 15, Arguments: json.RawMessage(`{}`)}}
	rig.run(t, "auto", "选择：换贴图", "texture", step)
	if results := rig.toolResults(); len(executor.calls) != 1 || len(results) != 3 ||
		!strings.Contains(results[1], "换贴图") || !strings.Contains(results[2], "换贴图") {
		t.Fatalf("ran %v, results = %q; want one run", executor.calls, results)
	}
}
