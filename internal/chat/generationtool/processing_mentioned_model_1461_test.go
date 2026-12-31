package generationtool_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1461: the model the person picked with `@` is the one a step runs on,
// whatever the workspace has selected and whatever the Agent would guess.

const unnamedArguments = `{"step":"mesh-segmentation","offering_id":"hyper3d/bang/rodin-task"}`

// twoRodins holds two models the same step accepts.
func twoRodins(t *testing.T) *processingHarness {
	h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task {
		second := rodinTask(h)
		second.ID = "rodin-2"
		return []generation.Task{rodinTask(h), second}
	})
	h.nothingSelected = true
	return h
}

func twoRodinHistory(texts ...string) []chat.Message {
	history := []chat.Message{{Role: "assistant", Attachments: []chat.Attachment{
		{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"},
		{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-2"}}}}
	for _, text := range texts {
		history = append(history, chat.Message{Role: "user", Content: text})
	}
	return history
}

var secondSelected = chat.TurnOptions{Selection: []chat.Attachment{
	{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-2"}}}

func TestACallWithoutASourceRunsOnTheMentionedModel(t *testing.T) {
	t.Parallel()
	for _, options := range []chat.TurnOptions{{}, secondSelected} {
		h := twoRodins(t)
		result, _ := h.runWith("owner-a", "session-a", "process_model", unnamedArguments, twoRodinHistory("把@model1分割成部件"), options)
		if result.NoSubmission || h.frozenInput(0)["source_task"] != "rodin-1" {
			t.Fatalf("result = %s", result.AgentContent)
		}
	}
	// Without a mention the selected model stays the default.
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", unnamedArguments, twoRodinHistory("把@model1分割成部件", "这个也分割"), secondSelected)
	if result.NoSubmission || h.frozenInput(0)["source_task"] != "rodin-2" {
		t.Fatalf("selected model: %s", result.AgentContent)
	}
}

func TestSeveralMentionedModelsAreNamedOneByOne(t *testing.T) {
	t.Parallel()
	text := "@model1 和 @model2 都分割成部件"
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", unnamedArguments, twoRodinHistory(text), secondSelected)
	h.expectRejected(result, "source_task_id")
	for handle, task := range map[string]string{"@model1": "rodin-1", "@model2": "rodin-2"} {
		h := twoRodins(t)
		arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"`+handle+`",`, 1)
		result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, twoRodinHistory(text), chat.TurnOptions{})
		if result.NoSubmission || h.frozenInput(0)["source_task"] != task {
			t.Fatalf("%s: %s", handle, result.AgentContent)
		}
	}
}

func TestAPaidStepOnAnotherModelThanTheMentionedOneAsksFirst(t *testing.T) {
	t.Parallel()
	arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model2",`, 1)
	for name, options := range map[string]chat.TurnOptions{"nothing selected": {}, "the other one selected": secondSelected} {
		h := twoRodins(t)
		result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, twoRodinHistory("把 @model1 分割成部件"), options)
		content := h.content(result)
		message, _ := content["error"].(string)
		if !result.NoSubmission || len(h.gateway.frozen) != 0 || content["source_confirmation_required"] != true ||
			!strings.Contains(message, "@model1") || !strings.Contains(message, "@model2") {
			t.Fatalf("%s: %v", name, content)
		}
	}
	// One answer is enough to go on.
	h := twoRodins(t)
	history := append(twoRodinHistory("把 @model1 分割成部件"),
		chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "process_model", Arguments: []byte(arguments)}}},
		chat.Message{Role: "user", Content: "可以"})
	if result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, history, chat.TurnOptions{}); result.NoSubmission {
		t.Fatalf("answered question asked again: %s", result.AgentContent)
	}
}

func TestACardAnswerKeepsTheMentionedModel(t *testing.T) {
	t.Parallel()
	h := twoRodins(t)
	quote, err := budget.ParseAmount("hyper3d.credit", "Hyper3D credits", "0.5")
	if err != nil {
		t.Fatal(err)
	}
	command := func(arguments string) chat.ToolCommand {
		return chat.ToolCommand{History: twoRodinHistory("把 @model1 分割成部件", "用 Bang"), Options: secondSelected,
			ChoiceScope: &chat.ChoiceScope{ChoiceID: "card", OptionID: "bang", OptionLabel: "用 Bang", Quote: &quote,
				Step: &chat.ChoiceStep{Tool: "process_model", Capability: "mesh-segmentation", Model: "hyper3d/bang/rodin-task"}},
			OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Tool: h.tool("process_model"), Call: agents.ToolCall{ID: "card-call-" + arguments[2:8], Name: "process_model", Arguments: []byte(arguments)}}
	}
	for _, arguments := range []string{unnamedArguments, strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model1",`, 1)} {
		h.gateway.frozen = nil
		result, _ := h.execute(command(arguments))
		if result.NoSubmission || h.frozenInput(0)["source_task"] != "rodin-1" {
			t.Fatalf("%s: %+v", arguments, result)
		}
	}
	// An answer that names a model that cannot be used is no yes to @model1.
	for _, arguments := range []string{unnamedArguments, strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model1",`, 1)} {
		h.gateway.frozen = nil
		unavailable := command(arguments)
		unavailable.Call.ID += "-unavailable"
		unavailable.History = twoRodinHistory("把 @model1 分割成部件", "用 Bang，改成 @3Dv9")
		unavailable.Options.UnavailableModels = []string{"@3Dv9"}
		if result, _ := h.execute(unavailable); !result.NoSubmission || len(h.gateway.frozen) != 0 {
			t.Fatalf("unavailable mention ran on @model1: %s", result.AgentContent)
		}
	}
	// The model selected by now is not the one the card was about.
	h.gateway.frozen = nil
	other := command(strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model2",`, 1))
	other.Call.ID = "card-call-other"
	result, _ := h.execute(other)
	if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
		t.Fatalf("selected model replaced the named one: %s", result.AgentContent)
	}
}

func TestAnUnavailableMentionNeverFallsBackToTheSelectedModel(t *testing.T) {
	t.Parallel()
	h := twoRodins(t)
	options := secondSelected
	options.UnavailableModels = []string{"@3Dv9"}
	result, _ := h.runWith("owner-a", "session-a", "process_model", unnamedArguments, twoRodinHistory("把 @3Dv9 分割成部件"), options)
	h.expectRejected(result, "source_task_id")
	// Nor when the Agent writes the selected model itself.
	history := twoRodinHistory("把 @3Dv9 分割成部件")
	history[1].Attachments = secondSelected.Selection
	for _, source := range []string{"@model2", "@selected"} {
		h := twoRodins(t)
		arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"`+source+`",`, 1)
		result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, history, options)
		message, _ := h.content(result)["error"].(string)
		if !result.NoSubmission || len(h.gateway.frozen) != 0 || !strings.Contains(message, "@3Dv9") {
			t.Fatalf("%s: %s", source, result.AgentContent)
		}
	}
	// Nor when it answers the question about the model the Agent repeats.
	h = twoRodins(t)
	arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model2",`, 1)
	asked := append(twoRodinHistory("分割成部件"),
		chat.Message{Role: "assistant", Content: "用 @model2？", ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "process_model", Arguments: []byte(arguments)}}},
		chat.Message{Role: "user", Content: "用 @3Dv9"})
	if result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, asked,
		chat.TurnOptions{UnavailableModels: []string{"@3Dv9"}}); !result.NoSubmission || len(h.gateway.frozen) != 0 {
		t.Fatalf("an unavailable model taken for a yes: %s", result.AgentContent)
	}
}

// A plan the person approved goes on with its own steps: the service writes
// that turn's text, so a handle in it asks nothing.
func TestAnApprovedPlanIsNotAskedAboutItsHandles(t *testing.T) {
	t.Parallel()
	h := twoRodins(t)
	arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model2",`, 1)
	result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, twoRodinHistory("继续：@model1 已减面"),
		chat.TurnOptions{PlanContinuation: "plan"})
	if result.NoSubmission {
		t.Fatalf("approved plan interrupted: %s", result.AgentContent)
	}
}

// A service card has no ChoiceScope: its answer still goes on with the model
// named before the card, not with the one selected by now, on the card or typed.
func TestAServiceCardKeepsTheMentionedModel(t *testing.T) {
	t.Parallel()
	for _, onCard := range []bool{true, false} {
		h, repo := choiceHarness(t, "auto")
		h.nothingSelected = true
		if _, err := repo.InsertMessageIfAbsent(context.Background(), "owner-a", chat.Message{ID: "turn-a", SessionID: "session-a",
			Role: "assistant", Content: "reply", CreatedAt: time.Now().UTC()}, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		selected := chat.TurnOptions{Selection: []chat.Attachment{{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "meshy-1"}}}
		history := []chat.Message{{Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}, selected.Selection[0]}},
			{ID: "u-1", Role: "user", Content: "把 @model1 分割成部件"}}
		const unnamed = `{"step":"mesh-segmentation"}`
		if result, _ := h.runWith("owner-a", "session-a", "process_model", unnamed, history, selected); h.content(result)["choice_required"] != true {
			t.Fatalf("no card: %s", result.AgentContent)
		}
		card := h.cards(repo)[0]
		if !strings.Contains(string(card.Options[0].Arguments), `"source_task_id":"@model1"`) {
			t.Fatalf("the card forgot its model: %s", card.Options[0].Arguments)
		}
		history = append(history, chat.Message{ID: "turn-a", Role: "assistant", ToolCalls: []chat.ToolCall{{ID: "call-1", Name: "process_model", Arguments: []byte(unnamed)}}},
			chat.Message{ID: "u-2", Role: "user", Content: "第一个"})
		arguments := []string{string(card.Options[0].Arguments)}
		if onCard {
			if _, err := repo.AnswerChoice(context.Background(), "owner-a", "session-a", card.ID, chat.ChoiceRecord{OptionID: card.Options[0].ID,
				Source: chat.ChoiceAnsweredOnCard, MessageID: "u-2", AnsweredAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			arguments = append(arguments, `{"step":"mesh-segmentation","offering_id":"`+card.Options[0].ID+`"}`)
		}
		for _, call := range arguments {
			h.gateway.frozen = nil
			result, _ := h.runWith("owner-a", "session-a", "process_model", call, history, selected)
			if source, _ := h.content(result)["source_model"].(map[string]any); result.NoSubmission || source["task_id"] != "rodin-1" {
				t.Fatalf("on card %v, %s: %s", onCard, call, result.AgentContent)
			}
		}
	}
}

func TestAPartOfAModelIsNotTheWholeModel(t *testing.T) {
	t.Parallel()
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", unnamedArguments, twoRodinHistory("把 @model1#3 分割成部件"), secondSelected)
	h.expectRejected(result, "source_task_id")
}
