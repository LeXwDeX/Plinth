package openaiv1

import (
	"encoding/json"
	"fmt"
	"strings"
)

// EmptyToolCallMarker, [[fake:empty-tool-call]] in the last user message of a
// request that offers tools, adds one more call to the reply: a call that has
// only its ID, no function name and no arguments, after the calls the tool
// markers ask for (alone when there are none). That is what the Agent kept in
// a session before #800 and then sent back, which the upstream refused with
// HTTP 400. A fake-only request convention, constructed from the #800 report
// (no committed sample): the stream sends the call as a fragment with an index
// and an id only, the body as a tool_calls item with an id and a type only.
const EmptyToolCallMarker = "[[fake:empty-tool-call]]"

// emptyToolCallAsked reports whether the reply carries the ID-only call: the
// marker in the last message, which is a user message, and tools offered (a
// follow-up round after the tool results is answered as usual).
func (r chatRequest) emptyToolCallAsked() bool {
	if len(r.Messages) == 0 || r.Messages[len(r.Messages)-1].Role != "user" || len(r.Tools) == 0 {
		return false
	}
	return strings.Contains(r.lastText(), EmptyToolCallMarker)
}

// requestToolCall is a tool call of an assistant message in the request, as
// the official request schema reads it (ChatCompletionMessageToolCall: id,
// type and function with name and arguments, all required).
type requestToolCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      *string `json:"name"`
		Arguments *string `json:"arguments"`
	} `json:"function"`
}

// toolCallRefusal is the 400 a request earns for the tool calls it sends back
// (#800), constructed from the official request schema
// (ChatCompletionRequestAssistantMessage.tool_calls: function.name and
// function.arguments are required, and a tool message answers a call of the
// assistant message before it); the wording follows the official API's
// invalid-parameter errors and is not a committed sample:
//   - a call without a name, or with an empty one;
//   - a call without arguments;
//   - a tool message whose tool_call_id answers no call sent before it.
func (r chatRequest) toolCallRefusal() (constraintRefusal, bool) {
	called := map[string]bool{}
	for index, message := range r.Messages {
		switch message.Role {
		case "assistant":
			for position, raw := range message.ToolCalls {
				var call requestToolCall
				if json.Unmarshal(raw, &call) != nil {
					continue
				}
				param := fmt.Sprintf("messages[%d].tool_calls[%d].function", index, position)
				switch {
				case call.Function.Name == nil:
					return newConstraintRefusal(fmt.Sprintf("Missing required parameter: '%s.name'.", param),
						param+".name", "missing_required_parameter"), true
				case *call.Function.Name == "":
					return newConstraintRefusal(fmt.Sprintf(
						"Invalid '%s.name': empty string. Expected a string with minimum length 1, but got an empty string instead.", param),
						param+".name", "empty_string"), true
				case call.Function.Arguments == nil:
					return newConstraintRefusal(fmt.Sprintf("Missing required parameter: '%s.arguments'.", param),
						param+".arguments", "missing_required_parameter"), true
				}
				called[call.ID] = true
			}
		case "tool":
			if !called[message.ToolCallID] {
				return newConstraintRefusal(
					"Invalid parameter: messages with role 'tool' must be a response to a preceeding message with 'tool_calls'.",
					fmt.Sprintf("messages.[%d].role", index), ""), true
			}
		}
	}
	return constraintRefusal{}, false
}

// emptyToolCallBody is the ID-only call of a non-streamed reply.
func emptyToolCallBody(index int) map[string]any {
	return map[string]any{"id": fmt.Sprintf("call_fake_%d", index), "type": "function"}
}

// emptyToolCallFragment is the ID-only call of a streamed reply.
func emptyToolCallFragment(index int) map[string]any {
	return map[string]any{"index": index, "id": fmt.Sprintf("call_fake_%d", index)}
}
