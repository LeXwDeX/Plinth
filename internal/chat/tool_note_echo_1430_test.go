package chat_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
)

// brokenAgent1430 answers from its script; a nil answer is a stream that breaks
// off after a few words.
type brokenAgent1430 struct {
	responses []*agents.Completion
	requests  int
}

func (agent *brokenAgent1430) Stream(_ context.Context, _ agents.Request, emit func(agents.Delta) error) (agents.Completion, error) {
	answer := agent.responses[min(agent.requests, len(agent.responses)-1)]
	agent.requests++
	if answer == nil {
		_ = emit(agents.Delta{Content: "现在"})
		return agents.Completion{}, errors.New("upstream broke off")
	}
	if answer.Content != "" {
		if err := emit(agents.Delta{Content: answer.Content}); err != nil {
			return agents.Completion{}, err
		}
	}
	return *answer, nil
}

func (*brokenAgent1430) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "title"}, nil
}

// #1430: the round that sends the Agent back for a copied note breaks off or
// answers nothing. The reply was already written, so it ends as it would without
// that round: not failed, saying that nothing started, with the Tasks it has.
func TestABrokenCorrectionLeavesTheReplyDone_1430(t *testing.T) {
	schema := configuredChatSchema(t)
	ran, claimed := schema.Tools[0].Name, schema.Tools[1].Name
	written := &agents.Completion{Content: claimedWords + note1405(copiedNote1405, claimed)}
	paid := &agents.Completion{Content: "先画图。", ToolCalls: []agents.ToolCall{budgetCall("c1", ran, "paint")}}
	for name, correction := range map[string]*agents.Completion{"broken off": nil, "empty": {}, "empty, cut": {FinishReason: agents.FinishLength}} {
		for _, script := range [][]*agents.Completion{{written, correction}, {paid, written, correction}} {
			service := newChatService(t, newMemoryChatRepository())
			agent := &brokenAgent1430{responses: script}
			command, err := processOnce(t, service, schema, agent, taskExecutor1405{})
			if err != nil {
				t.Fatal(err)
			}
			reply := storedReply(t, service, command)
			turn, err := service.GetTurn(t.Context(), command.OwnerID, command.SessionID, command.AssistantMessageID)
			if err != nil {
				t.Fatal(err)
			}
			messages := schema.Presentation.Messages
			if agent.requests != len(script) || turn.EndReason != configuredEndReasons.Completed ||
				!strings.Contains(reply.Content, claimedWords) || strings.Count(reply.Content, notStarted1405) != 1 ||
				strings.Contains(reply.Content, "现在") || strings.Contains(reply.Content, messages.AgentEmptyResponse) || strings.Contains(reply.Content, messages.AgentReplyTruncated) {
				t.Errorf("%s: requests = %d, end = %q, reply = %q", name, agent.requests, turn.EndReason, reply.Content)
			}
			if len(script) == 3 && (len(reply.ToolCalls) != 1 || reply.ToolCalls[0].TaskID != "task-"+reply.ToolCalls[0].ID) {
				t.Errorf("%s: calls = %+v; want the submitted Task kept", name, reply.ToolCalls)
			}
		}
	}
}

// The correction made the call and the round after it broke off: the submitted
// Task stays and the reply says it was interrupted, as after any other call.
func TestABreakAfterTheCorrectedCallKeepsItsTask_1430(t *testing.T) {
	schema := configuredChatSchema(t)
	tool := schema.Tools[0].Name
	service := newChatService(t, newMemoryChatRepository())
	agent := &brokenAgent1430{responses: []*agents.Completion{
		{Content: claimedWords + note1405(copiedNote1405, tool)},
		{Content: "补上。", ToolCalls: []agents.ToolCall{budgetCall("c1", tool, "paint")}},
		nil,
	}}
	command, err := processOnce(t, service, schema, agent, taskExecutor1405{})
	if err != nil {
		t.Fatal(err)
	}
	reply := storedReply(t, service, command)
	turn, err := service.GetTurn(t.Context(), command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].TaskID == "" || strings.Contains(reply.Content, notStarted1405) || turn.EndReason != configuredEndReasons.Error {
		t.Fatalf("end = %q, reply = %+v", turn.EndReason, reply)
	}
}
