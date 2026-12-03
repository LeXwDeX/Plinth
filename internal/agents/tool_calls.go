package agents

import (
	"slices"
	"strings"
)

// UsableToolCall reports whether a tool call the model wrote can be kept and
// sent back to a model (#800): it names a tool. A call that names none (a
// gateway that streamed a call ID without a name or arguments) cannot run and
// cannot be answered, and an upstream refuses a request that carries it with
// HTTP 400. Giving it empty arguments would not make it valid: it still names
// no tool. Its arguments are not judged here; the orchestrator answers a named
// call whose arguments are not JSON with a tool error (#378).
func UsableToolCall(call ToolCall) bool {
	return strings.TrimSpace(call.Name) != ""
}

// UsableToolCalls is calls without the ones UsableToolCall refuses, and the IDs
// of those it left out. The slice is returned as it is when nothing goes.
func UsableToolCalls(calls []ToolCall) ([]ToolCall, []string) {
	var kept []ToolCall
	var dropped []string
	for index, call := range calls {
		if UsableToolCall(call) {
			if dropped != nil {
				kept = append(kept, call)
			}
			continue
		}
		if dropped == nil {
			kept = append([]ToolCall(nil), calls[:index]...)
		}
		dropped = append(dropped, call.ID)
	}
	if dropped == nil {
		return calls, nil
	}
	return kept, dropped
}

// SendableMessages is a request's messages as they may go to an upstream
// (#800): a stored assistant message may still carry a tool call that names no
// tool, written before the Adapters stopped keeping such calls. That call is
// left out, with the tool result that answers it (a result without its call is
// refused as well), and an assistant message left with nothing to say (no
// text, no parts, no calls) goes with them. The stored history is not changed.
// The count is the number of calls left out; the messages are returned as they
// are when it is 0.
func SendableMessages(messages []Message) ([]Message, int) {
	if !slices.ContainsFunc(messages, func(message Message) bool {
		return slices.ContainsFunc(message.ToolCalls, func(call ToolCall) bool { return !UsableToolCall(call) })
	}) {
		return messages, 0
	}
	omitted := 0
	out := make([]Message, 0, len(messages))
	// A result answers a call of the latest message that made calls, so it is
	// judged against that message alone: a gateway that numbers its calls the
	// same way every reply ("call_0") gives a dropped call the ID of a kept call
	// of an earlier reply, and that earlier call must not keep this result.
	var callsDropped, callsKept map[string]bool
	for _, message := range messages {
		if len(message.ToolCalls) > 0 {
			callsDropped, callsKept = map[string]bool{}, map[string]bool{}
			for _, call := range message.ToolCalls {
				if UsableToolCall(call) {
					callsKept[call.ID] = true
				} else {
					callsDropped[call.ID] = true
				}
			}
		}
		// Within one message a result is left out only when no kept call
		// shares its ID: an ID both calls carry cannot tell their results apart.
		if message.ToolCallID != "" && callsDropped[message.ToolCallID] && !callsKept[message.ToolCallID] {
			continue
		}
		if len(message.ToolCalls) > 0 {
			calls, gone := UsableToolCalls(message.ToolCalls)
			if len(gone) > 0 {
				omitted += len(gone)
				message.ToolCalls = calls
				if len(calls) == 0 && strings.TrimSpace(message.Content) == "" && len(message.Parts) == 0 {
					continue
				}
			}
		}
		out = append(out, message)
	}
	return out, omitted
}
