package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1466: a paid step agreed for one part of a split model never runs on the
// whole model or on another part, and one answer about a part is enough.

func partHarness(t *testing.T) *processingHarness {
	t.Helper()
	h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
		return []generation.Task{savedGLBTask("model-1"), splitTask("split-1", partsManifestJSON(t))}
	})
	h.nothingSelected = true
	return h
}

func partCall(source string) string {
	return `{"offering_id":"meshy/processing/retexture","prompt":"mossy",` + source + `}`
}

func partHistory(asked, refused, answer string) []chat.Message {
	history := []chat.Message{{Role: "assistant", Attachments: []chat.Attachment{
		{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"},
		{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: "split-1-model-1"},
	}}, {Role: "user", Content: asked}}
	if refused != "" {
		history = append(history, chat.Message{Role: "assistant", Content: "要改用另一个吗？",
			ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "retexture_model", Arguments: []byte(refused)}}},
			chat.Message{Role: "user", Content: answer})
	}
	return history
}

var partOtherSelected = chat.TurnOptions{Selection: []chat.Attachment{
	{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"}}}

const (
	partThree = `"source_task_id":"@model2#3"`
	partFile  = `"source_asset_id":"split-1-model-3"`
	partWhole = `"source_task_id":"@model2"`
)

func TestAQuestionAboutAPartNamesItAndOneAnswerSettlesIt_1466(t *testing.T) {
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, source := range []string{partThree, partFile} {
			h := partHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory("换贴图", "", ""), options)
			proposed, _ := h.content(result)["proposed_source"].(map[string]any)
			if !result.NoSubmission || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") || proposed["handle"] != "@model2#3" {
				t.Fatalf("%s, %s: %s", name, source, result.AgentContent)
			}
			for _, retry := range []string{partThree, partFile} {
				h := partHarness(t)
				result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(retry), partHistory("换贴图", partCall(source), "好的"), options)
				if result.NoSubmission || len(h.gateway.frozen) != 1 || !strings.Contains(string(h.gateway.frozen[0].Input), "split-1-model-3") {
					t.Fatalf("%s, %s then %s: %s", name, source, retry, result.AgentContent)
				}
			}
		}
	}
}

func TestAYesToAPartIsNoYesToTheWholeModel_1466(t *testing.T) {
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, other := range []string{partWhole, `"source_task_id":"@model2#2"`} {
			h := partHarness(t)
			history := partHistory("换贴图", partCall(partThree), "好的")
			first := agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(other))}
			command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: first, Tool: h.tool("retexture_model"), History: history, Options: options}
			result, _ := h.execute(command)
			if !result.NoSubmission || !result.NotFailure || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") {
				t.Fatalf("%s, %s: %s", name, other, result.AgentContent)
			}
			// Insisting is a switch the person has not agreed to: they are asked.
			command.EarlierCalls = []chat.ToolCall{{ID: first.ID, Name: first.Name, Arguments: first.Arguments}}
			command.Call.ID = round1Of
			result, _ = h.execute(command)
			if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
				t.Fatalf("%s, %s insisted: %s", name, other, result.AgentContent)
			}
		}
	}
}

func TestAPartThePersonWroteIsNotTheWholeModel_1466(t *testing.T) {
	run := func(text, source string) (chat.ToolResult, *processingHarness) {
		h := partHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory(text, "", ""), chat.TurnOptions{})
		return result, h
	}
	for text, source := range map[string]string{"给 @model2#3 换贴图": partWhole, "给@model2#3换贴图": `"source_task_id":"@model2#1"`,
		"@model2#1 和 @model2#3 都换贴图": `"source_task_id":"@model2#2"`} {
		if result, h := run(text, source); !result.NoSubmission || !result.NotFailure || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") {
			t.Errorf("%q with %s: %s", text, source, result.AgentContent)
		}
	}
	for text, source := range map[string]string{"给 @model2#3 换贴图": partThree, "@model2#1 和 @model2#3 都换贴图": partThree,
		"参考 @model2#3，给整个 @model2 换贴图": partWhole, "给 @model2 换贴图": partThree} {
		if result, _ := run(text, source); result.NoSubmission {
			t.Errorf("%q with %s: %s", text, source, result.AgentContent)
		}
	}
}
