package agenttools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
)

// #1378: the card is quoted with the parameters a generation call of the same
// turn would run with: the panel's, then the ones saved with set_params.
func TestTheCardReadsTheTurnsParameters_1378(t *testing.T) {
	store := agentparams.NewStore()
	store.Set(agentparams.ScopeKey(testOwner, "s1"), map[string]json.RawMessage{"quad": json.RawMessage(`true`)})
	var received chat.ToolCommand
	executor, err := New(Config{Params: store, Generate: &fakeGenerate{},
		ChoiceKinds: []catalog.ChatChoiceKindSchema{{ID: "next_step", OptionSource: "agent", Step: &catalog.ChatChoiceStepSchema{}}},
		AskChoice: func(_ context.Context, command chat.ToolCommand, _ catalog.ChatChoiceKindSchema, _ chat.AskChoiceArguments) (chat.ToolResult, error) {
			received = command
			return chat.ToolResult{NoSubmission: true}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := executor.Execute(context.Background(), chat.ToolCommand{OwnerID: testOwner, SessionID: "s1",
		Call:    agents.ToolCall{ID: "call-choice", Name: ToolAskChoice, Arguments: json.RawMessage(`{"kind":"next_step"}`)},
		Options: chat.TurnOptions{Parameters: map[string]json.RawMessage{"size": json.RawMessage(`"2k"`)}}}, nil); err != nil {
		t.Fatal(err)
	}
	_, panelHasSaved := received.ExplicitParameters["quad"]
	if string(received.Options.Parameters["quad"]) != "true" || string(received.Options.Parameters["size"]) != `"2k"` ||
		string(received.ExplicitParameters["size"]) != `"2k"` || panelHasSaved {
		t.Fatalf("explicit = %v, merged = %v", received.ExplicitParameters, received.Options.Parameters)
	}
}
