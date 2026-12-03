package openaiv1

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #800: the empty-tool-call marker adds a call with only an ID after the
// marked calls, in a body and in a stream; without tools it is ignored.
func TestEmptyToolCallMarkerAddsAnIDOnlyCall800(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	ask := "look " + ToolMarkerFor("lookup_note", `{"q":"a"}`) + " " + EmptyToolCallMarker
	status, body := f.chat(map[string]any{"model": "m", "messages": user(ask), "tools": lookupTools})
	if status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	calls := dig(t, body, "choices", 0, "message", "tool_calls").([]any)
	if len(calls) != 2 || dig(t, calls[0], "function", "name") != "lookup_note" {
		t.Fatalf("calls = %v", calls)
	}
	if _, named := fakeupstream.Dig(calls[1], "function"); named || dig(t, calls[1], "id") != "call_fake_1" {
		t.Fatalf("second call = %v, want an ID only", calls[1])
	}

	response, raw := f.send("POST", "/chat/completions", "test-key",
		map[string]any{"model": "m", "messages": user(EmptyToolCallMarker), "tools": lookupTools, "stream": true})
	chunks, done := sseEvents(t, raw)
	if response.StatusCode != http.StatusOK || !done {
		t.Fatalf("stream: %d done=%t", response.StatusCode, done)
	}
	var fragments []any
	for _, chunk := range chunks {
		if found, ok := fakeupstream.Dig(chunk, "choices", 0, "delta", "tool_calls"); ok {
			fragments = append(fragments, found.([]any)...)
		}
	}
	if len(fragments) != 1 || dig(t, fragments[0], "id") != "call_fake_0" {
		t.Fatalf("fragments = %v, want one ID-only fragment", fragments)
	}
	if _, named := fakeupstream.Dig(fragments[0], "function"); named {
		t.Fatalf("fragment = %v, want no function", fragments[0])
	}

	_, plain := f.chat(map[string]any{"model": "m", "messages": user(EmptyToolCallMarker)})
	if dig(t, plain, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("without tools = %v", plain)
	}
}

// #800: a request that sends back a call without a name, a call without
// arguments, or a tool result that answers no call is refused with 400; the
// well-formed round is answered.
func TestTheFakeRefusesToolCallsTheRequestSchemaDoesNot800(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	round := func(call map[string]any, answer string) []map[string]any {
		return []map[string]any{
			{"role": "user", "content": "look"},
			{"role": "assistant", "content": nil, "tool_calls": []map[string]any{call}},
			{"role": "tool", "tool_call_id": answer, "content": "ok"},
		}
	}
	named := map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "lookup_note", "arguments": "{}"}}
	for name, testCase := range map[string]struct {
		call   map[string]any
		answer string
		param  string
	}{
		"empty name":      {map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "", "arguments": "{}"}}, "c1", "messages[1].tool_calls[0].function.name"},
		"no name":         {map[string]any{"id": "c1", "type": "function"}, "c1", "messages[1].tool_calls[0].function.name"},
		"no arguments":    {map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "lookup_note"}}, "c1", "messages[1].tool_calls[0].function.arguments"},
		"orphaned result": {named, "c2", "messages.[2].role"},
	} {
		status, body := f.chat(map[string]any{"model": "m", "messages": round(testCase.call, testCase.answer), "tools": lookupTools})
		if status != http.StatusBadRequest || dig(t, body, "error", "param") != testCase.param {
			t.Fatalf("%s: %d %v", name, status, body)
		}
	}
	status, body := f.chat(map[string]any{"model": "m", "messages": round(named, "c1"), "tools": lookupTools})
	if status != http.StatusOK || dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("well-formed round: %d %v", status, body)
	}
}
