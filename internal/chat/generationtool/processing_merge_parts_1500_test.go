package generationtool_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1500: the page selects a split model with its first file, so @selected is the
// whole model. When the person's words mention parts, a merge of all of them goes
// back to the Agent once, with the handles to choose from.
func TestAMergeOfAWholeSplitModelIsCheckedOnce_1500(t *testing.T) {
	t.Parallel()
	selected := chat.TurnOptions{Selection: []chat.Attachment{{Handle: "@model2", Kind: chat.AttachmentKindModel,
		Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: "split-1-model-1"}}}
	run := func(said, sources string, change func(*chat.ToolCommand)) (chat.ToolResult, *processingHarness) {
		h := splitHarness(t)
		command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Tool: h.tool("process_model"),
			Call:    agents.ToolCall{ID: round0Of, Name: "process_model", Arguments: []byte(`{"step":"model-merge","source_assets":[` + sources + `]}`)},
			History: partHistory(said, "", ""), Options: selected}
		if change != nil {
			change(&command)
		}
		result, _ := h.execute(command)
		return result, h
	}
	handedBack := func(result chat.ToolResult, h *processingHarness) bool {
		return len(h.gateway.frozen) == 0 && result.NoSubmission && result.NotFailure &&
			strings.Contains(result.Error, "@model2 是拆分结果") && strings.Contains(result.Error, "@model2#1, @model2#2, @model2#3")
	}
	for _, test := range []struct {
		said, sources string
		back          bool
	}{
		{"把选中的 1 号和 @model1 合并", `"@selected","@model1"`, true},
		{"把选中模型的第 1 个部件和 @model1 合并", `"@selected","@model1"`, true},
		{"把选中的最后一个部件和 @model1 合并", `"@selected","@model1"`, true},
		{"把 @model2#1 和 @model1 合并", `"@selected","@model1"`, true},
		{"把 @model2#2 和 @model1 合并", `"split-1","@model1"`, true},
		{"把选中的合并，不要 1 号", `"@selected"`, true},
		{"merge the second part with @model1", `"@selected","@model1"`, true},
		// Nothing about parts, or all of them.
		{"把选中的和 @model1 合并", `"@selected","@model1"`, false},
		{"把选中的模型和 @model1 合并成 1 个模型", `"@selected","@model1"`, false},
		{"把选中的全部部件合并", `"@selected"`, false},
		{"merge all parts", `"@selected"`, false},
		// What scripts/regression/agent-model-source-fake.py says: its model calls once.
		{"把 @model2 的全部部件合并回去", `"@model2"`, false},
		// The Agent already named parts, or no split model is taken whole.
		{"把选中的 1 号和 @model1 合并", `"@model2#1","@model1"`, false},
		{"把选中的 1 号和 3 号合并", `"@model2#1","split-1-model-3"`, false},
	} {
		result, h := run(test.said, test.sources, nil)
		if test.back && !handedBack(result, h) || !test.back && len(h.gateway.frozen) != 1 {
			t.Errorf("%s %s: frozen=%d %s", test.said, test.sources, len(h.gateway.frozen), result.Error)
		}
	}

	// The part named afterwards is merged alone.
	_, h := run("把选中的 1 号和 @model1 合并", `"@model2#1","@model1"`, nil)
	var input struct {
		Sources []string `json:"source_assets"`
	}
	if len(h.gateway.frozen) != 1 || json.Unmarshal(h.gateway.frozen[0].Input, &input) != nil ||
		strings.Join(input.Sources, ",") != "split-1-model-1,model-1-glb" {
		t.Fatalf("merged %v", input.Sources)
	}
	// The same call in a later round runs.
	if result, h := run("把选中的 1 号和 @model1 合并", `"@selected","@model1"`, func(command *chat.ToolCommand) {
		command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: command.Call.Name, Arguments: command.Call.Arguments}}
		command.Call.ID = round1Of
	}); len(h.gateway.frozen) != 1 {
		t.Fatalf("the repeated call did not run: %s", result.Error)
	}
	// The answer to a card keeps the parts written before it.
	if result, h := run("把选中的 1 号和 @model1 合并", `"@selected","@model1"`, func(command *chat.ToolCommand) {
		command.History = append(command.History, chat.Message{Role: "assistant", Content: "用哪种方式？"}, chat.Message{Role: "user", Content: "保留原来的位置"})
		command.ChoiceScope = &chat.ChoiceScope{}
	}); !handedBack(result, h) {
		t.Fatalf("after a card: %s", result.Error)
	}
}
