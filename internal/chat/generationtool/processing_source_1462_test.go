package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1462: a paid step never runs on a model the person did not mean without
// asking, and the result says which model it used.

var firstSelected = chat.TurnOptions{Selection: []chat.Attachment{
	{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}}

var secondArguments = strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model2",`, 1)

func madeSecond() chat.Message {
	return chat.Message{Role: "assistant",
		ToolCalls:   []chat.ToolCall{{ID: "made", Name: "create_model_3d_from_image", TaskID: "rodin-2"}},
		Attachments: []chat.Attachment{{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-2"}}}
}

func firstRodinHistory(text string) []chat.Message {
	return []chat.Message{{Role: "assistant", Attachments: []chat.Attachment{
		{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}},
		{Role: "user", Content: text}}
}

func TestAPictureHandleKeepsTheSelectedModelChecked(t *testing.T) {
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, twoRodinHistory("参考 @img1 分割这个模型"), firstSelected)
	if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
		t.Fatalf("result = %s", result.AgentContent)
	}
}

func TestAModelMadeInThisReplyAsksUnlessThePersonWantedOne(t *testing.T) {
	for text, asks := range map[string]bool{
		"用 @img1 给这个模型分割成部件":                     true,
		"给它生成一个新贴图再分割":                           true,
		"make a new texture for it and split it": true,
		"做一个新模型然后分割成部件":                          false,
		"用 @img1 生成一个椅子，再分割成部件":                  false,
		"把 @img1 转成 3D 再分割":                      false,
		"make a chair, then split it into parts": false,
	} {
		h := twoRodins(t)
		result, _ := h.runInReply("owner-a", "session-a", "process_model", secondArguments, firstRodinHistory(text), madeSecond(), firstSelected)
		if result.NoSubmission != asks || (len(h.gateway.frozen) == 0) != asks {
			t.Fatalf("%q: %s", text, result.AgentContent)
		}
		if asks && h.content(result)["source_confirmation_required"] != true {
			t.Fatalf("%q: %s", text, result.AgentContent)
		}
	}
}

func TestSeveralModelsAndNoneSelectedAsksOnce(t *testing.T) {
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, twoRodinHistory("分割成部件"), chat.TurnOptions{})
	content := h.content(result)
	message, _ := content["error"].(string)
	if !result.NoSubmission || !result.NotFailure || len(h.gateway.frozen) != 0 || content["source_confirmation_required"] != true ||
		!strings.Contains(message, "@model1") || !strings.Contains(message, "@model2") {
		t.Fatalf("result = %s", result.AgentContent)
	}
	// One answer is enough, by handle or by accepting what was offered.
	for _, answer := range []string{"@model2", "第二个"} {
		h := twoRodins(t)
		history := append(twoRodinHistory("分割成部件"),
			chat.Message{Role: "assistant", Content: "用 @model1 还是 @model2？",
				ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "process_model", Arguments: []byte(secondArguments)}}},
			chat.Message{Role: "user", Content: answer})
		if result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, history, chat.TurnOptions{}); result.NoSubmission {
			t.Fatalf("%q asked again: %s", answer, result.AgentContent)
		}
	}
}

func TestOneModelNeedsNoQuestion(t *testing.T) {
	h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task { return []generation.Task{rodinTask(h)} })
	h.nothingSelected = true
	arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model1",`, 1)
	if result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, firstRodinHistory("分割成部件"), chat.TurnOptions{}); result.NoSubmission {
		t.Fatalf("result = %s", result.AgentContent)
	}
}

func TestTheResultNamesTheModelItUsed(t *testing.T) {
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, twoRodinHistory("把 @model2 分割成部件"), firstSelected)
	source, _ := h.content(result)["source_model"].(map[string]any)
	if result.NoSubmission || source["handle"] != "@model2" || source["task_id"] != "rodin-2" {
		t.Fatalf("result = %s", result.AgentContent)
	}
}
