package openaicompatible_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/agents/openaicompatible"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	openaiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/openai/v1"
)

// emptyToolCallRequest asks the fake for a call of paint and, after it, a call
// that has only its ID (openaiv1.EmptyToolCallMarker).
func emptyToolCallRequest() agents.Request {
	return agents.Request{Model: "configured-model", Messages: []agents.Message{{Role: "user",
		Content: "paint " + openaiv1.ToolMarkerFor("paint", `{"prompt":"cat"}`) + " " + openaiv1.EmptyToolCallMarker}},
		Tools: []agents.Tool{{Name: "paint", Parameters: json.RawMessage(`{"type":"object"}`)}}}
}

// #800: a reply whose stream (or body) holds a call with only an ID, no name
// and no arguments, is returned without that call once it is assembled; the
// call of paint in the same reply stays whole, and the call line says which
// call was dropped, at warning level, with the request id and no content.
func TestAdapterDropsAToolCallThatNamesNoToolAndKeepsTheRest800(t *testing.T) {
	for name, stream := range map[string]bool{"stream": true, "body": false} {
		t.Run(name, func(t *testing.T) {
			var buffer strings.Builder
			logger := slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
			adapter := resilienceAdapter(t, resilienceFake(t, fakeupstream.Config{}), "test-key",
				func(config *openaicompatible.Config) { config.Logger = logger })
			var completion agents.Completion
			var err error
			if stream {
				completion, err = adapter.Stream(context.Background(), emptyToolCallRequest(), nil)
			} else {
				completion, err = adapter.Complete(context.Background(), emptyToolCallRequest())
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(completion.ToolCalls) != 1 || completion.ToolCalls[0].Name != "paint" ||
				string(completion.ToolCalls[0].Arguments) != `{"prompt":"cat"}` || completion.ToolCalls[0].ID != "call_fake_0" {
				t.Fatalf("tool calls = %#v, want only the call of paint", completion.ToolCalls)
			}
			line := buffer.String()
			for _, want := range []string{"level=WARN", "dropped_tool_calls=1", "dropped_tool_call_ids=call_fake_1", "request_id="} {
				if !strings.Contains(line, want) {
					t.Fatalf("log line lacks %q: %s", want, line)
				}
			}
			if strings.Contains(line, "cat") || strings.Contains(line, "fake:") {
				t.Fatalf("log line carries request content: %s", line)
			}
		})
	}
}

// #800: the fake refuses a request that sends back a call without a name, as
// the official request schema does; the round after the dropped call is sent
// without it and is answered. Before #800 the ID-only call was kept and its
// follow-up round failed with HTTP 400.
func TestTheRoundAfterADroppedCallIsAnswered800(t *testing.T) {
	adapter := resilienceAdapter(t, resilienceFake(t, fakeupstream.Config{}), "test-key", nil)
	request := emptyToolCallRequest()
	completion, err := adapter.Stream(context.Background(), request, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Messages = append(request.Messages, agents.Message{Role: "assistant", ToolCalls: completion.ToolCalls})
	for _, call := range completion.ToolCalls {
		request.Messages = append(request.Messages, agents.Message{Role: "tool", ToolCallID: call.ID, Content: "done"})
	}
	follow, err := adapter.Stream(context.Background(), request, nil)
	if err != nil || follow.Content != openaiv1.FixedReply {
		t.Fatalf("follow-up = %q, %v; want the fixed reply", follow.Content, err)
	}
}

// #800: a session that already stored a call naming no tool (before the
// Adapter dropped such calls) goes on: the request leaves that call and its
// tool result out, keeps the call of paint and its result, sends a named call
// without arguments with the empty object, and the fake, which refuses each of
// those shapes, answers it. The stored history is not rewritten.
func TestAStoredCallThatNamesNoToolIsNotSentAgain800(t *testing.T) {
	history := []agents.Message{
		{Role: "user", Content: "paint a cat"},
		{Role: "assistant", ToolCalls: []agents.ToolCall{
			{ID: "call-good", Name: "paint", Arguments: json.RawMessage(`{"prompt":"cat"}`)},
			{ID: "call-bad"},
			{ID: "call-bare", Name: "list_assets"},
		}},
		{Role: "tool", ToolCallID: "call-good", Content: "painted"},
		{Role: "tool", ToolCallID: "call-bad", Content: "unknown tool"},
		{Role: "tool", ToolCallID: "call-bare", Content: "no assets"},
		{Role: "assistant", ToolCalls: []agents.ToolCall{{ID: "call-alone"}}},
		{Role: "tool", ToolCallID: "call-alone", Content: "unknown tool"},
		{Role: "user", Content: "go on"},
	}
	tools := []agents.Tool{{Name: "paint", Parameters: json.RawMessage(`{"type":"object"}`)},
		{Name: "list_assets", Parameters: json.RawMessage(`{"type":"object"}`)}}

	// The upstream refuses what used to be sent: the fake on the old shape.
	fake := resilienceFake(t, fakeupstream.Config{})
	raw := `{"model":"configured-model","messages":[{"role":"user","content":"a"},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"call-bad","type":"function","function":{"name":""}}]},` +
		`{"role":"tool","tool_call_id":"call-bad","content":"x"}]}`
	old, err := http.NewRequest(http.MethodPost, fake+"/chat/completions", strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	old.Header.Set("Authorization", "Bearer test-key")
	old.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(old)
	if err == nil {
		defer response.Body.Close()
	}
	if err != nil || response.StatusCode != http.StatusBadRequest {
		t.Fatalf("the fake accepted a call without a name: %v %v", response, err)
	}

	var buffer strings.Builder
	logger := slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	adapter := resilienceAdapter(t, fake, "test-key", func(config *openaicompatible.Config) { config.Logger = logger })
	completion, err := adapter.Stream(context.Background(), agents.Request{Model: "configured-model", Messages: history, Tools: tools}, nil)
	if err != nil {
		t.Fatalf("the request with the stored call was refused: %v", err)
	}
	if completion.Content != openaiv1.FixedReply {
		t.Fatalf("reply = %q", completion.Content)
	}
	if len(history[1].ToolCalls) != 3 || len(history) != 8 {
		t.Fatalf("the stored history was changed: %#v", history)
	}
	if !strings.Contains(buffer.String(), "omitted_history_tool_calls=2") {
		t.Fatalf("log line lacks the omitted calls: %s", buffer.String())
	}

	// The wire itself: what goes out for the same history.
	var sent map[string]any
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(request.Body)
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}]}`))}, nil
	})
	wire := resilienceAdapter(t, "https://configured-agent.test/v1/", "test-key",
		func(config *openaicompatible.Config) { config.Client = &http.Client{Transport: transport} })
	if _, err := wire.Complete(context.Background(), agents.Request{Model: "configured-model", Messages: history, Tools: tools}); err != nil {
		t.Fatal(err)
	}
	var shape []string
	for _, item := range sent["messages"].([]any) {
		message := item.(map[string]any)
		entry, _ := message["role"].(string)
		if id, _ := message["tool_call_id"].(string); id != "" {
			entry += ":" + id
		}
		calls, _ := message["tool_calls"].([]any)
		for _, value := range calls {
			call := value.(map[string]any)
			function := call["function"].(map[string]any)
			entry += "+" + call["id"].(string) + "(" + function["name"].(string) + " " + function["arguments"].(string) + ")"
		}
		shape = append(shape, entry)
	}
	want := `user|assistant+call-good(paint {"prompt":"cat"})+call-bare(list_assets {})|tool:call-good|tool:call-bare|user`
	if got := strings.Join(shape, "|"); got != want {
		t.Fatalf("sent = %s\nwant %s", got, want)
	}
}

// #800 with #638: a stream that drew a picture and whose only call names no
// tool still ends with ErrInlineImageOutput once that call is dropped, never
// as an empty answer that would be sent again and billed again.
func TestADrawnPictureWithOnlyACallThatNamesNoToolIsNotAnEmptyAnswer800(t *testing.T) {
	stream := "data: {\"choices\":[{\"index\":0,\"delta\":{\"images\":[{\"type\":\"image_url\"}],\"tool_calls\":[{\"index\":0,\"id\":\"call_x\"}]}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(stream))}, nil
	})
	adapter := resilienceAdapter(t, "https://configured-agent.test/v1/", "test-key",
		func(config *openaicompatible.Config) { config.Client = &http.Client{Transport: transport} })
	_, err := adapter.Stream(context.Background(), emptyToolCallRequest(), nil)
	if !errors.Is(err, agents.ErrInlineImageOutput) {
		t.Fatalf("err = %v, want ErrInlineImageOutput", err)
	}
}
