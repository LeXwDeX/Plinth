package agents_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
)

// #800: a call that names no tool is dropped; the other calls of the batch
// stay in their order, and a batch without such a call is returned as it is.
func TestUsableToolCallsDropOnlyTheCallsThatNameNoTool800(t *testing.T) {
	calls := []agents.ToolCall{
		{ID: "call-a", Name: "paint", Arguments: json.RawMessage(`{"prompt":"cat"}`)},
		{ID: "call-b"},
		{ID: "call-c", Name: "  ", Arguments: json.RawMessage(`{}`)},
		{ID: "call-d", Name: "list_assets"},
	}
	kept, dropped := agents.UsableToolCalls(calls)
	if len(kept) != 2 || kept[0].ID != "call-a" || kept[1].ID != "call-d" {
		t.Fatalf("kept = %#v", kept)
	}
	if !reflect.DeepEqual(dropped, []string{"call-b", "call-c"}) {
		t.Fatalf("dropped = %v", dropped)
	}
	if calls[1].ID != "call-b" {
		t.Fatalf("the input slice was changed: %#v", calls)
	}
	whole := calls[:1]
	if kept, dropped := agents.UsableToolCalls(whole); len(dropped) != 0 || &kept[0] != &whole[0] {
		t.Fatalf("a batch without a bad call = %#v, %v", kept, dropped)
	}
}

// #800: a stored assistant message that still carries a call naming no tool
// goes to the upstream without it and without the tool result that answers
// it; its other call and that call's result stay, and an assistant message
// left with nothing goes. The stored messages are not changed.
func TestSendableMessagesLeaveOutStoredCallsThatNameNoTool800(t *testing.T) {
	messages := []agents.Message{
		{Role: "user", Content: "paint a cat"},
		{Role: "assistant", ToolCalls: []agents.ToolCall{
			{ID: "good", Name: "paint", Arguments: json.RawMessage(`{}`)},
			{ID: "bad"},
		}},
		{Role: "tool", ToolCallID: "good", Content: "done"},
		{Role: "tool", ToolCallID: "bad", Content: "unknown tool"},
		{Role: "assistant", Content: "", ToolCalls: []agents.ToolCall{{ID: "bad-alone"}}},
		{Role: "tool", ToolCallID: "bad-alone", Content: "unknown tool"},
		{Role: "assistant", Content: "here it is"},
		{Role: "user", Content: "go on"},
	}
	sent, omitted := agents.SendableMessages(messages)
	if omitted != 2 {
		t.Fatalf("omitted = %d, want 2", omitted)
	}
	var shape []string
	for _, message := range sent {
		entry := message.Role + ":" + message.ToolCallID
		for _, call := range message.ToolCalls {
			entry += "+" + call.ID
		}
		shape = append(shape, entry)
	}
	want := []string{"user:", "assistant:+good", "tool:good", "assistant:", "user:"}
	if !reflect.DeepEqual(shape, want) {
		t.Fatalf("sent = %v, want %v", shape, want)
	}
	if len(messages[1].ToolCalls) != 2 || len(messages) != 8 {
		t.Fatalf("the stored messages were changed: %#v", messages)
	}
	clean := messages[:1]
	if out, omitted := agents.SendableMessages(clean); omitted != 0 || &out[0] != &clean[0] {
		t.Fatalf("a clean history = %#v, %d", out, omitted)
	}
}

// #800 review: a gateway that numbers the calls of every reply the same way
// gives a call that names no tool the ID of a kept call of an earlier reply.
// The result of the later call answers that later call, so it goes with it.
func TestSendableMessagesJudgeAResultByTheReplyItAnswers800(t *testing.T) {
	messages := []agents.Message{
		{Role: "user", Content: "paint a cat"},
		{Role: "assistant", ToolCalls: []agents.ToolCall{{ID: "call_0", Name: "paint", Arguments: json.RawMessage(`{}`)}}},
		{Role: "tool", ToolCallID: "call_0", Content: "done"},
		{Role: "assistant", ToolCalls: []agents.ToolCall{{ID: "call_0"}}},
		{Role: "tool", ToolCallID: "call_0", Content: "unknown tool"},
		{Role: "assistant", Content: "here it is"},
	}
	sent, omitted := agents.SendableMessages(messages)
	if omitted != 1 {
		t.Fatalf("omitted = %d, want 1", omitted)
	}
	var shape []string
	for _, message := range sent {
		entry := message.Role + ":" + message.ToolCallID
		for _, call := range message.ToolCalls {
			entry += "+" + call.ID
		}
		shape = append(shape, entry)
	}
	want := []string{"user:", "assistant:+call_0", "tool:call_0", "assistant:"}
	if !reflect.DeepEqual(shape, want) {
		t.Fatalf("sent = %v, want %v", shape, want)
	}
}
