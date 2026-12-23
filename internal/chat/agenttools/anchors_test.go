package agenttools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
)

// #250: the confirmed anchor write reaches the service through the Agent tool
// dispatcher; an unwired executor refuses without a submission.
func TestSetVisualAnchorDispatchesToTheService(t *testing.T) {
	var received chat.ToolCommand
	executor, err := New(Config{
		Params: agentparams.NewStore(), Generate: &exactPendingGenerate{},
		WriteVisualAnchor: func(_ context.Context, command chat.ToolCommand) (chat.ToolResult, error) {
			received = command
			return chat.ToolResult{AgentContent: `{"success":true}`}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	command := chat.ToolCommand{
		OwnerID: testOwner, SessionID: "s1", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: "anchor-1", Name: ToolSetVisualAnchor,
			Arguments: json.RawMessage(`{"action":"create","name":"hero","kind":"identity"}`)},
	}
	result, err := executor.Execute(context.Background(), command, nil)
	if err != nil || result.AgentContent != `{"success":true}` || received.Call.ID != "anchor-1" {
		t.Fatalf("dispatch result=%+v received=%+v err=%v", result, received.Call, err)
	}

	unwired, err := New(Config{Params: agentparams.NewStore(), Generate: &exactPendingGenerate{}})
	if err != nil {
		t.Fatal(err)
	}
	result, err = unwired.Execute(context.Background(), command, nil)
	if err != nil || !result.NoSubmission || result.Error == "" {
		t.Fatalf("unwired anchor tool = %+v, %v", result, err)
	}
}

// #1300: the shipped refusal of an anchor picture reaches an English turn in English.
func TestAnchorRefusalFollowsTheTurnLanguage1300(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := loaded.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	refusal := application.Chat.VisualAnchors.ReferenceInvalidMessage
	executor, err := New(Config{Params: agentparams.NewStore(), Generate: &exactPendingGenerate{}, Texts: texts,
		WriteVisualAnchor: func(context.Context, chat.ToolCommand) (chat.ToolResult, error) {
			return chat.ToolResult{Error: refusal, NoSubmission: true}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	english := texts.Field("en", "chat.visual_anchors.reference_invalid_message", "")
	if refusal == "" || english == "" || english == refusal {
		t.Fatalf("texts: %q / %q", refusal, english)
	}
	// An anchor takes neither of these handles, so the refusal must not send the Agent back with one.
	for _, prefix := range []string{application.Project.Agent.HandlePrefix, application.Chat.CanvasLayers.HandlePrefix} {
		if prefix == "" || !strings.Contains(refusal, prefix) || !strings.Contains(english, prefix) {
			t.Fatalf("the refusal does not name %q: %q / %q", prefix, refusal, english)
		}
	}
	for locale, want := range map[string]string{"": refusal, "en": english} {
		command := chat.ToolCommand{OwnerID: testOwner, SessionID: "s1", AssistantMessageID: "turn-a",
			Options: chat.TurnOptions{Locale: locale},
			Call:    agents.ToolCall{ID: "anchor-1", Name: ToolSetVisualAnchor, Arguments: json.RawMessage(`{"action":"create"}`)}}
		if result, err := executor.Execute(context.Background(), command, nil); err != nil || result.Error != want {
			t.Fatalf("locale %q: %+v %v", locale, result, err)
		}
	}
}
