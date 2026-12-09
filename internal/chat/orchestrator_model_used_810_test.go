package chat_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #810: the server, not the Agent, says at the end of a reply which model each
// generation step ran on and on what basis. The line comes from the steps'
// results (ToolResult.ModelUse), in the Schema's words.

// modelUseExecutor810 answers by the kind in the call's prompt: each kind is a
// finished step that reports its model use, or a step that did not run.
type modelUseExecutor810 struct{}

func (modelUseExecutor810) Execute(
	_ context.Context, command chat.ToolCommand, _ func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	var arguments struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(command.Call.Arguments, &arguments); err != nil {
		return chat.ToolResult{}, err
	}
	ok := `{"ok":true}`
	switch arguments.Prompt {
	case "user":
		return chat.ToolResult{AgentContent: ok, ModelUse: &chat.ModelUse{Model: "模型甲", Source: "user"}}, nil
	case "agent":
		return chat.ToolResult{AgentContent: ok, ModelUse: &chat.ModelUse{Model: "模型乙", Source: "agent"}}, nil
	case "profile":
		return chat.ToolResult{AgentContent: ok, ModelUse: &chat.ModelUse{Model: "模型丙", Source: "profile", Profile: "展示"}}, nil
	case "inferred":
		return chat.ToolResult{AgentContent: ok, ModelUse: &chat.ModelUse{Model: "模型丁", Source: "profile", Profile: "概念图", Inferred: true}}, nil
	case "default":
		return chat.ToolResult{AgentContent: ok, ModelUse: &chat.ModelUse{Model: "模型戊", Source: "default"}}, nil
	case "failed":
		// A step that failed reports no model: nothing ran.
		return chat.ToolResult{Error: "upstream refused", AgentContent: `{"success":false}`, NoSubmission: true, Failed: true,
			ModelUse: &chat.ModelUse{Model: "模型己", Source: "default"}}, nil
	}
	return chat.ToolResult{AgentContent: ok}, nil
}

func runModelUseReply810(t *testing.T, rounds []cardRound827) string {
	t.Helper()
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	agent := &cardAgent827{rounds: rounds, toolName: schema.Tools[0].Name}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: agent, Tools: modelUseExecutor810{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "draw"})
	if err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Process(ctx, chat.ProcessTurn{
		OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID,
	}); err != nil {
		t.Fatal(err)
	}
	orchestrator.WaitForTitles()
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	return messages[1].Content
}

func TestTheReplyEndsWithTheModelEachStepRan810(t *testing.T) {
	tests := []struct {
		name  string
		calls []string
		want  []string // fragments the closing line carries, in order
	}{
		{"the person's pick", []string{"user"}, []string{"模型甲（你的明确选择或已批准的计划）"}},
		{"the Agent's choice", []string{"agent"}, []string{"模型乙（按本次需求由 Agent 选用）"}},
		{"the purpose recommendation", []string{"profile"}, []string{"模型丙（用途「展示」推荐）"}},
		{"the inferred default purpose", []string{"inferred"}, []string{"模型丁（默认用途「概念图」推荐）"}},
		{"the Offering default", []string{"default"}, []string{"模型戊（该能力的默认模型）"}},
		{"several steps on different models", []string{"user", "profile", "user"},
			[]string{"模型甲（你的明确选择或已批准的计划）；模型丙（用途「展示」推荐）"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stored := runModelUseReply810(t, []cardRound827{{text: "画好了。", calls: test.calls}, {text: "都做完了。"}})
			schema := configuredChatSchema(t)
			head, note, found := strings.Cut(stored, "\n\n本次使用的模型：")
			if !found || !strings.HasPrefix(stored, "画好了。") {
				t.Fatalf("reply = %q, want the Agent's text then the server's line", stored)
			}
			if !strings.Contains(head, "都做完了。") || strings.Contains(head, "本次使用的模型") {
				t.Fatalf("reply head = %q", head)
			}
			if strings.Contains(note, "\n\n") || strings.ContainsAny(note, "{}") {
				t.Fatalf("closing line = %q is not one filled-in line", note)
			}
			for _, fragment := range test.want {
				if !strings.Contains(note, fragment) {
					t.Fatalf("closing line = %q lacks %q", note, fragment)
				}
			}
			if !strings.HasSuffix(stored, note) || schema.Presentation.Messages.ModelUsedNote == "" {
				t.Fatalf("the line is not the end of the reply: %q", stored)
			}
		})
	}
}

// A reply with no finished generation step says nothing about a model: a step
// that failed or was never a generation reports none.
func TestTheReplyNamesNoModelWhenNoStepRan810(t *testing.T) {
	for name, calls := range map[string][]string{
		"no tool":       nil,
		"a plain tool":  {"plain"},
		"a failed step": {"failed"},
	} {
		t.Run(name, func(t *testing.T) {
			rounds := []cardRound827{{text: "没有可画的。", calls: calls}, {text: "完。"}}
			if calls == nil {
				rounds = []cardRound827{{text: "没有可画的。"}}
			}
			stored := runModelUseReply810(t, rounds)
			if strings.Contains(stored, "本次使用的模型") {
				t.Fatalf("reply = %q names a model although no step ran", stored)
			}
		})
	}
}
