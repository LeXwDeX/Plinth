package chat_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

type heldStepTools struct{ commands []chat.ToolCommand }

func (tools *heldStepTools) Execute(_ context.Context, command chat.ToolCommand, _ func(chat.ToolObservation) error) (chat.ToolResult, error) {
	tools.commands = append(tools.commands, command)
	return chat.ToolResult{AgentContent: "not submitted", NoSubmission: true,
		Summary: chat.HeldStepSummary(chat.HeldStep{Capability: "retexture", OfferingID: "service", EstimatedCredits: 15})}, nil
}

// #1378: the price of a held call reaches the next round of the same reply,
// where the Agent opens the card again.
func TestAHeldStepReachesTheRepliesNextCall_1378(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	round := func(id string) agents.Completion {
		return agents.Completion{ToolCalls: []agents.ToolCall{{ID: id, Name: "render_model_views", Arguments: []byte(`{"model":"task-a"}`)}}}
	}
	tools := &heldStepTools{}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{Service: service, Schema: configuredChatSchema(t), Model: "m",
		Agent: &scriptedAgent{responses: []agents.Completion{round("held"), round("card"), {Content: "done"}}}, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID}); err != nil {
		t.Fatal(err)
	}
	want := string(chat.HeldStepSummary(chat.HeldStep{Capability: "retexture", OfferingID: "service", EstimatedCredits: 15}))
	if len(tools.commands) != 2 || len(tools.commands[1].EarlierCalls) != 1 || string(tools.commands[1].EarlierCalls[0].Summary) != want {
		t.Fatalf("commands = %+v; want the held price on the second call", tools.commands)
	}
}
