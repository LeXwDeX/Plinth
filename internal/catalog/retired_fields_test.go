package catalog_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// toolLimitDeclarations are what a Catalog written before #553 declared for the
// per-reply tool call limit, each inserted after an anchor of the current
// default Catalog.
var toolLimitDeclarations = []struct {
	anchor, insert string
	before         bool
}{
	{`"max_listed_models": 20,`, `
        "max_tool_calls_per_reply": 100,
        "max_tool_calls_per_reply_setting": "agent_max_tool_calls_per_reply",
        "max_tool_calls_per_reply_maximum": 100,`, false},
	{`"llm_context_window_tokens": {`, `"agent_max_tool_calls_per_reply": {
            "type": "string",
            "environment": [{"name": "AGENT_MAX_TOOL_CALLS_PER_REPLY"}],
            "default": ""
          },
          `, true},
	{`"turn_stopped": "已按要求停止本轮生成",`, `
          "tool_round_limit": "本次回复的工具调用次数已用完（上限 {limit} 次），如需继续请再发一条消息",
          "tool_round_limit_pending": "以下操作本轮未执行，确认后请再发一条消息继续：",
          "tool_round_limit_pending_item": "- {tool}：{intent}",
          "tool_round_limit_pending_tool": "- {tool}",`, false},
	{`"chat.presentation.messages.turn_stopped": "Generation for this turn was stopped as requested",`, `
            "chat.presentation.messages.tool_round_limit": "The tool call limit for this reply has been reached (limit: {limit}).",
            "chat.presentation.messages.tool_round_limit_pending": "The following actions were not run this turn:",
            "chat.presentation.messages.tool_round_limit_pending_item": "- {tool}: {intent}",`, false},
	{`"awaiting_approval": "awaiting_approval",`, `
          "tool_limit": "tool_limit",`, false},
	{`"ui.studio.context.compact_busy": "回复进行中，结束后再压缩",`, `
        "ui.studio.tool_calls.label": "工具调用次数",
        "ui.studio.tool_calls.hint": "本次回复已执行的工具调用；到上限后 Agent 会总结并请你确认。",`, false},
	{`"ui.studio.context.compact_busy": "A reply is running; compact after it ends",`, `
            "ui.studio.tool_calls.label": "Tool calls",
            "ui.studio.tool_calls.hint": "Tool calls in this reply; at the limit the Agent summarizes and asks you to continue.",`, false},
}

func withToolLimitDeclarations(t *testing.T, source []byte) []byte {
	t.Helper()
	for _, declaration := range toolLimitDeclarations {
		if bytes.Count(source, []byte(declaration.anchor)) != 1 {
			t.Fatalf("anchor %q is not unique in the default Catalog", declaration.anchor)
		}
		replacement := declaration.anchor + declaration.insert
		if declaration.before {
			replacement = declaration.insert + declaration.anchor
		}
		source = bytes.Replace(source, []byte(declaration.anchor), []byte(replacement), 1)
	}
	return source
}

// #553: the default Catalog declares no tool call limit, neither for the
// server nor in the public Schema.
func TestDefaultCatalogDeclaresNoToolCallLimit(t *testing.T) {
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, retired := range []string{
		"max_tool_calls_per_reply", "AGENT_MAX_TOOL_CALLS_PER_REPLY", "tool_round_limit",
		`"tool_limit"`, "ui.studio.tool_calls.label", "ui.studio.tool_calls.hint",
	} {
		if bytes.Contains(source, []byte(retired)) {
			t.Errorf("default Catalog still declares %s", retired)
		}
	}
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(taskCatalog.Application().Public())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(public, []byte("agent_limits")) || bytes.Contains(public, []byte("max_tool_calls")) {
		t.Fatal("the public Schema still carries a tool call limit")
	}
	// #553 over #665: the per-turn tool round bound is an operator opt-in,
	// the default Catalog leaves it unset so the count is only displayed.
	if rounds := taskCatalog.Application().Chat.Agent.MaxToolRoundsPerTurn; rounds != 0 {
		t.Fatalf("default max_tool_rounds_per_turn = %d, want 0 (no bound)", rounds)
	}
	messages := taskCatalog.Application().Content.Messages
	english := taskCatalog.Application().Localization.Bundles["en"].Messages
	for _, text := range []string{messages["ui.studio.tool_calls.turn"], english["ui.studio.tool_calls.turn"]} {
		if !strings.Contains(text, "{count}") || strings.Contains(text, "/") {
			t.Fatalf("ui.studio.tool_calls.turn = %q", text)
		}
	}
}

// #553: a custom CATALOG_FILE written before the limit went still loads; the
// retired declarations are dropped, not read. Any other unknown key is still
// refused by the strict decode.
func TestCatalogWithRetiredToolCallLimitStillLoads(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	legacy := withToolLimitDeclarations(t, source)
	loaded, err := catalog.Load(bytes.NewReader(legacy))
	if err != nil {
		t.Fatalf("a Catalog with the retired tool call limit is refused: %v", err)
	}
	application := loaded.Application()
	if _, exists := application.Runtime.Configuration.Settings["agent_max_tool_calls_per_reply"]; exists {
		t.Fatal("the retired runtime setting was kept")
	}
	if _, exists := application.Content.Messages["ui.studio.tool_calls.label"]; exists {
		t.Fatal("the retired counter text was kept")
	}
	if _, exists := application.Localization.Bundles["en"].Messages["ui.studio.tool_calls.hint"]; exists {
		t.Fatal("the retired English counter text was kept")
	}
	if application.Chat.State.TurnEndReasons.Completed != "completed" {
		t.Fatalf("turn end reasons = %#v", application.Chat.State.TurnEndReasons)
	}

	unknown := bytes.Replace(source, []byte(`"max_listed_models": 20,`),
		[]byte(`"max_listed_models": 20, "max_tool_calls_per_turn": 5,`), 1)
	if bytes.Equal(unknown, source) {
		t.Fatal("fixture not found")
	}
	if _, err := catalog.Load(bytes.NewReader(unknown)); err == nil || !strings.Contains(err.Error(), "max_tool_calls_per_turn") {
		t.Fatalf("an unknown key is not refused: %v", err)
	}
}

// #490, #511: a custom CATALOG_FILE of 1.8 declared a consent mode on every
// tool's execution and an agent_bind route; neither is read any more, so the
// document still loads, in the generation tools, the agent tools and the MCP
// presets alike.
func TestCatalogWithRetiredConsentAndAgentBindStillLoads(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	application := document["application"].(map[string]any)
	addConsent := func(tools any) int {
		count := 0
		for _, tool := range tools.([]any) {
			execution := tool.(map[string]any)["execution"].(map[string]any)
			execution["consent"] = "required"
			count++
		}
		return count
	}
	chat := application["chat"].(map[string]any)
	touched := addConsent(chat["tools"]) + addConsent(chat["agent_tools"])
	for _, preset := range application["agent_configuration"].(map[string]any)["mcp_presets"].([]any) {
		touched += addConsent(preset.(map[string]any)["tools"])
	}
	if touched == 0 {
		t.Fatal("no tool in the default Catalog to carry a consent mode")
	}
	routes := application["runtime"].(map[string]any)["http"].(map[string]any)["routes"].(map[string]any)
	routes["agent_bind"] = "/api/v1/chat/sessions/{session_id}/agent/bind"
	legacy, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Load(bytes.NewReader(legacy)); err != nil {
		t.Fatalf("a Catalog with the retired consent and agent_bind keys is refused: %v", err)
	}
}

// #810: a custom CATALOG_FILE written before #810 declared the workspace-model
// confirmation texts and the 转 3D confirmation dialog's words; nothing reads
// them any more, so the document still loads.
func TestCatalogWithRetiredWorkspaceModelConfirmationStillLoads810(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	application := document["application"].(map[string]any)
	messages := application["chat"].(map[string]any)["presentation"].(map[string]any)["messages"].(map[string]any)
	for _, key := range []string{"model_choice_workspace_conflict", "model_choice_card", "model_choice_card_question"} {
		messages[key] = "{workspace} {recommended}"
	}
	confirm := []string{"title", "description", "cost", "cost_one", "confirm", "change", "cancel"}
	content := application["content"].(map[string]any)["messages"].(map[string]any)
	for _, key := range confirm {
		content["ui.studio.model3d_confirm."+key] = "x"
	}
	bundles := application["localization"].(map[string]any)["bundles"].(map[string]any)
	for _, raw := range bundles {
		bundle := raw.(map[string]any)
		if fields, ok := bundle["fields"].(map[string]any); ok {
			fields["chat.presentation.messages.model_choice_card"] = "x"
		}
		if texts, ok := bundle["messages"].(map[string]any); ok {
			for _, key := range confirm {
				texts["ui.studio.model3d_confirm."+key] = "x"
			}
		}
	}
	legacy, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := catalog.Load(bytes.NewReader(legacy))
	if err != nil {
		t.Fatalf("a Catalog with the retired #810 confirmation texts is refused: %v", err)
	}
	if _, exists := loaded.Application().Content.Messages["ui.studio.model3d_confirm.title"]; exists {
		t.Fatal("the retired 转 3D confirmation text was kept")
	}
}

// #1242: every approval mode now redraws a rejected view only within
// max_attempts_per_view, so the receipt for a redraw without a limit is gone.
// A custom CATALOG_FILE written before still declares it and still loads.
func TestCatalogWithRetiredConsistencyRedrawStillLoads1242(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	application := document["application"].(map[string]any)
	messages := application["chat"].(map[string]any)["three_view"].(map[string]any)["messages"].(map[string]any)
	messages["consistency_redraw"] = "{view} {attempt} {reasons}"
	legacy, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Load(bytes.NewReader(legacy)); err != nil {
		t.Fatalf("a Catalog with the retired consistency_redraw text is refused: %v", err)
	}
}
