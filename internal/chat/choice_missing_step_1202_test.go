package chat_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/agentscope"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1202: the Agent opened next_step cards whose paid option (such as parts3d)
// named no step. The card opened, the person picked the option and the server
// then refused the paid tool. The reply's first card without any step or
// action is handed back to the Agent; the reply's next call opens as usual.

const missingStep1202 = "选择卡还没有打开：所有选项都没有写 step。"

func correctingNextStepKind() catalog.ChatChoiceKindSchema {
	kind := oneStepNextStepKind()
	kind.Step.MissingStepCorrection = missingStep1202
	return kind
}

func stepless1202() chat.AskChoiceArguments {
	return chat.AskChoiceArguments{Kind: "next_step", Options: []chat.ChoiceOptionInput{
		{ID: "flat", Label: "2D 部件"}, {ID: "solid", Label: "3D 部件"}}}
}

func storedCards1202(t *testing.T, service *chat.Service) []chat.Choice {
	t.Helper()
	choices, err := service.ListChoices(context.Background(), "owner-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	return choices
}

func TestCardWithoutAnyStepIsHandedBackOnce_1202(t *testing.T) {
	service, ctx := openOneStepService(t)
	first := oneStepCommand("turn-1")
	// Another tool called earlier in the reply is not an ask_choice call.
	first.EarlierCalls = []chat.ToolCall{{ID: "call-look", Name: "inspect_image"}}
	// The replay of the first call (a resumed reply) decides the same.
	for attempt := range 2 {
		result, err := service.AskChoice(ctx, first, correctingNextStepKind(), stepless1202())
		if err != nil || result.Error != missingStep1202 || !result.NoSubmission || !result.NotFailure ||
			result.ChoiceOpened || result.Failed || result.AgentContent != "" {
			t.Fatalf("attempt %d = %+v %v; want the correction and no card", attempt, result, err)
		}
		if cards := storedCards1202(t, service); len(cards) != 0 {
			t.Fatalf("the correction stored a card: %+v", cards)
		}
	}
	second := oneStepCommand("turn-1")
	second.Call.ID = "call-turn-1-again"
	second.EarlierCalls = append(slices.Clone(first.EarlierCalls), chat.ToolCall{ID: first.Call.ID, Name: "ask_choice"})
	for attempt := range 2 {
		result, err := service.AskChoice(ctx, second, correctingNextStepKind(), stepless1202())
		if err != nil || result.Error != "" || !result.ChoiceOpened {
			t.Fatalf("unchanged second call, attempt %d = %+v %v; want an open card", attempt, result, err)
		}
		if cards := storedCards1202(t, service); len(cards) != 1 || cards[0].CallID != second.Call.ID {
			t.Fatalf("cards = %+v; want the second call's only", cards)
		}
	}
	// A later reply is a new first call.
	if result, err := service.AskChoice(ctx, oneStepCommand("turn-2"), correctingNextStepKind(), stepless1202()); err != nil ||
		result.Error != missingStep1202 {
		t.Fatalf("a later reply = %+v %v; want the correction", result, err)
	}
}

func TestCardWithAStepOrAnActionOpensAtOnce_1202(t *testing.T) {
	with := func(change func(*chat.ChoiceOptionInput)) chat.AskChoiceArguments {
		arguments := stepless1202()
		change(&arguments.Options[1])
		return arguments
	}
	action := func(action chat.ChoiceAction) chat.AskChoiceArguments {
		return with(func(option *chat.ChoiceOptionInput) { option.Action = &action })
	}
	canvasKind := correctingNextStepKind()
	canvasKind.Actions = append(slices.Clone(canvasKind.Actions), catalog.ChoiceActionContinueOnCanvas)
	oldCatalog := oneStepNextStepKind()
	noStepKind := nextStepChoiceKind()
	blank := oneStepNextStepKind()
	blank.Step.MissingStepCorrection = " "
	for _, tc := range []struct {
		name      string
		kind      catalog.ChatChoiceKindSchema
		arguments chat.AskChoiceArguments
	}{
		{"one option names a step", correctingNextStepKind(), with(func(option *chat.ChoiceOptionInput) {
			option.Steps = []chat.ChoiceStep{{Tool: "process_model", Capability: "remesh"}}
		})},
		{"clear_operation", correctingNextStepKind(), action(chat.ChoiceAction{Type: catalog.ChoiceActionClearOperation})},
		{"switch_operation", correctingNextStepKind(), action(chat.ChoiceAction{Type: catalog.ChoiceActionSwitchOperation, OperationID: "retexture"})},
		{"continue_on_canvas", canvasKind, action(chat.ChoiceAction{Type: catalog.ChoiceActionContinueOnCanvas})},
		{"a Catalog without the correction", oldCatalog, stepless1202()},
		{"a blank correction", blank, stepless1202()},
		{"a Catalog without steps", noStepKind, stepless1202()},
		{"a kind with a target tool", directionChoiceKind(), stepless1202()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, ctx := openOneStepService(t)
			result, err := service.AskChoice(ctx, oneStepCommand("turn-1"), tc.kind, tc.arguments)
			if err != nil || result.Error != "" || !result.ChoiceOpened || len(storedCards1202(t, service)) != 1 {
				t.Fatalf("card = %+v %v; want it open at once", result, err)
			}
		})
	}
}

// The two ask_choice calls the scripted Agent writes.
const (
	plainCard1202 = `{"kind":"next_step","options":[{"id":"flat","label":"2D 部件"},{"id":"solid","label":"3D 部件"}]}`
	fixedCard1202 = `{"kind":"next_step","options":[{"id":"flat","label":"2D 部件"},{"id":"solid","label":"3D 部件",` +
		`"step":{"tool":"process_model","capability":"remesh"}}]}`
)

// openingChoices1202 also stores the cards a reply opens.
type openingChoices1202 struct{ answeredChoices }

func (store *openingChoices1202) CreateChoice(_ context.Context, choice chat.Choice) (chat.Choice, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	choice.ID = "choice-" + choice.CallID
	store.choices = append(store.choices, choice)
	return choice, nil
}

// cardExecutor1202 runs ask_choice for real and records every other tool.
type cardExecutor1202 struct {
	stepToolExecutor
	service *chat.Service
	results []chat.ToolResult
}

func (executor *cardExecutor1202) Execute(ctx context.Context, command chat.ToolCommand,
	observe func(chat.ToolObservation) error) (chat.ToolResult, error) {
	if command.Call.Name != "ask_choice" {
		return executor.stepToolExecutor.Execute(ctx, command, observe)
	}
	arguments := stepless1202()
	if strings.Contains(string(command.Call.Arguments), `"step":`) {
		arguments.Options[1].Steps = []chat.ChoiceStep{{Tool: "process_model", Capability: "remesh"}}
	}
	result, err := executor.service.AskChoice(ctx, command, correctingNextStepKind(), arguments)
	executor.results = append(executor.results, result)
	return result, err
}

// A whole reply: the correction reaches the Agent as the tool result, does not
// end the reply, takes no card slot and is not told as a failure; the card of
// the next call ends the reply. Picking the corrected option then runs its
// tool exactly once; picking the option left without a step runs nothing paid.
func TestCorrectedCardRunsTheChosenStepOnce_1202(t *testing.T) {
	for _, tc := range []struct {
		name, second, pick string
		want               []string
	}{
		{"the step was added", fixedCard1202, "solid", []string{"process_model"}},
		{"another option of the corrected card", fixedCard1202, "flat", nil},
		{"the same card again", plainCard1202, "solid", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repository := newMemoryChatRepository()
			schema := configuredChatSchema(t)
			store := &openingChoices1202{}
			service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
				config.ChoiceKinds = []catalog.ChatChoiceKindSchema{correctingNextStepKind()}
				config.AgentScope = agentscope.FromSchema(schema.AgentScope)
				config.ApprovalPolicy = approvalpolicy.New(schema.ApprovalPolicy.DefaultMode, schema.ApprovalPolicy.Modes, nil, nil)
				config.ChoiceMaxOptions = 8
				config.HarnessOperations = nextStepOperations()
				config.ChoiceStepTools = oneStepTools()
			})
			service.SetChoices(store, 20)
			service.SetProductionPlans(chat.ProductionPlanPolicy{Budget: shippedBudgetSchema(t),
				Offerings: oneStepOfferings, Store: promptBudgetStore{}})
			ask := func(id, arguments string) agents.Completion {
				return agents.Completion{Content: map[string]string{"ask-1": "先选一个方向。"}[id],
					ToolCalls: []agents.ToolCall{{ID: id, Name: "ask_choice", Arguments: json.RawMessage(arguments)}}}
			}
			paid := func(id string) agents.Completion {
				return agents.Completion{ToolCalls: []agents.ToolCall{{ID: id, Name: "process_model",
					Arguments: json.RawMessage(`{"step":"remesh"}`)}}}
			}
			agent := &scriptedAgent{completions: []agents.Completion{{Content: "标题"}, {Content: "标题"}},
				responses: []agents.Completion{ask("ask-1", plainCard1202), ask("ask-2", tc.second),
					paid("paid-1"), paid("paid-2"), {Content: "做完了。"}}}
			executor := &cardExecutor1202{service: service}
			orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
				Service: service, Schema: schema, Model: "m", Agent: agent, Tools: executor})
			if err != nil {
				t.Fatal(err)
			}
			session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
			if err != nil {
				t.Fatal(err)
			}
			options := chat.TurnOptions{CreativeDomain: "model-3d"}
			run := func(content string, before func(userID string)) chat.Message {
				t.Helper()
				assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID,
					Content: content, Options: options})
				if err != nil {
					t.Fatal(err)
				}
				messages, err := service.ListMessages(ctx, "owner-a", session.ID)
				if err != nil {
					t.Fatal(err)
				}
				before(messages[len(messages)-2].ID)
				if err := orchestrator.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID,
					AssistantMessageID: assistant.ID, Options: options}); err != nil {
					t.Fatal(err)
				}
				messages, err = service.ListMessages(ctx, "owner-a", session.ID)
				if err != nil {
					t.Fatal(err)
				}
				return messages[len(messages)-1]
			}
			reply := run("把这个拆件", func(string) {})
			if len(executor.results) != 2 || executor.results[0].Error != missingStep1202 || !executor.results[1].ChoiceOpened {
				t.Fatalf("ask_choice results = %+v; want one correction, then the card", executor.results)
			}
			if len(agent.requests) != 2 {
				t.Fatalf("the Agent was asked %d times; the reply ends at the second call's card", len(agent.requests))
			}
			last := agent.requests[1].Messages[len(agent.requests[1].Messages)-1]
			if last.Role != schema.Roles.Tool || last.Content != missingStep1202 {
				t.Fatalf("the Agent read %+v; want the correction", last)
			}
			if reply.Content != "先选一个方向。" {
				t.Fatalf("reply = %q; the correction is the Agent's to read only", reply.Content)
			}
			if len(store.choices) != 1 || store.choices[0].CallID != reply.ToolCalls[1].ID {
				t.Fatalf("cards = %+v; want the second call's only", store.choices)
			}
			run("选择", func(userID string) {
				card := &store.choices[0]
				card.State, card.AnswerOptionID = chat.ChoiceAnswered, tc.pick
				card.AnswerSource, card.AnswerMessageID = chat.ChoiceAnsweredOnCard, userID
			})
			if !slices.Equal(executor.calls, tc.want) {
				t.Fatalf("ran %v after picking %s, want %v", executor.calls, tc.pick, tc.want)
			}
		})
	}
}
