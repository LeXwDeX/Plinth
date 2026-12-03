package openaiv1

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

type fixture struct {
	t      *testing.T
	server *httptest.Server
}

func newFixture(t *testing.T, config fakeupstream.Config) *fixture {
	t.Helper()
	fake, err := fakeupstream.New(config, Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return &fixture{t: t, server: server}
}

func (f *fixture) send(method, path, key string, body any, headers ...string) (*http.Response, []byte) {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, f.server.URL+Prefix+path, reader)
	if err != nil {
		f.t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		f.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	return response, raw
}

func (f *fixture) chat(body map[string]any, headers ...string) (int, map[string]any) {
	f.t.Helper()
	response, raw := f.send("POST", "/chat/completions", "test-key", body, headers...)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return response.StatusCode, decoded
}

func user(text string) []map[string]any {
	return []map[string]any{{"role": "user", "content": text}}
}

var lookupTools = []map[string]any{{"type": "function", "function": map[string]any{"name": "lookup_note"}}}

func dig(t *testing.T, value any, path ...any) any {
	t.Helper()
	found, ok := fakeupstream.Dig(value, path...)
	if !ok {
		t.Fatalf("no %v in %v", path, value)
	}
	return found
}

// sseEvents reads a streamed response into JSON chunks and notes [DONE].
func sseEvents(t *testing.T, raw []byte) (chunks []map[string]any, done bool) {
	t.Helper()
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		payload, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}
		if payload == "[DONE]" {
			done = true
			continue
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			t.Fatalf("bad chunk %q: %v", payload, err)
		}
		chunks = append(chunks, chunk)
	}
	return chunks, done
}

func TestModelsAndAuthentication(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	response, raw := f.send("GET", "/models", "k", nil)
	var models map[string]any
	_ = json.Unmarshal(raw, &models)
	if response.StatusCode != 200 || len(dig(t, models, "data").([]any)) == 0 || dig(t, models, "data", 0, "object") != "model" {
		t.Fatalf("models = %d %s", response.StatusCode, raw)
	}
	for _, path := range []string{"/models", "/chat/completions"} {
		method := map[string]string{"/models": "GET", "/chat/completions": "POST"}[path]
		response, raw := f.send(method, path, "", map[string]any{"model": "m", "messages": user("x")})
		if response.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/plain") || len(raw) == 0 {
			t.Fatalf("%s without a key = %d %q %q", path, response.StatusCode, response.Header.Get("Content-Type"), raw)
		}
	}
}

func TestChatNonStreaming(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := f.chat(map[string]any{"model": "deepseek", "messages": user("hi"), "thinking": map[string]any{"type": "enabled"}, "reasoning_effort": "low"})
	if status != 200 || dig(t, body, "choices", 0, "message", "content") != FixedReply ||
		dig(t, body, "choices", 0, "message", "reasoning_content") != FixedReasoning || dig(t, body, "model") != "deepseek" ||
		dig(t, body, "choices", 0, "finish_reason") != "stop" {
		t.Fatalf("%d %v", status, body)
	}
	// Thinking not requested: reasoning_content stays present and empty.
	_, plain := f.chat(map[string]any{"model": "deepseek", "messages": user("hi")})
	if dig(t, plain, "choices", 0, "message", "reasoning_content") != "" {
		t.Fatalf("reasoning without thinking: %v", plain)
	}
	// The qwen-style flag also turns reasoning on.
	_, qwen := f.chat(map[string]any{"model": "qwen", "messages": user("hi"), "enable_thinking": true})
	if dig(t, qwen, "choices", 0, "message", "reasoning_content") != FixedReasoning {
		t.Fatalf("enable_thinking ignored: %v", qwen)
	}
	// Array content parts are accepted.
	status, _ = f.chat(map[string]any{"model": "m", "messages": []map[string]any{{"role": "user", "content": []map[string]any{{"type": "text", "text": "x"}}}}})
	if status != 200 {
		t.Fatalf("content parts = %d", status)
	}
}

func TestChatRequestValidation(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for name, body := range map[string]map[string]any{"no model": {"messages": user("x")}, "empty": {}} {
		status, response := f.chat(body)
		if status != 400 || dig(t, response, "error", "code") != "model_required" || dig(t, response, "error", "type") != "invalid_request_error" {
			t.Errorf("%s: %d %v", name, status, response)
		}
	}
	// messages is required and must hold at least one item.
	for name, body := range map[string]map[string]any{"no messages": {"model": "m"}, "empty messages": {"model": "m", "messages": []map[string]any{}}} {
		status, response := f.chat(body)
		if status != http.StatusBadRequest || dig(t, response, "error", "param") != "messages" || dig(t, response, "error", "code") != "missing_required_parameter" {
			t.Errorf("%s: %d %v", name, status, response)
		}
	}
	// Malformed JSON is its own 400, not the model_required answer.
	response, raw := f.send("POST", "/chat/completions", "test-key", json.RawMessage(`{"model":`))
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if response.StatusCode != http.StatusBadRequest || dig(t, body, "error", "type") != "invalid_request_error" ||
		!strings.Contains(dig(t, body, "error", "message").(string), "parse") || dig(t, body, "error", "param") != nil {
		t.Errorf("malformed JSON: %d %s", response.StatusCode, raw)
	}
}

func TestToolCallsFollowTheMarkerAndToolResultsEndTheTurn(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := ToolMarkerFor("lookup_note", `{"topic":"cube"}`)
	status, body := f.chat(map[string]any{"model": "m", "messages": user("please " + marker), "tools": lookupTools})
	call := dig(t, body, "choices", 0, "message", "tool_calls", 0)
	if status != 200 || dig(t, call, "function", "name") != "lookup_note" || dig(t, call, "function", "arguments") != `{"topic":"cube"}` ||
		dig(t, body, "choices", 0, "finish_reason") != "tool_calls" {
		t.Fatalf("%d %v", status, body)
	}
	// Same text without tools on offer, or naming a tool that is not offered: plain text.
	for name, request := range map[string]map[string]any{
		"no tools":     {"model": "m", "messages": user(marker)},
		"unknown tool": {"model": "m", "messages": user(ToolMarkerFor("other", "")), "tools": lookupTools},
		"no marker":    {"model": "m", "messages": user("hello"), "tools": lookupTools},
	} {
		_, body := f.chat(request)
		if dig(t, body, "choices", 0, "message", "content") != FixedReply {
			t.Errorf("%s: %v", name, body)
		}
	}
	// A tool result as the last message ends the turn with text, even though
	// the earlier user message still carries the marker.
	messages := []map[string]any{
		{"role": "user", "content": marker},
		{"role": "assistant", "content": nil, "tool_calls": []any{call}},
		{"role": "tool", "tool_call_id": "call_fake_0", "content": "{}"},
	}
	_, final := f.chat(map[string]any{"model": "m", "messages": messages, "tools": lookupTools})
	if dig(t, final, "choices", 0, "message", "content") != FixedReply || fakeupstream.Clone(final) == nil {
		t.Fatalf("after the tool result: %v", final)
	}
	if _, has := fakeupstream.Dig(final, "choices", 0, "message", "tool_calls"); has {
		t.Fatalf("tool call repeated after the tool result: %v", final)
	}
	// A marker without arguments calls the tool with an empty object.
	_, empty := f.chat(map[string]any{"model": "m", "messages": user(ToolMarkerFor("lookup_note", "")), "tools": lookupTools})
	if dig(t, empty, "choices", 0, "message", "tool_calls", 0, "function", "arguments") != "{}" {
		t.Fatalf("empty arguments: %v", empty)
	}
}

// #416: the arguments a marker writes are the arguments of the call, so a real
// model's imperfect shape reaches the platform unchanged: an optional parameter
// the model left out stays out (the fake never fills a default in), and a value
// the model typed loosely keeps its type. The shape a scenario asks for is the
// shape the Agent sees; only a marker that is not valid JSON falls back to {}.
func TestToolMarkerEmitsTheRealModelArgumentShape(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	// The multiview tool of the four-view scenario: `model` is not a declared
	// parameter, it is chosen by the platform's model resolution, so a model
	// that leaves it out (as the report of #417 shows) calls without it.
	tools := []map[string]any{{"type": "function", "function": map[string]any{
		"name": "create_model_3d_from_views",
		"parameters": map[string]any{"type": "object", "properties": map[string]any{
			"three_view_group": map[string]any{"type": "string"},
			"reference_views":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}, "required": []string{"three_view_group"}},
	}}}
	for name, arguments := range map[string]string{
		"missing optional parameter": `{"three_view_group":"skill_7f9f"}`,
		"loosely typed parameter":    `{"three_view_group":"skill_7f9f","reference_views":"front"}`,
		"empty object":               `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			status, body := f.chat(map[string]any{
				"model": "m", "messages": user("make a model " + ToolMarkerFor("create_model_3d_from_views", arguments)),
				"tools":   tools,
			})
			call := dig(t, body, "choices", 0, "message", "tool_calls", 0)
			if status != 200 || dig(t, call, "function", "arguments") != arguments {
				t.Fatalf("the call changed the marker's arguments: %d %v", status, call)
			}
			if dig(t, call, "function", "name") != "create_model_3d_from_views" {
				t.Fatalf("wrong tool: %v", call)
			}
		})
	}
}

// #250: the fake-only system-contains marker answers whether the system prompt
// carries the requested text, in both plain and streamed replies.
func TestSystemContainsMarkerAnswersFromTheSystemPrompt(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	ask := func(system, needle string) map[string]any {
		messages := []map[string]any{
			{"role": "system", "content": system},
			{"role": "user", "content": "check " + SystemContainsMarkerPrefix + needle + "]]"},
		}
		return map[string]any{"model": "m", "messages": messages}
	}
	status, present := f.chat(ask("<<<VISUAL_ANCHORS>>> 用户风格锁：ink and paper", "用户风格锁"))
	if status != http.StatusOK || dig(t, present, "choices", 0, "message", "content") != "present: 用户风格锁" {
		t.Fatalf("present: %d %v", status, present)
	}
	_, absent := f.chat(ask("<<<VISUAL_ANCHORS>>> 用户风格锁：关闭", "身份锚「hero」"))
	if dig(t, absent, "choices", 0, "message", "content") != "absent: 身份锚「hero」" {
		t.Fatalf("absent: %v", absent)
	}
	body := ask("system text", "system")
	body["stream"] = true
	response, raw := f.send("POST", "/chat/completions", "k", body)
	chunks, done := sseEvents(t, raw)
	if response.StatusCode != http.StatusOK || !done || len(chunks) == 0 {
		t.Fatalf("stream: %d done=%t chunks=%d", response.StatusCode, done, len(chunks))
	}
	found := false
	for _, chunk := range chunks {
		if dig(t, chunk, "choices", 0, "delta", "content") == "present: system" {
			found = true
		}
	}
	if !found {
		t.Fatalf("streamed system-contains reply missing: %v", chunks)
	}
}

// #630/#632: the fake-only echo marker answers the round after a tool result
// with the tool messages of that round, so a browser run can read what the
// tool handed back to the model. The call round itself is still a call, and a
// round without the marker is still the fixed text.
func TestToolResultsEchoMarkerAnswersWithTheRoundsToolResults(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	tools := []map[string]any{{"type": "function", "function": map[string]any{"name": "inspect_image", "parameters": map[string]any{"type": "object"}}}}
	ask := "检查 " + ToolMarkerFor("inspect_image", `{"image":"@img1"}`) + " " + ToolResultsEchoMarker
	_, first := f.chat(map[string]any{"model": "m", "messages": user(ask), "tools": tools})
	if dig(t, first, "choices", 0, "message", "tool_calls", 0, "function", "name") != "inspect_image" {
		t.Fatalf("the call round must still call the tool: %v", first)
	}
	round := func(text string) []map[string]any {
		return []map[string]any{
			{"role": "user", "content": "更早的一轮 " + ToolResultsEchoMarker},
			{"role": "assistant", "content": "好的"},
			{"role": "user", "content": text},
			{"role": "assistant", "content": nil, "tool_calls": []map[string]any{
				{"id": "c1", "type": "function", "function": map[string]any{"name": "inspect_image", "arguments": "{}"}},
				{"id": "c2", "type": "function", "function": map[string]any{"name": "inspect_image", "arguments": "{}"}},
			}},
			{"role": "tool", "tool_call_id": "c1", "content": `{"message":"已检查"}`},
			{"role": "tool", "tool_call_id": "c2", "content": "第二个结果"},
		}
	}
	_, echoed := f.chat(map[string]any{"model": "m", "messages": round(ask), "tools": tools})
	want := ToolResultsEchoPrefix + `["{\"message\":\"已检查\"}","第二个结果"]`
	if got := dig(t, echoed, "choices", 0, "message", "content"); got != want {
		t.Fatalf("echo = %v, want %s", got, want)
	}
	// The marker of an earlier user message does not carry over.
	_, plain := f.chat(map[string]any{"model": "m", "messages": round("检查一下"), "tools": tools})
	if got := dig(t, plain, "choices", 0, "message", "content"); got != FixedReply {
		t.Fatalf("no marker in the last user message = %v, want the fixed text", got)
	}
	// Responses reads the same convention from its function_call_output items.
	_, responded := f.respondJSON(map[string]any{"model": "m", "input": []map[string]any{
		{"role": "user", "content": ask},
		{"type": "function_call", "call_id": "c1", "name": "inspect_image", "arguments": "{}"},
		{"type": "function_call_output", "call_id": "c1", "output": "第二个结果"},
	}})
	if got := dig(t, responded, "output", 0, "content", 0, "text"); got != ToolResultsEchoPrefix+`["第二个结果"]` {
		t.Fatalf("responses echo = %v", responded["output"])
	}
}

func TestStreaming(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	stream := func(body map[string]any) ([]map[string]any, bool, string) {
		body["stream"] = true
		response, raw := f.send("POST", "/chat/completions", "k", body)
		chunks, done := sseEvents(t, raw)
		return chunks, done, response.Header.Get("Content-Type")
	}
	chunks, done, contentType := stream(map[string]any{"model": "deepseek", "messages": user("hi"), "thinking": map[string]any{"type": "enabled"}, "stream_options": map[string]any{"include_usage": true}})
	if !done || contentType != "text/event-stream" || len(chunks) < 4 {
		t.Fatalf("done=%t type=%q chunks=%d", done, contentType, len(chunks))
	}
	if dig(t, chunks[0], "choices", 0, "delta", "role") != "assistant" || dig(t, chunks[1], "choices", 0, "delta", "reasoning_content") != FixedReasoning {
		t.Fatalf("opening chunks: %v %v", chunks[0], chunks[1])
	}
	var text strings.Builder
	for _, chunk := range chunks {
		if content, ok := dig(t, chunk, "choices", 0, "delta", "content").(string); ok {
			text.WriteString(content)
		}
	}
	last := chunks[len(chunks)-1]
	if text.String() != FixedReply || dig(t, last, "choices", 0, "finish_reason") != "stop" || dig(t, last, "usage", "total_tokens") == nil {
		t.Fatalf("text %q last %v", text.String(), last)
	}
	// Without include_usage the usage stays null.
	chunks, _, _ = stream(map[string]any{"model": "deepseek", "messages": user("hi")})
	if dig(t, chunks[len(chunks)-1], "usage") != nil {
		t.Fatalf("usage without include_usage: %v", chunks[len(chunks)-1])
	}
	// Streamed tool call: header chunk, then the arguments, then finish.
	chunks, done, _ = stream(map[string]any{"model": "deepseek", "messages": user(ToolMarkerFor("lookup_note", `{"topic":"cube"}`)), "tools": lookupTools, "stream_options": map[string]any{"include_usage": true}})
	var name, arguments string
	for _, chunk := range chunks {
		if calls, ok := fakeupstream.Dig(chunk, "choices", 0, "delta", "tool_calls"); ok {
			function := dig(t, calls, 0, "function").(map[string]any)
			if value, _ := function["name"].(string); value != "" {
				name = value
			}
			if value, _ := function["arguments"].(string); value != "" {
				arguments += value
			}
		}
	}
	if !done || name != "lookup_note" || arguments != `{"topic":"cube"}` || dig(t, chunks[len(chunks)-1], "choices", 0, "finish_reason") != "tool_calls" {
		t.Fatalf("tool stream: name=%q args=%q done=%t", name, arguments, done)
	}
}

// A last user message may carry several markers: the reply names the offered
// calls in order, with unique IDs, both in one body and in the stream. A stack
// uses this to put two paid calls in one assistant completion (#189).
func TestSeveralMarkersBecomeOrderedToolCalls(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := ToolMarkerFor("lookup_note", `{"topic":"one"}`) + " " + ToolMarkerFor("lookup_note", `{"topic":"two"}`)
	status, body := f.chat(map[string]any{"model": "m", "messages": user(marker), "tools": lookupTools})
	calls, _ := dig(t, body, "choices", 0, "message", "tool_calls").([]any)
	if status != http.StatusOK || len(calls) != 2 ||
		dig(t, calls, 0, "function", "arguments") != `{"topic":"one"}` ||
		dig(t, calls, 1, "function", "arguments") != `{"topic":"two"}` ||
		dig(t, calls, 0, "id") == dig(t, calls, 1, "id") {
		t.Fatalf("non-stream calls = %d %v", status, body)
	}
	response, raw := f.send("POST", "/chat/completions", "test-key", map[string]any{
		"model": "m", "messages": user(marker), "tools": lookupTools, "stream": true})
	chunks, done := sseEvents(t, raw)
	names, arguments := map[int]string{}, map[int]string{}
	for _, chunk := range chunks {
		found, ok := fakeupstream.Dig(chunk, "choices", 0, "delta", "tool_calls")
		if !ok {
			continue
		}
		for _, item := range found.([]any) {
			entry, _ := item.(map[string]any)
			index, _ := entry["index"].(float64)
			function, _ := entry["function"].(map[string]any)
			if name, _ := function["name"].(string); name != "" {
				names[int(index)] = name
			}
			if value, _ := function["arguments"].(string); value != "" {
				arguments[int(index)] += value
			}
		}
	}
	if response.StatusCode != http.StatusOK || !done || len(names) != 2 ||
		names[0] != "lookup_note" || names[1] != "lookup_note" ||
		arguments[0] != `{"topic":"one"}` || arguments[1] != `{"topic":"two"}` {
		t.Fatalf("stream calls = %d names=%v arguments=%v done=%v", response.StatusCode, names, arguments, done)
	}
}

// A marker naming a tool that is not offered is still ignored.
func TestSeveralMarkersSkipUnavailableTools(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := ToolMarkerFor("other", "") + " " + ToolMarkerFor("lookup_note", `{"topic":"kept"}`)
	_, body := f.chat(map[string]any{"model": "m", "messages": user(marker), "tools": lookupTools})
	calls, _ := dig(t, body, "choices", 0, "message", "tool_calls").([]any)
	if len(calls) != 1 || dig(t, calls, 0, "function", "name") != "lookup_note" {
		t.Fatalf("calls = %v", body)
	}
}

// #328: a script marker answers one step per assistant tool-call message after
// the last user message, then falls back to the fixed text.
func TestScriptMarkerAdvancesPerRound(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := `[[fake:script:lookup_note {"topic":"one"}|lookup_note {"topic":"two"}]]`
	first := []map[string]any{{"role": "user", "content": "build " + marker}}
	status, body := f.chat(map[string]any{"model": "m", "messages": first, "tools": lookupTools})
	call := dig(t, body, "choices", 0, "message", "tool_calls", 0)
	if status != http.StatusOK || dig(t, call, "function", "name") != "lookup_note" ||
		dig(t, call, "function", "arguments") != `{"topic":"one"}` {
		t.Fatalf("round 1: %d %v", status, body)
	}
	second := append(append([]map[string]any{}, first...),
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{call}},
		map[string]any{"role": "tool", "tool_call_id": dig(t, call, "id"), "content": "{}"},
	)
	_, body = f.chat(map[string]any{"model": "m", "messages": second, "tools": lookupTools})
	secondCall := dig(t, body, "choices", 0, "message", "tool_calls", 0)
	if dig(t, secondCall, "function", "arguments") != `{"topic":"two"}` {
		t.Fatalf("round 2: %v", body)
	}
	third := append(append([]map[string]any{}, second...),
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{secondCall}},
		map[string]any{"role": "tool", "tool_call_id": dig(t, secondCall, "id"), "content": "{}"},
	)
	_, body = f.chat(map[string]any{"model": "m", "messages": third, "tools": lookupTools})
	if dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("exhausted script: %v", body)
	}
	if _, has := fakeupstream.Dig(body, "choices", 0, "message", "tool_calls"); has {
		t.Fatalf("exhausted script repeated a call: %v", body)
	}
}

// done ends a script before its rounds are used up.
func TestScriptMarkerDoneEndsTheSequence(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := `[[fake:script:lookup_note {"topic":"one"}|done]]`
	first := []map[string]any{{"role": "user", "content": marker}}
	_, body := f.chat(map[string]any{"model": "m", "messages": first, "tools": lookupTools})
	call := dig(t, body, "choices", 0, "message", "tool_calls", 0)
	second := append(append([]map[string]any{}, first...),
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{call}},
		map[string]any{"role": "tool", "tool_call_id": dig(t, call, "id"), "content": "{}"},
	)
	_, body = f.chat(map[string]any{"model": "m", "messages": second, "tools": lookupTools})
	if dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("done step: %v", body)
	}
	if _, has := fakeupstream.Dig(body, "choices", 0, "message", "tool_calls"); has {
		t.Fatalf("done step still called a tool: %v", body)
	}
}

// #328: the script marker belongs to the last user message, not to the last
// message. A request whose tail is a tool result keeps advancing the script by
// the assistant tool-call messages after that user message.
func TestScriptMarkerAdvancesAfterToolResults(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := `[[fake:script:lookup_note {"topic":"one"}|lookup_note {"topic":"two"}|done]]`
	messages := []map[string]any{{"role": "user", "content": "continue " + marker}}
	for round, want := range []string{`{"topic":"one"}`, `{"topic":"two"}`} {
		_, body := f.chat(map[string]any{"model": "m", "messages": messages, "tools": lookupTools})
		call := dig(t, body, "choices", 0, "message", "tool_calls", 0)
		if got := dig(t, call, "function", "arguments"); got != want {
			t.Fatalf("round %d arguments = %v; want %s", round, got, want)
		}
		messages = append(messages,
			map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{call}},
			map[string]any{"role": "tool", "tool_call_id": dig(t, call, "id"), "content": "{}"})
	}
	// The last message is still a tool result; the exhausted script answers text.
	_, body := f.chat(map[string]any{"model": "m", "messages": messages, "tools": lookupTools})
	if dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("done after tool results: %v", body)
	}
}

// A script marker governs the message: single markers keep their behavior when
// no script marker is present, and lose to the last script marker when both
// appear.
func TestScriptMarkerOverridesSingleMarkers(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	single := ToolMarkerFor("lookup_note", `{"topic":"single"}`)
	script := `[[fake:script:lookup_note {"topic":"script"}|done]]`
	_, body := f.chat(map[string]any{"model": "m", "messages": user(single + " " + script), "tools": lookupTools})
	if dig(t, body, "choices", 0, "message", "tool_calls", 0, "function", "arguments") != `{"topic":"script"}` {
		t.Fatalf("script must win: %v", body)
	}
	_, plain := f.chat(map[string]any{"model": "m", "messages": user(single), "tools": lookupTools})
	if dig(t, plain, "choices", 0, "message", "tool_calls", 0, "function", "arguments") != `{"topic":"single"}` {
		t.Fatalf("single marker changed: %v", plain)
	}
	// The last script marker wins; invalid JSON falls back to {}.
	last := `[[fake:script:lookup_note {"topic":}]]`
	_, body = f.chat(map[string]any{"model": "m", "messages": user(script + " " + last), "tools": lookupTools})
	if dig(t, body, "choices", 0, "message", "tool_calls", 0, "function", "arguments") != "{}" {
		t.Fatalf("last script marker or invalid JSON: %v", body)
	}
	// A step naming a tool the request does not offer answers fixed text.
	_, body = f.chat(map[string]any{"model": "m", "messages": user(`[[fake:script:other {}]]`), "tools": lookupTools})
	if dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("unoffered script tool: %v", body)
	}
}

func TestScriptMarkerParser(t *testing.T) {
	text := `[[fake:script:lookup_note {"q":"a|b"} | other {"nested":{"k":1}} | done]] tail`
	markers := parseScriptMarkers(text)
	if len(markers) != 1 || len(markers[0]) != 3 {
		t.Fatalf("markers = %+v", markers)
	}
	steps := markers[0]
	if steps[0].name != "lookup_note" || steps[0].arguments != `{"q":"a|b"}` ||
		steps[1].name != "other" || steps[1].arguments != `{"nested":{"k":1}}` || !steps[2].done {
		t.Fatalf("steps = %+v", steps)
	}
	// An unterminated marker is ignored rather than swallowing the text.
	if markers := parseScriptMarkers(`[[fake:script:lookup_note {"q":"a"}`); len(markers) != 0 {
		t.Fatalf("unterminated marker = %+v", markers)
	}
}

// The streaming path answers the same script steps.
func TestScriptMarkerStreamsEachRound(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	marker := `[[fake:script:lookup_note {"topic":"one"}|lookup_note {"topic":"two"}]]`
	first := []map[string]any{{"role": "user", "content": marker}}
	stream := func(messages []map[string]any) (string, string, []map[string]any) {
		body := map[string]any{"model": "m", "messages": messages, "tools": lookupTools, "stream": true}
		response, raw := f.send("POST", "/chat/completions", "test-key", body)
		chunks, done := sseEvents(t, raw)
		if response.StatusCode != http.StatusOK || !done {
			t.Fatalf("stream: %d done=%t", response.StatusCode, done)
		}
		var name, arguments string
		for _, chunk := range chunks {
			found, ok := fakeupstream.Dig(chunk, "choices", 0, "delta", "tool_calls")
			if !ok {
				continue
			}
			for _, item := range found.([]any) {
				entry, _ := item.(map[string]any)
				function, _ := entry["function"].(map[string]any)
				if value, _ := function["name"].(string); value != "" {
					name = value
				}
				if value, _ := function["arguments"].(string); value != "" {
					arguments += value
				}
			}
		}
		return name, arguments, chunks
	}
	name, arguments, _ := stream(first)
	if name != "lookup_note" || arguments != `{"topic":"one"}` {
		t.Fatalf("stream round 1: name=%q args=%q", name, arguments)
	}
	call := map[string]any{"id": "call_fake_0", "type": "function",
		"function": map[string]any{"name": "lookup_note", "arguments": `{"topic":"one"}`}}
	second := append(append([]map[string]any{}, first...),
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{call}},
		map[string]any{"role": "tool", "tool_call_id": "call_fake_0", "content": "{}"},
	)
	_, arguments, _ = stream(second)
	if arguments != `{"topic":"two"}` {
		t.Fatalf("stream round 2: args=%q", arguments)
	}
	secondCall := map[string]any{"id": "call_fake_0", "type": "function",
		"function": map[string]any{"name": "lookup_note", "arguments": `{"topic":"two"}`}}
	third := append(append([]map[string]any{}, second...),
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{secondCall}},
		map[string]any{"role": "tool", "tool_call_id": "call_fake_0", "content": "{}"},
	)
	_, arguments, chunks := stream(third)
	if arguments != "" || dig(t, chunks[len(chunks)-1], "choices", 0, "finish_reason") != "stop" {
		t.Fatalf("stream exhausted: args=%q last=%v", arguments, chunks[len(chunks)-1])
	}
}

// A streaming request whose last message carries StreamErrorMarker answers 200
// and then ends the started stream with an error frame instead of a completion
// chunk, without [DONE] (the official 200 description allows an interrupted
// stream without the marker).
func TestStreamedErrorFrame(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	response, raw := f.send("POST", "/chat/completions", "k", map[string]any{
		"model": "deepseek", "messages": user("hi " + StreamErrorMarker), "stream": true,
	})
	chunks, done := sseEvents(t, raw)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") || done {
		t.Fatalf("%d %q done=%t", response.StatusCode, response.Header.Get("Content-Type"), done)
	}
	if len(chunks) != 2 || dig(t, chunks[0], "choices", 0, "delta", "role") != "assistant" {
		t.Fatalf("opening chunks: %v", chunks)
	}
	if dig(t, chunks[1], "error", "type") != "service_unavailable_error" || dig(t, chunks[1], "error", "code") != "server_is_overloaded" {
		t.Fatalf("error frame: %v", chunks[1])
	}
	// Without stream=true the marker changes nothing.
	status, body := f.chat(map[string]any{"model": "m", "messages": user("hi " + StreamErrorMarker)})
	if status != http.StatusOK || dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("non-stream: %d %v", status, body)
	}
}

// #509: StreamCutMarker ends a started stream cleanly with neither a
// finish_reason nor [DONE]; StreamPlainMarker answers a streaming request with
// the plain completion object.
func TestStreamCutAndPlainAnswers(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	response, raw := f.send("POST", "/chat/completions", "k", map[string]any{
		"model": "deepseek", "messages": user("hi " + StreamCutMarker), "stream": true,
	})
	chunks, done := sseEvents(t, raw)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") || done {
		t.Fatalf("cut: %d %q done=%t", response.StatusCode, response.Header.Get("Content-Type"), done)
	}
	if len(chunks) != 2 || dig(t, chunks[1], "choices", 0, "delta", "content") != StreamCutPart {
		t.Fatalf("cut chunks: %v", chunks)
	}
	for _, chunk := range chunks {
		if finish := dig(t, chunk, "choices", 0, "finish_reason"); finish != nil {
			t.Fatalf("cut stream carries finish_reason %v", finish)
		}
	}
	response, raw = f.send("POST", "/chat/completions", "k", map[string]any{
		"model": "deepseek", "messages": user("hi " + StreamPlainMarker), "stream": true,
	})
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil || response.StatusCode != http.StatusOK ||
		!strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") ||
		dig(t, body, "choices", 0, "message", "content") != FixedReply {
		t.Fatalf("plain: %d %q %s", response.StatusCode, response.Header.Get("Content-Type"), raw)
	}
}

func TestFaultScenarios(t *testing.T) {
	short := fakeupstream.Config{TimeoutHold: 50 * time.Millisecond}
	chat := func(f *fixture, scenario string) (*http.Response, map[string]any) {
		response, raw := f.send("POST", "/chat/completions", "test-key", map[string]any{"model": "m", "messages": user("x")}, "X-Fake-Scenario", scenario)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		return response, body
	}
	t.Run("insufficient balance", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "insufficient-balance")
		if response.StatusCode != http.StatusTooManyRequests || dig(t, body, "error", "code") != "insufficient_quota" || dig(t, body, "error", "type") != "insufficient_quota" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("key quota", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "key-quota")
		if response.StatusCode != http.StatusTooManyRequests || dig(t, body, "error", "code") != "quota_exceeded" || dig(t, body, "error", "type") != "insufficient_quota" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("quota exceeded carries the gateway quota object", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "quota-exceeded")
		if response.StatusCode != http.StatusTooManyRequests || dig(t, body, "error", "code") != "quota_exceeded" ||
			dig(t, body, "error", "type") != "quota_exceeded" || dig(t, body, "error", "quota", "dimension") != "weekly" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("rate limit has Retry-After", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "rate-limit")
		if response.StatusCode != http.StatusTooManyRequests || response.Header.Get("Retry-After") != "1" || dig(t, body, "error", "code") != "rate_limit_exceeded" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("server error", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "server-error")
		if response.StatusCode != http.StatusInternalServerError || dig(t, body, "error", "type") != "server_error" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("invalid key answers the official 401 ErrorResponse", func(t *testing.T) {
		f := newFixture(t, short)
		response, body := chat(f, "invalid-key")
		if response.StatusCode != http.StatusUnauthorized || dig(t, body, "error", "code") != "invalid_api_key" ||
			dig(t, body, "error", "type") != "invalid_request_error" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
		// A key prefix selects it too, and the read route answers alike.
		response, raw := f.send("GET", "/models", "fake-invalid-key-1", nil)
		var models map[string]any
		_ = json.Unmarshal(raw, &models)
		if response.StatusCode != http.StatusUnauthorized || dig(t, models, "error", "code") != "invalid_api_key" {
			t.Fatalf("models: %d %s", response.StatusCode, raw)
		}
	})
	t.Run("forbidden is the official text/plain JSON error text", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "forbidden")
		if response.StatusCode != http.StatusForbidden || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/plain") ||
			dig(t, body, "error", "type") != "invalid_request_error" || dig(t, body, "error", "param") != nil {
			t.Fatalf("%d %q %v", response.StatusCode, response.Header.Get("Content-Type"), body)
		}
	})
	t.Run("model not found names the model", func(t *testing.T) {
		f := newFixture(t, short)
		response, raw := f.send("POST", "/chat/completions", "test-key", map[string]any{"model": "no-such-model", "messages": user("x")}, "X-Fake-Scenario", "model-not-found")
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if response.StatusCode != http.StatusNotFound || dig(t, body, "error", "code") != "model_not_found" ||
			dig(t, body, "error", "param") != "model" || !strings.Contains(dig(t, body, "error", "message").(string), "no-such-model") {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("service unavailable carries the official body and Retry-After", func(t *testing.T) {
		response, body := chat(newFixture(t, short), "service-unavailable")
		if response.StatusCode != http.StatusServiceUnavailable || response.Header.Get("Retry-After") != "1" ||
			dig(t, body, "error", "type") != "service_unavailable_error" || dig(t, body, "error", "code") != "server_is_overloaded" {
			t.Fatalf("%d %v", response.StatusCode, body)
		}
	})
	t.Run("timeout drops the connection after the hold", func(t *testing.T) {
		f := newFixture(t, short)
		start := time.Now()
		request, _ := http.NewRequest("POST", f.server.URL+Prefix+"/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"x"}]}`))
		request.Header.Set("Authorization", "Bearer k")
		request.Header.Set("X-Fake-Scenario", "timeout")
		if response, err := http.DefaultClient.Do(request); err == nil {
			response.Body.Close()
			t.Fatalf("got a response: %d", response.StatusCode)
		}
		if time.Since(start) < 40*time.Millisecond {
			t.Fatal("dropped before the hold")
		}
	})
	t.Run("lost response", func(t *testing.T) {
		f := newFixture(t, short)
		request, _ := http.NewRequest("POST", f.server.URL+Prefix+"/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"x"}]}`))
		request.Header.Set("Authorization", "Bearer k")
		request.Header.Set("X-Fake-Scenario", "lost-response")
		if response, err := http.DefaultClient.Do(request); err == nil {
			response.Body.Close()
			t.Fatalf("got a response: %d", response.StatusCode)
		}
	})
	t.Run("key prefix selects the scenario", func(t *testing.T) {
		f := newFixture(t, short)
		response, _ := f.send("POST", "/chat/completions", "fake-rate-limit-1", map[string]any{"model": "m", "messages": user("x")})
		if response.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("status = %d", response.StatusCode)
		}
	})
	t.Run("task scenarios do not touch chat", func(t *testing.T) {
		response, _ := chat(newFixture(t, short), "task-failed")
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", response.StatusCode)
		}
	})
}

// The committed alignment report must show this version aligned.
func TestAlignmentReportIsCommittedAndClean(t *testing.T) {
	raw, err := os.ReadFile("testdata/alignment-report.json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Official  string `json:"official_base"`
		CheckedAt string `json:"checked_at"`
		Requests  int    `json:"official_requests"`
		Diffs     []struct {
			Note string `json:"note"`
		} `json:"diffs"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.Official != OfficialBase || report.CheckedAt == "" || report.Requests == 0 {
		t.Fatalf("report header incomplete: %+v", report)
	}
	for _, diff := range report.Diffs {
		if strings.TrimSpace(diff.Note) == "" {
			t.Fatal("report holds an unexplained difference")
		}
	}
}

// #247: the fake records what each chat request carried, so the fake stack can
// assert details without reading picture bytes.
func TestChatRequestsAreRecordedForTheVisionBudget(t *testing.T) {
	fake, err := fakeupstream.New(fakeupstream.Config{}, Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	body := map[string]any{
		"model": "fake-vision-model",
		"messages": []any{map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "text", "text": "look at these"},
				map[string]any{"type": "image_url", "image_url": map[string]any{
					"url": "data:image/png;base64,AAAA", "detail": "high",
				}},
				map[string]any{"type": "image_url", "image_url": map[string]any{
					"url": "data:image/png;base64,BBBB", "detail": "low",
				}},
			},
		}},
	}
	raw, _ := json.Marshal(body)
	request, err := http.NewRequest(http.MethodPost, server.URL+Prefix+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer fake-test-key")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	records := fake.Env().ChatRequests()
	if len(records) != 1 || records[0].Model != "fake-vision-model" || len(records[0].Messages) != 1 {
		t.Fatalf("records = %+v", records)
	}
	message := records[0].Messages[0]
	if message.Role != "user" || !strings.Contains(message.Text, "look at these") || len(message.Images) != 2 {
		t.Fatalf("message record = %+v", message)
	}
	if message.Images[0].Detail != "high" || message.Images[0].Detail == message.Images[1].Detail ||
		!message.Images[0].DataURI || message.Images[0].Bytes != 3 {
		t.Fatalf("image records = %+v", message.Images)
	}

	// The control route is readable and clearable outside every version prefix.
	control, err := http.Get(server.URL + fakeupstream.ChatRequestsPath)
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Requests []fakeupstream.ChatRequestRecord `json:"requests"`
	}
	if err := json.NewDecoder(control.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	_ = control.Body.Close()
	if len(listed.Requests) != 1 {
		t.Fatalf("control requests = %+v", listed.Requests)
	}
	clear, err := http.NewRequest(http.MethodDelete, server.URL+fakeupstream.ChatRequestsPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := http.DefaultClient.Do(clear)
	if err != nil {
		t.Fatal(err)
	}
	_ = deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent || len(fake.Env().ChatRequests()) != 0 {
		t.Fatalf("clear: %d, records=%+v", deleted.StatusCode, fake.Env().ChatRequests())
	}
}

// #251: nested steps/contingencies/parameters must survive the marker parser;
// the historical single-level and multi-marker forms keep their meaning.
func TestToolMarkerParsesNestedJSON(t *testing.T) {
	nested := `{"source_task_id":"task-1","steps":[{"capability":"remesh","parameters":{"target_polycount":20000,"nested":{"a":[1,2]}}}]}`
	markers := parseToolMarkers("do it [[fake:tool:plan_model_processing " + nested +
		"]] then [[fake:tool:get_processing_plan {\"plan_id\":\"p1\"}]]")
	if len(markers) != 2 {
		t.Fatalf("markers = %+v", markers)
	}
	if markers[0].name != "plan_model_processing" || markers[0].arguments != nested {
		t.Fatalf("nested arguments = %q", markers[0].arguments)
	}
	if markers[1].name != "get_processing_plan" || markers[1].arguments != `{"plan_id":"p1"}` {
		t.Fatalf("second marker = %+v", markers[1])
	}
	// A brace inside a string does not end the object.
	quoted := `{"prompt":"close } and { braces"}`
	markers = parseToolMarkers("[[fake:tool:process_model " + quoted + "]]")
	if len(markers) != 1 || markers[0].arguments != quoted {
		t.Fatalf("quoted braces = %+v", markers)
	}
	// A malformed object falls back to empty arguments, not a lost marker.
	markers = parseToolMarkers(`[[fake:tool:no_args]] [[fake:tool:bad {"x":}]]`)
	if len(markers) != 2 || markers[0].name != "no_args" || markers[0].arguments != "" ||
		markers[1].name != "bad" || markers[1].arguments != `{"x":}` {
		t.Fatalf("fallback markers = %+v", markers)
	}
}

func TestModelFixtureEndpointServesAGLB(t *testing.T) {
	fake, err := fakeupstream.New(fakeupstream.Config{}, Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	response, err := http.Get(server.URL + fakeupstream.ModelFixturePath)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "model/gltf-binary" {
		t.Fatalf("fixture response = %d %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	raw, _ := io.ReadAll(response.Body)
	if len(raw) < 12 || string(raw[:4]) != "glTF" {
		t.Fatalf("fixture is not a GLB: %d bytes %q", len(raw), raw[:min(4, len(raw))])
	}
}

// #241: the fake-only prompt_from_preferences convention reads the framed
// preference items from the system message and carries them into the tool prompt.
func TestPromptFromPreferencesReadsTheSystemPreferenceBlock(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	tools := []map[string]any{{"type": "function", "function": map[string]any{"name": "refine_image"}}}
	marker := ToolMarkerFor("refine_image", `{"prompt_from_preferences":true}`)
	system := "<<<PREFERENCES>>>\n用户取舍：\n- 已选用：an ink-wash fox（@img3）\n" +
		"- 已否决：a photorealistic face（@img2）；原因：风格不对：too realistic\n<<<END_PREFERENCES>>>"
	messages := []map[string]any{
		{"role": "system", "content": system},
		{"role": "user", "content": "draw it " + marker},
	}
	status, body := f.chat(map[string]any{"model": "m", "messages": messages, "tools": tools})
	arguments := dig(t, body, "choices", 0, "message", "tool_calls", 0, "function", "arguments")
	var decoded map[string]string
	if status != http.StatusOK || json.Unmarshal([]byte(arguments.(string)), &decoded) != nil {
		t.Fatalf("arguments = %v (%d)", arguments, status)
	}
	want := "已选用：an ink-wash fox（@img3） | 已否决：a photorealistic face（@img2）；原因：风格不对：too realistic"
	if decoded["prompt"] != want {
		t.Fatalf("prompt = %q; want %q", decoded["prompt"], want)
	}
	// No preference frame in the system message yields an empty prompt, and the
	// arguments stay valid JSON.
	messages[0]["content"] = "no preferences here"
	_, empty := f.chat(map[string]any{"model": "m", "messages": messages, "tools": tools})
	arguments = dig(t, empty, "choices", 0, "message", "tool_calls", 0, "function", "arguments")
	decoded = nil
	if json.Unmarshal([]byte(arguments.(string)), &decoded) != nil || decoded["prompt"] != "" {
		t.Fatalf("without a block: %v", arguments)
	}
	// A content-parts system message is read too.
	messages[0]["content"] = []map[string]string{{"type": "text", "text": system}}
	_, parts := f.chat(map[string]any{"model": "m", "messages": messages, "tools": tools})
	if arguments := dig(t, parts, "choices", 0, "message", "tool_calls", 0, "function", "arguments"); !strings.Contains(arguments.(string), "an ink-wash fox") {
		t.Fatalf("content parts: %v", arguments)
	}
}
