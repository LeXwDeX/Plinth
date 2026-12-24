package chat_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The copied notes of the failed sampling run (#1405).
const (
	copiedNote1405  = "（上一轮已调用工具: %s×9）"
	thisTurnNote    = "（本轮已调用工具: %s×9）"
	notStarted1405  = "没有真正开始"
	claimedWords    = "按清单开始，9 个部件各一张。"
	correctedMarker = "平台提示"
)

func note1405(template, tool string) string { return strings.ReplaceAll(template, "%s", tool) }

// runeAgent streams each scripted answer one rune at a time, so every note is
// split across deltas; past the script it repeats the last answer.
type runeAgent struct {
	responses []agents.Completion
	requests  []agents.Request
}

func (agent *runeAgent) Stream(_ context.Context, request agents.Request, emit func(agents.Delta) error) (agents.Completion, error) {
	answer := agent.responses[min(len(agent.requests), len(agent.responses)-1)]
	agent.requests = append(agent.requests, request)
	for _, char := range answer.Content {
		if err := emit(agents.Delta{Content: string(char)}); err != nil {
			return agents.Completion{}, err
		}
	}
	return answer, nil
}

func (*runeAgent) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "title"}, nil
}

func streamedText1405(t *testing.T, service *chat.Service, schema catalog.ChatSchema, command chat.ProcessTurn) string {
	t.Helper()
	subscription, err := service.Subscribe(context.Background(), command.OwnerID, command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	var text strings.Builder
	for _, event := range subscription.Replay {
		if event.Data[schema.Stream.EventFields.Type] == schema.Stream.EventTypes.Text {
			text.WriteString(event.Data[schema.Stream.EventFields.Content].(string))
		}
	}
	return text.String()
}

func requestText1405(message agents.Message) string {
	text := message.Content
	for _, part := range message.Parts {
		text += part.Text
	}
	return text
}

// A copied note without its call is neither streamed nor stored, and the Agent
// goes back once, in the same reply, and makes the call.
func TestCopiedToolNoteIsHiddenAndTheCallIsMadeInTheSameReply_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	inUse := strings.ReplaceAll(schema.Context.ToolCallNote, "{tools}", "%s, %s")
	for _, template := range []string{copiedNote1405, thisTurnNote, inUse} {
		service := newChatService(t, newMemoryChatRepository())
		tool := schema.Tools[0].Name
		agent := &runeAgent{responses: []agents.Completion{
			{Content: claimedWords + "\n" + note1405(template, tool)},
			{Content: "现在开始。", ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "paint")}},
			{Content: "画好了。"},
		}}
		tools := &recordingToolExecutor{commands: make(chan chat.ToolCommand, 8)}
		command, err := processOnce(t, service, schema, agent, tools)
		if err != nil {
			t.Fatal(err)
		}
		if executed := drainPrompts(tools); executed != "paint" {
			t.Fatalf("executed %q, want the one call", executed)
		}
		reply := storedReply(t, service, command)
		if want := claimedWords + "\n\n现在开始。\n\n画好了。"; reply.Content != want {
			t.Fatalf("stored = %q, want %q", reply.Content, want)
		}
		streamed := streamedText1405(t, service, schema, command)
		if strings.Contains(streamed, "已调用工具") || strings.Contains(streamed, tool) || strings.ContainsAny(streamed, "（[") {
			t.Fatalf("streamed = %q", streamed)
		}
		for _, words := range []string{claimedWords, "现在开始。", "画好了。"} {
			if !strings.Contains(streamed, words) {
				t.Fatalf("streamed = %q lacks %q", streamed, words)
			}
		}
		if len(agent.requests) != 3 {
			t.Fatalf("requests = %d, want 3", len(agent.requests))
		}
		sent := agent.requests[1].Messages
		last, before := sent[len(sent)-1], sent[len(sent)-2]
		if last.Role != schema.Roles.User || !strings.Contains(last.Content, correctedMarker) || !strings.Contains(last.Content, tool) ||
			before.Role != schema.Roles.Assistant || before.Content != claimedWords || len(before.ToolCalls) != 0 {
			t.Fatalf("correction = %#v after %#v", last, before)
		}
	}
}

// The copied note may name another tool than the one the reply called: the claimed
// one, here the brief tool, never ran, so the reply is still sent back once.
func TestCopiedNoteOfAnotherToolIsSentBackOnce_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	const claimed = "update_production_brief"
	if !slices.ContainsFunc(schema.AgentTools, func(tool catalog.ChatAgentToolSchema) bool { return tool.Name == claimed }) {
		t.Fatalf("no tool %q", claimed)
	}
	service := newChatService(t, newMemoryChatRepository())
	agent := &runeAgent{responses: []agents.Completion{
		{Content: "先画图。", ToolCalls: []agents.ToolCall{budgetCall("c1", schema.Tools[0].Name, "paint")}},
		{Content: "简报写好了。" + note1405(copiedNote1405, claimed)},
		{Content: "已记录。" + note1405(copiedNote1405, claimed)},
	}}
	tools := &recordingToolExecutor{commands: make(chan chat.ToolCommand, 8)}
	command, err := processOnce(t, service, schema, agent, tools)
	if err != nil {
		t.Fatal(err)
	}
	if executed := drainPrompts(tools); executed != "paint" || len(agent.requests) != 3 {
		t.Fatalf("executed %q in %d requests, want one call and one correction", executed, len(agent.requests))
	}
	sent := agent.requests[2].Messages
	if last := sent[len(sent)-1]; last.Role != schema.Roles.User || !strings.Contains(last.Content, correctedMarker) ||
		!strings.Contains(last.Content, claimed) || strings.Contains(last.Content, schema.Tools[0].Name) {
		t.Fatalf("correction = %#v", last)
	}
	if reply := storedReply(t, service, command); strings.Contains(reply.Content, "已调用工具") || strings.Count(reply.Content, notStarted1405) != 1 {
		t.Fatalf("reply = %q", reply.Content)
	}
}

// A model that keeps copying the note is sent back once only, and the reply
// says that nothing started.
func TestCopiedToolNoteIsCorrectedOnlyOnce_1405(t *testing.T) {
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	agent := &runeAgent{responses: []agents.Completion{{Content: claimedWords + "\n" + note1405(copiedNote1405, tool)}}}
	tools := &recordingToolExecutor{commands: make(chan chat.ToolCommand, 8)}
	command, err := processOnce(t, service, schema, agent, tools)
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(agent.requests))
	}
	reply := storedReply(t, service, command)
	if strings.Contains(reply.Content, "已调用工具") || strings.Count(reply.Content, notStarted1405) != 1 || len(reply.ToolCalls) != 0 {
		t.Fatalf("reply = %q", reply.Content)
	}
}

// A reply that is nothing but the note leaves no empty assistant message and no
// two user messages in a row.
func TestCopiedToolNoteAloneKeepsTheRequestLegal_1405(t *testing.T) {
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	agent := &runeAgent{responses: []agents.Completion{{Content: note1405(copiedNote1405, schema.Tools[0].Name)}}}
	command, err := processOnce(t, service, schema, agent, noToolExecutor{})
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(agent.requests))
	}
	sent := agent.requests[1].Messages
	if len(sent) != 2 || sent[1].Role != schema.Roles.User || !strings.HasPrefix(sent[1].Content, "draw") ||
		!strings.Contains(sent[1].Content, correctedMarker) {
		t.Fatalf("correction request = %#v", sent)
	}
	if reply := storedReply(t, service, command); !strings.Contains(reply.Content, notStarted1405) || strings.Contains(reply.Content, "已调用工具") {
		t.Fatalf("reply = %q", reply.Content)
	}
}

// A reply that did make the call is not sent back: the note is only removed, so
// a paid step never runs twice.
func TestCopiedToolNoteOfAMadeCallIsOnlyRemoved_1405(t *testing.T) {
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	agent := &runeAgent{responses: []agents.Completion{
		{Content: "开始。", ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "paint")}},
		{Content: "画好了。\n" + note1405(copiedNote1405, tool)},
	}}
	tools := &recordingToolExecutor{commands: make(chan chat.ToolCommand, 8)}
	command, err := processOnce(t, service, schema, agent, tools)
	if err != nil {
		t.Fatal(err)
	}
	if executed := drainPrompts(tools); executed != "paint" || len(agent.requests) != 2 {
		t.Fatalf("executed %q in %d requests", executed, len(agent.requests))
	}
	if reply := storedReply(t, service, command); reply.Content != "开始。\n\n画好了。" {
		t.Fatalf("reply = %q", reply.Content)
	}
}

// Words that only mention a tool, or look like the note without its exact
// shape, are the reply's own: nothing is removed and nothing is sent back.
func TestOrdinaryMentionOfAToolIsLeftAlone_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	for _, words := range []string{
		"我会用 " + tool + " 来画（上一轮已调用工具）。",
		"（上一轮已调用工具: 画图工具，共 9 次）还没有结果。",
		"[平台记录] 与 (上一轮已调用工具: " + tool + ") 都只是说明。",
		"未写完的（上一轮已调用工具: " + tool,
	} {
		service := newChatService(t, newMemoryChatRepository())
		agent := &runeAgent{responses: []agents.Completion{{Content: words}}}
		command, err := processOnce(t, service, schema, agent, noToolExecutor{})
		if err != nil {
			t.Fatal(err)
		}
		if reply := storedReply(t, service, command); reply.Content != words || len(agent.requests) != 1 {
			t.Fatalf("reply = %q in %d requests", reply.Content, len(agent.requests))
		}
		if streamed := streamedText1405(t, service, schema, command); streamed != words {
			t.Fatalf("streamed = %q, want %q", streamed, words)
		}
	}
}

// suspendOnceExecutor suspends the turn on its first call, as an approval card
// does, and runs every later one.
type suspendOnceExecutor struct{ calls int }

func (executor *suspendOnceExecutor) Execute(context.Context, chat.ToolCommand, func(chat.ToolObservation) error) (chat.ToolResult, error) {
	executor.calls++
	if executor.calls == 1 {
		return chat.ToolResult{}, chat.ErrTurnSuspended
	}
	return chat.ToolResult{AgentContent: `{}`}, nil
}

// The one correction is kept with the checkpoint: a reply resumed after a wait
// (or a restart) is not sent back a second time.
func TestCopiedToolNoteCorrectionSurvivesAResume_1405(t *testing.T) {
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	claimed, other := schema.Tools[0].Name, schema.Tools[1].Name
	agent := &runeAgent{responses: []agents.Completion{
		{Content: claimedWords + note1405(copiedNote1405, claimed)},
		{ToolCalls: []agents.ToolCall{budgetCall("c1", other, "look")}},
		{Content: "已开始。" + note1405(copiedNote1405, claimed)},
	}}
	command, err := processOnce(t, service, schema, agent, &suspendOnceExecutor{})
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.requests) != 2 {
		t.Fatalf("requests before the wait = %d, want 2", len(agent.requests))
	}
	resumed, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: agent, Tools: noToolExecutor{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := resumed.Process(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	if len(agent.requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(agent.requests))
	}
	if reply := storedReply(t, service, command); strings.Contains(reply.Content, "已调用工具") || !strings.Contains(reply.Content, notStarted1405) {
		t.Fatalf("reply = %q", reply.Content)
	}
}

// Earlier replies reach the model without any tool note in the Agent's own
// words, also when one was stored with a copied note; the record of the calls
// goes with the person's next message, and no tool call is left dangling.
func TestHistoryCarriesToolRecordsOutsideTheAgentsWords_1405(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	agent := &runeAgent{responses: []agents.Completion{{Content: "好。"}}}
	for _, stored := range []chat.Message{
		{Content: "画好了。", ToolCalls: []chat.ToolCall{{ID: "c1", Name: tool, Arguments: []byte(`{}`)}}},
		{Content: claimedWords + "\n" + note1405(copiedNote1405, tool)},
		{Content: note1405(copiedNote1405, tool)},
	} {
		runBudgetTurn(t, service, schema, agent, noToolExecutor{}, &session)
		messages, err := service.ListMessages(ctx, "owner-a", session.ID)
		if err != nil {
			t.Fatal(err)
		}
		reply := messages[len(messages)-1]
		reply.Content, reply.ToolCalls = stored.Content, stored.ToolCalls
		if err := service.UpdateMessage(ctx, "owner-a", reply); err != nil {
			t.Fatal(err)
		}
	}
	runBudgetTurn(t, service, schema, agent, noToolExecutor{}, &session)
	sent := agent.requests[len(agent.requests)-1].Messages
	if len(sent) != 8 {
		t.Fatalf("messages = %d, want the system prompt and 7 turns", len(sent))
	}
	for index, message := range sent {
		if len(message.ToolCalls) != 0 || index > 0 && message.Role == sent[index-1].Role {
			t.Fatalf("message %d = %#v", index, message)
		}
		if message.Role != schema.Roles.Assistant {
			continue
		}
		if text := requestText1405(message); text == "" || strings.Contains(text, tool) || strings.Contains(text, "调用") {
			t.Fatalf("the Agent's own message %d reads %q", index, text)
		}
	}
	if text := requestText1405(sent[3]); !strings.Contains(text, tool) {
		t.Fatalf("the next user message lacks the tool record: %q", text)
	}
	if text := requestText1405(sent[5]); strings.Contains(text, tool) {
		t.Fatalf("a reply without calls left a tool record: %q", text)
	}
}

// runNoteTurn1405 runs one scripted turn and returns its stored reply and how
// often the Agent was asked.
func runNoteTurn1405(t *testing.T, service *chat.Service, session *chat.Session, tools chat.ToolExecutor, responses ...agents.Completion) (chat.Message, int) {
	t.Helper()
	agent := &runeAgent{responses: responses}
	reply := runBudgetTurn(t, service, configuredChatSchema(t), agent, tools, session)
	return reply, len(agent.requests)
}

// taskExecutor1405 submits a Task for every call, or hands the call to onCall.
type taskExecutor1405 struct{ onCall func(chat.ToolCommand) }

func (executor taskExecutor1405) Execute(_ context.Context, command chat.ToolCommand, _ func(chat.ToolObservation) error) (chat.ToolResult, error) {
	if executor.onCall != nil {
		executor.onCall(command)
		return chat.ToolResult{AgentContent: `{}`}, nil
	}
	return chat.ToolResult{TaskID: "task-" + command.Call.ID, AgentContent: `{}`}, nil
}

// A reply whose only words are the note of a call it did make never asks the
// person to try again: that would submit the paid step twice.
func TestCopiedToolNoteAloneAfterACallIsNotAMissingResult_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	reply, requests := runNoteTurn1405(t, newChatService(t, newMemoryChatRepository()), nil, taskExecutor1405{},
		agents.Completion{ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "paint")}},
		agents.Completion{Content: note1405(thisTurnNote, tool)})
	messages := schema.Presentation.Messages
	if requests != 2 || !strings.Contains(reply.Content, messages.AgentEmptyResponse) || strings.Contains(reply.Content, messages.NoResult) {
		t.Fatalf("reply = %q in %d requests", reply.Content, requests)
	}
}

// The Task of one claimed tool does not stand for another claimed tool, in the
// round of the claim and in a later one.
func TestClaimedToolIsNotCoveredByAnotherClaimedToolsTask_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	ran, claimed := schema.Tools[0].Name, schema.Tools[1].Name
	call := []agents.ToolCall{budgetCall("c1", ran, "paint")}
	both := "（本轮已调用工具: " + ran + ", " + claimed + "）"
	for name, responses := range map[string][]agents.Completion{
		"same round":  {{Content: "都开始了。" + both, ToolCalls: call}, {Content: "好了。"}},
		"later round": {{Content: "开始。" + note1405(thisTurnNote, ran), ToolCalls: call}, {Content: "也开始了。" + note1405(thisTurnNote, claimed)}, {Content: "好了。"}},
	} {
		reply, requests := runNoteTurn1405(t, newChatService(t, newMemoryChatRepository()), nil, taskExecutor1405{}, responses...)
		if requests != 3 || !strings.Contains(reply.Content, notStarted1405) || len(reply.ToolCalls) != 1 {
			t.Errorf("%s: reply = %q in %d requests", name, reply.Content, requests)
		}
	}
}

// A call answered without running, here for broken arguments, is not a call
// the reply made.
func TestCallThatNeverRanDoesNotCoverTheClaim_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	reply, requests := runNoteTurn1405(t, newChatService(t, newMemoryChatRepository()), nil, taskExecutor1405{},
		agents.Completion{ToolCalls: []agents.ToolCall{{ID: "c1", Name: tool, Arguments: []byte(`{"prompt":`)}}},
		agents.Completion{Content: "已经开始画了。" + note1405(thisTurnNote, tool)})
	if requests != 3 || !strings.Contains(reply.Content, notStarted1405) {
		t.Fatalf("reply = %q in %d requests", reply.Content, requests)
	}
}

// After a Task of its own, a reply that repeats the platform's record of the
// previous reply is not sent back to pay for that step again.
func TestRepeatedRecordOfThePreviousReplyIsOnlyRemoved_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	before, now := schema.Tools[0].Name, schema.Tools[1].Name
	service := newChatService(t, newMemoryChatRepository())
	session, err := service.CreateSession(context.Background(), "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	runNoteTurn1405(t, service, &session, taskExecutor1405{},
		agents.Completion{Content: "画图。", ToolCalls: []agents.ToolCall{budgetCall("c1", before, "paint")}},
		agents.Completion{Content: "画好了。"})
	reply, requests := runNoteTurn1405(t, service, &session, taskExecutor1405{},
		agents.Completion{Content: "处理。", ToolCalls: []agents.ToolCall{budgetCall("c1", now, "work")}},
		agents.Completion{Content: "已提交处理。" + note1405(copiedNote1405, before)})
	if requests != 2 || reply.Content != "处理。\n\n已提交处理。" {
		t.Fatalf("reply = %q in %d requests", reply.Content, requests)
	}
}

// A reply that calls nothing and repeats the record of a step the previous reply
// did is sent back, but neither the Agent nor the person is told that the step
// was never done: doing it again would pay for it twice.
func TestRepeatedRecordWithoutACallDoesNotDenyTheEarlierStep_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	service := newChatService(t, newMemoryChatRepository())
	session, err := service.CreateSession(context.Background(), "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	runNoteTurn1405(t, service, &session, taskExecutor1405{},
		agents.Completion{Content: "画图。", ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "paint")}},
		agents.Completion{Content: "画好了。"})
	agent := &runeAgent{responses: []agents.Completion{
		{Content: "都已画好。" + note1405(copiedNote1405, tool)}, {Content: "上一轮已经画完。"},
	}}
	reply := runBudgetTurn(t, service, schema, agent, taskExecutor1405{}, &session)
	if len(agent.requests) != 2 || len(reply.ToolCalls) != 0 {
		t.Fatalf("reply = %#v in %d requests", reply, len(agent.requests))
	}
	sent := agent.requests[1].Messages
	for _, text := range []string{requestText1405(sent[len(sent)-1]), reply.Content} {
		if !strings.Contains(text, "之前的回复里已经做") || !strings.Contains(text, "重做") {
			t.Errorf("text denies the earlier step: %q", text)
		}
	}
}

// While a production plan of the reply waits for the person, the reply neither
// goes back nor asks for a message instead of the approval.
func TestCopiedToolNoteWhileAPlanWaitsIsOnlyRemoved_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	service := newChatService(t, newMemoryChatRepository())
	store := &pendingPlanStore{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: schema.ApprovalPolicy.Budget, Offerings: func() []generation.Offering { return nil }, Store: store,
	})
	propose := taskExecutor1405{onCall: func(command chat.ToolCommand) {
		store.set([]budget.ProductionBudget{{MessageID: command.AssistantMessageID}}, nil)
	}}
	reply, requests := runNoteTurn1405(t, service, nil, propose,
		agents.Completion{ToolCalls: []agents.ToolCall{budgetCall("c1", schema.Tools[1].Name, "plan")}},
		agents.Completion{Content: "计划在上面，请批准。" + note1405(thisTurnNote, schema.Tools[0].Name)})
	if requests != 2 || reply.Content != "计划在上面，请批准。" {
		t.Fatalf("reply = %q in %d requests", reply.Content, requests)
	}
}

// A note quoted in a code span or block is the reply's own text, also when the
// fence is split across deltas; a note after the block is still a copy.
func TestQuotedToolNoteStaysInCode_1405(t *testing.T) {
	schema := configuredChatSchema(t)
	note := note1405(copiedNote1405, schema.Tools[0].Name)
	for _, words := range []string{
		"标注写作 `" + note + "`，不是调用。",
		"标注写作 ``" + note + "``，或 `` a`b" + note + " ``。",
		"例子：\n```text\n甲\n" + note + "\n```\n完。",
		"例子：\n~~~text\n```\n" + note + "\n~~~\n完。",
		"例子：\n````\n```\n" + note + "\n````\n完。",
		"- 例子：\n    ```\n    ~~~\n" + note + "\n    ```\n完。",
	} {
		service := newChatService(t, newMemoryChatRepository())
		agent := &runeAgent{responses: []agents.Completion{{Content: words}}}
		command, err := processOnce(t, service, schema, agent, noToolExecutor{})
		if err != nil {
			t.Fatal(err)
		}
		reply, streamed := storedReply(t, service, command).Content, streamedText1405(t, service, schema, command)
		if reply != words || streamed != words || len(agent.requests) != 1 {
			t.Fatalf("stored %q, streamed %q, want %q in %d requests", reply, streamed, words, len(agent.requests))
		}
	}
	for _, code := range []string{"```\n甲\n```\n", "~~~\n```\n~~~\n", "用 ``a`b`` 和 ```c``` ", "用 `a`\n"} {
		reply, requests := runNoteTurn1405(t, newChatService(t, newMemoryChatRepository()), nil, noToolExecutor{},
			agents.Completion{Content: code + "开始。" + note})
		if requests != 2 || strings.Contains(reply.Content, "已调用工具") {
			t.Fatalf("reply = %q in %d requests", reply.Content, requests)
		}
	}
}

// The correction runs no tool, so it leaves the turn's tool rounds untouched.
func TestCorrectionLeavesTheToolRoundsToTheAgent_1405(t *testing.T) {
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	schema.Agent.MaxToolRoundsPerTurn = 2
	tool := schema.Tools[0].Name
	agent := &runeAgent{responses: []agents.Completion{
		{Content: claimedWords + note1405(copiedNote1405, tool)},
		{ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "one")}},
		{ToolCalls: []agents.ToolCall{budgetCall("c2", tool, "two")}},
		{ToolCalls: []agents.ToolCall{budgetCall("c3", tool, "three")}},
	}}
	tools := &recordingToolExecutor{commands: make(chan chat.ToolCommand, 8)}
	if _, err := processOnce(t, service, schema, agent, tools); err != nil {
		t.Fatal(err)
	}
	if executed := drainPrompts(tools); strings.Contains(executed, "three") || !strings.Contains(executed, "one") || !strings.Contains(executed, "two") {
		t.Fatalf("executed %q, want exactly the two allowed rounds", executed)
	}
}

// A Schema of before #1405 has no text for a wordless reply: a stored reply
// that is nothing but a copied note then keeps it, never an empty message.
func TestStoredNoteAloneStaysSendableWithoutThePlaceholder_1405(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	schema.Context.WordlessReply = ""
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	agent := &runeAgent{responses: []agents.Completion{{Content: "好。"}}}
	runBudgetTurn(t, service, schema, agent, noToolExecutor{}, &session)
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	reply := messages[len(messages)-1]
	reply.Content, reply.ToolCalls = note1405(copiedNote1405, schema.Tools[0].Name), nil
	if err := service.UpdateMessage(ctx, "owner-a", reply); err != nil {
		t.Fatal(err)
	}
	runBudgetTurn(t, service, schema, agent, noToolExecutor{}, &session)
	for index, message := range agent.requests[len(agent.requests)-1].Messages {
		if strings.TrimSpace(requestText1405(message)) == "" {
			t.Fatalf("message %d is empty: %#v", index, message)
		}
	}
}
