package chat_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents/openaicompatible"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	openaiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/openai/v1"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
)

// #800 end to end on the fake: the real Chat Completions Adapter, through the
// orchestrator, over a reply whose stream holds a call of the configured tool
// and a call with only an ID (openaiv1.EmptyToolCallMarker). The ID-only call
// is not kept in the session; the call of the tool runs and is stored as
// usual; and the round after it, which the fake refuses with HTTP 400 when it
// carries a call without a name, is answered, so the turn ends with the reply.
func TestTheFakesIDOnlyToolCallNeitherEntersTheSessionNorBreaksTheNextRound800(t *testing.T) {
	schema := configuredChatSchema(t)
	schema.Roles.System, schema.Roles.User = "system", "user"
	schema.Roles.Assistant, schema.Roles.Tool = "assistant", "tool"
	fake, err := registry.New(fakeupstream.Config{})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	adapter, err := openaicompatible.New(openaicompatible.Config{
		BaseURL: server.URL + openaiv1.Prefix, APIKey: "fake-key",
		EndpointPath: "/chat/completions", AuthorizationName: "Authorization", AuthorizationType: "Bearer",
		RequestTimeout: 10 * time.Second, ScannerMaxBytes: 1 << 20, ErrorBodyMaxBytes: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
		config.UserRole, config.AssistantRole = "user", "assistant"
	})
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: adapter, Tools: scriptedToolExecutor{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	tool := schema.Tools[0].Name
	content := openaiv1.ToolMarkerFor(tool, `{"prompt":"paint"}`) + " " + openaiv1.EmptyToolCallMarker
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Process(ctx, chat.ProcessTurn{
		OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if sent := len(fake.Env().ChatRequests()); sent != 2 {
		t.Fatalf("requests = %d, want the call round and the round after it", sent)
	}
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored := messages[len(messages)-1]
	if stored.ID != assistant.ID || stored.Content != openaiv1.FixedReply {
		t.Fatalf("assistant = %q (%s), want the fixed reply of the round after the call", stored.Content, stored.ID)
	}
	if len(stored.ToolCalls) != 1 || stored.ToolCalls[0].Name != tool {
		t.Fatalf("stored calls = %#v, want only the call of %s", stored.ToolCalls, tool)
	}
	for _, call := range stored.ToolCalls {
		if call.Name == "" {
			t.Fatalf("a call without a name was stored: %#v", stored.ToolCalls)
		}
	}
}
