package generationtool_test

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #875: without a card store the explanation card cannot be shown, so the call
// must not tell the Agent it is: it fails with nothing submitted, and the
// Schema text that says the card is on screen is never returned.
func TestSourceProviderExplanationWithoutACardStoreFailsInsteadOfClaimingACard_875(t *testing.T) {
	t.Parallel()
	h, _ := sourceProviderHarness(t, "auto")
	h.executor.SetChoices(nil)
	command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: "call-no-store", Name: "process_model",
			Arguments: []byte(`{"step":"rigging","source_task_id":"tripo-p2","use_default_offering":true}`)},
		Tool: h.tool("process_model")}
	result, err := h.executor.Execute(context.Background(), command, func(chat.ToolObservation) error { return nil })
	if err == nil || !result.NoSubmission || len(h.gateway.frozen) != 0 || h.gateway.submitCount != 0 {
		t.Fatalf("result = %+v err = %v frozen = %+v; want a failure with nothing submitted", result, err, h.gateway.frozen)
	}
	if strings.Contains(result.AgentContent, "explanation card") || strings.Contains(result.Error, "explanation card") {
		t.Fatalf("the result claims a card that was never shown: %+v", result)
	}
}
