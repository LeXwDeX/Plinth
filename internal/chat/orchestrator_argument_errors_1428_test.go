package chat_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// failingToolExecutor answers the first call with a scripted failure and the
// later ones with success.
type failingToolExecutor struct {
	result chat.ToolResult
	err    error
	calls  int
}

func (e *failingToolExecutor) Execute(context.Context, chat.ToolCommand, func(chat.ToolObservation) error) (chat.ToolResult, error) {
	e.calls++
	if e.calls == 1 {
		return e.result, e.err
	}
	return chat.ToolResult{AgentContent: "submitted"}, nil
}

// #1428: a tool that could not read an argument stopped before its submission.
// The Agent used to read an empty result; it now reads the reason and that
// nothing was submitted or charged, and the corrected call runs in the same
// reply, which is not a failed one.
func TestArgumentErrorBeforeSubmissionReachesTheAgent1428(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	const reason = "parameter_reasons must be an object"
	for _, test := range []struct {
		name, locale string
		custom       bool
		want         []string
	}{
		{"default locale", "", false, []string{reason, "没有提交", "没有扣费"}},
		{"English", "en", false, []string{reason, "nothing was submitted", "nothing was charged"}},
		{"custom Catalog without the optional text", "", true, []string{reason, "configured arguments invalid"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newHungTurn(t, func(schema *catalog.ChatSchema) {
				configuredRejectionTexts(schema)
				if test.custom {
					schema.Presentation.Messages.ToolArgumentsSchemaInvalid = ""
				}
			})
			h.texts = texts
			tool := h.schema.Tools[0].Name
			agent := &scriptedAgent{responses: []agents.Completion{
				{ToolCalls: []agents.ToolCall{budgetCall("raw-1", tool, "leaky secret prompt")}},
				{ToolCalls: []agents.ToolCall{budgetCall("raw-2", tool, "two")}},
				{Content: "configured reply"},
			}}
			tools := &failingToolExecutor{result: chat.ToolResult{NoSubmission: true}, err: &chat.ToolArgumentsError{Reason: reason}}
			command := h.start(chat.TurnOptions{Locale: test.locale})
			if err := h.process(command, agent, tools); err != nil {
				t.Fatal(err)
			}
			if tools.calls != 2 || len(agent.requests) != 3 {
				t.Fatalf("calls = %d, requests = %d", tools.calls, len(agent.requests))
			}
			results := toolResults(h.schema, agent.requests[1])
			if len(results) != 1 {
				t.Fatalf("tool results = %#v", results)
			}
			for _, want := range test.want {
				if !strings.Contains(results[0].Content, want) {
					t.Fatalf("the Agent read %q, want %q", results[0].Content, want)
				}
			}
			wantTurnEnd(t, h.turn(command), "configured-turn-done", configuredEndReasons.Completed)
			if logs := h.logs.String(); !strings.Contains(logs, reason) || strings.Contains(logs, "leaky secret") {
				t.Fatalf("log = %s", logs)
			}
		})
	}
}

// A failure that is not an argument error is not called free of charge, but
// the Agent never reads an empty result either.
func TestOtherToolFailureIsNeitherEmptyNorCalledFree1428(t *testing.T) {
	h := newHungTurn(t, configuredRejectionTexts)
	agent := &scriptedAgent{responses: []agents.Completion{
		{ToolCalls: []agents.ToolCall{budgetCall("raw-1", h.schema.Tools[0].Name, "one")}},
		{Content: "configured reply"},
	}}
	command := h.start()
	if err := h.process(command, agent, &failingToolExecutor{
		result: chat.ToolResult{NoSubmission: true}, err: errors.New("storage failed")}); err != nil {
		t.Fatal(err)
	}
	results := toolResults(h.schema, agent.requests[1])
	want := h.schema.Presentation.Messages.GenerationError
	if len(results) != 1 || want == "" || results[0].Content != want {
		t.Fatalf("tool results = %#v, want %q", results, want)
	}
}

// An argument error without the proof that nothing was submitted keeps the
// call unconfirmed: the turn waits for its Task and tells the Agent nothing.
func TestArgumentErrorOfAnUnprovenSubmissionStaysUnconfirmed1428(t *testing.T) {
	h := newHungTurn(t, configuredRejectionTexts)
	tool := paidToolName(t, h.schema)
	agent := &scriptedAgent{responses: []agents.Completion{
		{ToolCalls: []agents.ToolCall{budgetCall("raw-1", tool, "one")}},
		{Content: "configured reply"},
	}}
	command := h.start()
	if err := h.process(command, agent, &failingToolExecutor{err: &chat.ToolArgumentsError{Reason: "configured reason"}}); err != nil {
		t.Fatal(err)
	}
	if turn := h.turn(command); len(agent.requests) != 1 || len(turn.Checkpoint.Unconfirmed) != 1 {
		t.Fatalf("requests = %d, checkpoint = %+v", len(agent.requests), turn.Checkpoint)
	}
}

// A call refused for its arguments did not run the tool, like one refused
// before the tool is asked: it does not cover a claim that the step was
// started (#1405).
func TestCallRefusedForItsArgumentsDoesNotCoverTheClaim1428(t *testing.T) {
	schema := configuredChatSchema(t)
	service := newChatService(t, newMemoryChatRepository())
	tool := schema.Tools[0].Name
	agent := &runeAgent{responses: []agents.Completion{
		{Content: "开始。", ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "one")}},
		{Content: "已经在做了。" + note1405(copiedNote1405, tool)},
	}}
	command, err := processOnce(t, service, schema, agent, &failingToolExecutor{
		result: chat.ToolResult{NoSubmission: true}, err: &chat.ToolArgumentsError{Reason: "configured reason"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.requests) != 3 {
		t.Fatalf("requests = %d, want the claim sent back once", len(agent.requests))
	}
	if reply := storedReply(t, service, command); strings.Count(reply.Content, notStarted1405) != 1 {
		t.Fatalf("reply = %q", reply.Content)
	}
}
