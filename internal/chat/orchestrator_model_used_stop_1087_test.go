package chat_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1087: a turn that ended before its closing step still tells which model its
// finished generation steps ran on. The line is the same one a finished turn
// gets (#810): only successfully delivered steps, one line per turn.

// stopAfterStep1087 plays the generation steps of modelUseExecutor810 and asks
// for the person's stop while the call of kind "stop" runs, so the stop lands
// after the steps that came before it in the round.
type stopAfterStep1087 struct {
	modelUseExecutor810
	service *chat.Service
}

func (executor stopAfterStep1087) Execute(
	ctx context.Context, command chat.ToolCommand, observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	if strings.Contains(string(command.Call.Arguments), `"stop"`) {
		if _, _, err := executor.service.RequestTurnStop(ctx, command.OwnerID, command.SessionID); err != nil {
			return chat.ToolResult{}, err
		}
		return chat.ToolResult{AgentContent: `{"ok":true}`}, nil
	}
	return executor.modelUseExecutor810.Execute(ctx, command, observe)
}

func runStoppedReply1087(t *testing.T, calls []string) string {
	t.Helper()
	stored, err := runStoppedReplyOn1087(t, newMemoryChatRepository(), calls)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

// runStoppedReplyOn1087 is runStoppedReply1087 on a given repository; it
// returns Process's error instead of failing, for a store that refuses a write.
func runStoppedReplyOn1087(t *testing.T, repository chat.Repository, calls []string) (string, error) {
	t.Helper()
	service := newChatService(t, repository)
	schema := configuredChatSchema(t)
	schema.Presentation.Messages.TurnStopped = "configured stopped"
	agent := &cardAgent827{rounds: []cardRound827{{text: "开始画。", calls: calls}, {text: "不会走到这一轮。"}}, toolName: schema.Tools[0].Name}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: agent,
		Tools: stopAfterStep1087{service: service},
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
	processErr := orchestrator.Process(ctx, chat.ProcessTurn{
		OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID,
	})
	orchestrator.WaitForTitles()
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	return messages[1].Content, processErr
}

// stopEndingFlaky1087 refuses the first write of the stopped reply, as a
// briefly unavailable message store would; the stop finalizer then runs again
// on the reply it already changed.
type stopEndingFlaky1087 struct {
	*memoryChatRepository
	mu     sync.Mutex
	failed bool
}

func (r *stopEndingFlaky1087) UpdateMessage(ctx context.Context, ownerID string, message chat.Message,
	updatedAt time.Time) (bool, error) {
	r.mu.Lock()
	if !r.failed && strings.Contains(message.Content, "configured stopped") {
		r.failed = true
		r.mu.Unlock()
		return false, errors.New("message store unavailable")
	}
	r.mu.Unlock()
	return r.memoryChatRepository.UpdateMessage(ctx, ownerID, message, updatedAt)
}

// #1087: the stop finalizer that runs again after a failed write finds its own
// model line at the end of the reply and keeps one, after the stop text.
func TestAStoppedTurnWritesTheModelLineOnceWhenTheEndingRunsAgain1087(t *testing.T) {
	repository := &stopEndingFlaky1087{memoryChatRepository: newMemoryChatRepository()}
	stored, _ := runStoppedReplyOn1087(t, repository, []string{"user", "stop"})
	if !repository.failed {
		t.Fatal("the stopped reply's first write was not refused")
	}
	if strings.Count(stored, "configured stopped") != 1 || strings.Count(stored, "本次使用的模型") != 1 {
		t.Fatalf("reply = %q, want one stop text and one model line", stored)
	}
	if head, _, found := strings.Cut(stored, "\n\n本次使用的模型："); !found || !strings.HasSuffix(head, "configured stopped") {
		t.Fatalf("reply = %q, want the stop text then the server's line", stored)
	}
}

func TestAStoppedTurnStillNamesTheModelOfItsFinishedSteps1087(t *testing.T) {
	stored := runStoppedReply1087(t, []string{"user", "profile", "stop"})
	if !strings.Contains(stored, "configured stopped") || strings.Contains(stored, "不会走到这一轮") {
		t.Fatalf("the turn did not end as stopped: %q", stored)
	}
	head, note, found := strings.Cut(stored, "\n\n本次使用的模型：")
	if !found || !strings.HasSuffix(head, "configured stopped") {
		t.Fatalf("reply = %q, want the stop text then the server's line", stored)
	}
	for _, fragment := range []string{"模型甲（你的明确选择或已批准的计划）", "模型丙（用途「展示」推荐）"} {
		if !strings.Contains(note, fragment) {
			t.Fatalf("closing line = %q lacks %q", note, fragment)
		}
	}
	if strings.Contains(note, "\n") || strings.ContainsAny(note, "{}") || strings.Count(stored, "本次使用的模型") != 1 {
		t.Fatalf("the stopped reply is not one filled-in line: %q", stored)
	}
}

// A stop before any step finished, or after a step that failed, names no model:
// nothing ran that the person could be told about.
func TestAStoppedTurnNamesNoModelWhenNoStepWasDelivered1087(t *testing.T) {
	for name, calls := range map[string][]string{
		"only the stop":         {"stop"},
		"a failed step":         {"failed", "stop"},
		"a step with no report": {"plain", "stop"},
	} {
		t.Run(name, func(t *testing.T) {
			stored := runStoppedReply1087(t, calls)
			if !strings.Contains(stored, "configured stopped") {
				t.Fatalf("the turn did not end as stopped: %q", stored)
			}
			if strings.Contains(stored, "本次使用的模型") {
				t.Fatalf("reply = %q names a model although no step was delivered", stored)
			}
		})
	}
}

// A step that finished before the person let the Task of another step run on in
// the background keeps its model line; the waiting step has none to report yet.

// modelUseWaiting1087 reports the model of the control step the waiting
// executor runs first.
type modelUseWaiting1087 struct{ *waitingExecutor }

func (executor modelUseWaiting1087) Execute(
	ctx context.Context, command chat.ToolCommand, observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	result, err := executor.waitingExecutor.Execute(ctx, command, observe)
	if command.Call.Name == "set_params" && err == nil {
		result.ModelUse = &chat.ModelUse{Model: "模型甲", Source: "user"}
	}
	return result, err
}

func TestABackgroundTurnKeepsTheModelLineOfStepsFinishedBeforeIt1087(t *testing.T) {
	for name, reports := range map[string]bool{"a finished step reported its model": true, "no step reported a model": false} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			service := newChatService(t, newMemoryChatRepository())
			executor := newWaitingExecutor()
			facts := newBackgroundFacts()
			schema := backgroundSchema(t)
			var tools chat.ToolExecutor = executor
			if reports {
				tools = modelUseWaiting1087{executor}
			}
			o := backgroundOrchestratorWith(t, service, schema, tools, executor.get, func(context.Context, string, string) error { return nil },
				facts, waitingAgent{control: "set_params", generate: "refine_image"})
			command, taskID := waitingTurn(t, service, o, "background model line")
			facts.mu.Lock()
			facts.queued[taskID] = true
			facts.mu.Unlock()
			if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
				t.Fatal(err)
			}
			if err := o.Process(ctx, command); err != nil {
				t.Fatal(err)
			}
			content := assistantOf(t, service, command).Content
			if !strings.Contains(content, schema.Agent.BackgroundWait.TurnContent) {
				t.Fatalf("content = %q lacks the background note", content)
			}
			if !reports {
				if strings.Contains(content, "本次使用的模型") {
					t.Fatalf("content = %q names a model nobody reported", content)
				}
				return
			}
			if !strings.Contains(content, "\n\n本次使用的模型：模型甲（你的明确选择或已批准的计划）") {
				t.Fatalf("content = %q lacks the model line of the finished step", content)
			}
			if strings.Count(content, "本次使用的模型") != 1 ||
				strings.Index(content, schema.Agent.BackgroundWait.TurnContent) > strings.Index(content, "本次使用的模型") {
				t.Fatalf("content = %q: one model line, after the background note", content)
			}
		})
	}
}
