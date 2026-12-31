package generationtool_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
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
	t.Parallel()
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, twoRodinHistory("参考 @img1 分割这个模型"), firstSelected)
	if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
		t.Fatalf("result = %s", result.AgentContent)
	}
}

func TestAModelMadeInThisReplyAsksUnlessThePersonWantedOne(t *testing.T) {
	t.Parallel()
	for text, asks := range map[string]bool{
		"用 @img1 给这个模型分割成部件":                          true,
		"给它生成一个新贴图再分割":                                true,
		"make a new texture for it and split it":      true,
		"做一个新模型然后分割成部件":                               false,
		"用 @img1 生成一个椅子，再分割成部件":                       false,
		"把 @img1 转成 3D 再分割":                           false,
		"make a chair, then split it into parts":      false,
		"give it a new look: make a rigging for it":   true,
		"生成一个好看的贴图并分割":                                true,
		"make a bright red chair and split it":        false,
		"make a chair with wood texture and split it": false,
		"做一个机器人并绑骨":                                   false,
		"做一个木头材质的椅子再分割":                               false,
		"给它做一个颜色更亮的版本":                                true,
		"给它做一个新的拓扑":                                   true,
		"把 @img1 做一个3D版本再分割":                          false,
		"做一把椅子，再分割成部件":                                false,
		"再做一只机器狗并绑骨":                                  false,
		"生成一辆车再拆分":                                    false,
		"design a chair and split it":                 false,
		"给它做一套新贴图再分割":                                 true,
		"给它做个挥手的动作":                                   true,
		"make a waving motion for it":                 true,
		"做一个会挥手动作的机器人再绑骨":                             false,
		"design a new texture for it and split it":    true,
		"给它做一套 LOD 再绑骨":                               true,
		"给它生成一套PBR再拆分":                                true,
		"keep the design and split it":                true,
		"make all of it red":                          true,
		"design an owl and split it":                  false,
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
	t.Parallel()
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

// A plan of free local steps has no cost to protect: only a paid one asks.
func TestAPlanOfFreeStepsDoesNotAskForItsModel(t *testing.T) {
	t.Parallel()
	for steps, asks := range map[string]bool{
		`[{"capability":"model-split","parameters":{"mode":"primitive"}}]`:        false,
		`[{"capability":"remesh","parameters":{"target_polycount":20000}}]`:       true,
		`[{"capability":"model-split","parameters":{}},{"capability":"rigging"}]`: true,
	} {
		h := newAgentPlanHarness(t, "auto", false)
		source := h.gateway.tasks["model-1"]
		for index := range source.Assets {
			if source.Assets[index].Role == "model" {
				source.Assets[index].MediaType = "model/gltf-binary"
			}
		}
		second := source
		second.ID = "model-2"
		h.gateway.tasks["model-1"], h.gateway.tasks["model-2"] = source, second
		command := h.command(`{"source_task_id":"model-1","steps":` + steps + `}`)
		command.History = []chat.Message{{Role: "user", Content: "处理一下"}}
		result, err := h.executor.Execute(context.Background(), command, nil)
		if err != nil || (h.content(result)["source_confirmation_required"] == true) != asks {
			t.Errorf("%s: %v %s", steps, err, result.AgentContent)
		}
	}
}

func TestOneModelNeedsNoQuestion(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task { return []generation.Task{rodinTask(h)} })
	h.nothingSelected = true
	arguments := strings.Replace(unnamedArguments, "{", `{"source_task_id":"@model1",`, 1)
	if result, _ := h.runWith("owner-a", "session-a", "process_model", arguments, firstRodinHistory("分割成部件"), chat.TurnOptions{}); result.NoSubmission {
		t.Fatalf("result = %s", result.AgentContent)
	}
}

func TestTheResultNamesTheModelItUsed(t *testing.T) {
	t.Parallel()
	h := twoRodins(t)
	result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, twoRodinHistory("把 @model2 分割成部件"), firstSelected)
	source, _ := h.content(result)["source_model"].(map[string]any)
	if result.NoSubmission || source["handle"] != "@model2" || source["task_id"] != "rodin-2" {
		t.Fatalf("result = %s", result.AgentContent)
	}
}

// The person's request is the message before the Agent's own question, and an
// approved plan's or a list item's text is the service's: neither asks again.
func TestAModelMadeForAnEarlierRequestIsNotAskedAbout(t *testing.T) {
	t.Parallel()
	asked := append(firstRodinHistory("做一个新模型然后分割成部件"),
		chat.Message{Role: "assistant", Content: "要什么风格？"}, chat.Message{Role: "user", Content: "卡通"})
	done := append(firstRodinHistory("做一个新模型"), madeSecond(), chat.Message{Role: "user", Content: "分割这个模型"})
	written := firstRodinHistory("继续")
	written[1].ServerGenerated = true
	planned := firstSelected
	planned.PlanContinuation = "plan"
	for name, test := range map[string]struct {
		history []chat.Message
		options chat.TurnOptions
		asks    bool
	}{
		"answered question": {asked, firstSelected, false},
		"finished request":  {done, firstSelected, true},
		"approved plan":     {firstRodinHistory("继续"), planned, false},
		"list item":         {written, firstSelected, false},
	} {
		h := twoRodins(t)
		if result, _ := h.runInReply("owner-a", "session-a", "process_model", secondArguments, test.history, madeSecond(), test.options); result.NoSubmission != test.asks {
			t.Fatalf("%s: %s", name, result.AgentContent)
		}
	}
}

// A paid step of this reply ran on @model2 after the person agreed to it, asked
// by another tool; the next step on its result does not ask again.
func TestAChainIsAskedAboutOnce(t *testing.T) {
	t.Parallel()
	for _, options := range []chat.TurnOptions{{}, firstSelected} {
		h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task {
			second, third := rodinTask(h), rodinTask(h)
			second.ID, third.ID = "rodin-2", "rodin-3"
			third.Offering, _ = h.gateway.product.Get("hyper3d/bang/rodin-task")
			third.Input = []byte(`{"source_task":"rodin-2"}`)
			return []generation.Task{rodinTask(h), second, third}
		})
		h.nothingSelected = true
		history := append(twoRodinHistory("处理一下"),
			chat.Message{Role: "assistant", Content: "用 @model2？", ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "plan_model_processing", Arguments: []byte(secondArguments)}}},
			chat.Message{Role: "user", Content: "可以"})
		turn := chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: "split", Name: "process_model", TaskID: "rodin-3"}}}
		arguments := `{"source_task_id":"rodin-3","step":"mesh-segmentation","offering_id":"tripo/geometry/smartsegment-model"}`
		result, _ := h.runInReply("owner-a", "session-a", "process_model", arguments, history, turn, options)
		if result.NoSubmission || len(h.gateway.frozen) != 1 {
			t.Fatalf("asked again: %s", result.AgentContent)
		}
	}
}

// An answer that names another model is no yes to the one the Agent repeats,
// and a model named by its version is named.
func TestAnAnswerForAnotherModelIsNotAYes(t *testing.T) {
	t.Parallel()
	for _, options := range []chat.TurnOptions{{}, firstSelected} {
		for answer, asks := range map[string]bool{"@model1": true, "3D v1": true, "用3Dv1": true, "3D v2": false, "用3Dv2": false, "可以": false} {
			h := twoRodins(t)
			h.executor.SetModelVersions(func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
				return map[generation.TaskID]int{"rodin-1": 1, "rodin-2": 2}, nil
			})
			history := append(twoRodinHistory("分割成部件"),
				chat.Message{Role: "assistant", Content: "用 @model1 还是 @model2？",
					ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "process_model", Arguments: []byte(secondArguments)}}},
				chat.Message{Role: "user", Content: answer})
			if result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, history, options); result.NoSubmission != asks {
				t.Fatalf("selected %v, %q: %s", len(options.Selection) > 0, answer, result.AgentContent)
			}
		}
		// Named by version at once, without a question before.
		h := twoRodins(t)
		h.executor.SetModelVersions(func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
			return map[generation.TaskID]int{"rodin-1": 1, "rodin-2": 2}, nil
		})
		if result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, twoRodinHistory("分割 3D v2"), options); result.NoSubmission {
			t.Fatalf("named by version, asked: %s", result.AgentContent)
		}
	}
}

// A direction card's option may name its model in the description only; the
// answer carries the label, and the person is not asked again.
func TestAPickedOptionThatNamesItsModelIsNotAskedAgain(t *testing.T) {
	t.Parallel()
	for _, options := range []chat.TurnOptions{{}, {Selection: []chat.Attachment{
		{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-2"}}}} {
		for description, asks := range map[string]bool{"用 @model1 做": false, "用 @model2 做": true, "": true} {
			h, repo := choiceHarness(t, "auto")
			h.nothingSelected = true
			if _, err := repo.InsertMessageIfAbsent(context.Background(), "owner-a", chat.Message{ID: "turn-0", SessionID: "session-a",
				Role: "assistant", Content: "reply", CreatedAt: time.Now().UTC()}, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
			step := &chat.ChoiceStep{Tool: "process_model", Capability: "mesh-segmentation", Model: "tripo/geometry/smartsegment-model"}
			card, err := repo.CreateChoice(context.Background(), chat.Choice{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-0",
				CallID: "ask", Kind: "next_step", Options: []chat.ChoiceOption{{ID: "a", Label: "分割", Description: description, Step: step}}, CreatedAt: time.Now().UTC()})
			if err != nil {
				t.Fatal(err)
			}
			history := []chat.Message{{Role: "assistant", Attachments: []chat.Attachment{
				{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"},
				{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-2"}}},
				{ID: "u-1", Role: "user", Content: "选择：分割"}}
			second := rodinTask(h)
			second.ID = "rodin-2"
			h.gateway.tasks[second.ID] = second
			scope := &chat.ChoiceScope{ChoiceID: card.ID, OptionID: "a", OptionLabel: "分割", Step: step, CostHidden: true}
			arguments := `{"source_task_id":"@model1","step":"mesh-segmentation","offering_id":"tripo/geometry/smartsegment-model"}`
			result, _ := h.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Options: options,
				Call: agents.ToolCall{ID: "call-1", Name: "process_model", Arguments: []byte(arguments)}, Tool: h.tool("process_model"), History: history, ChoiceScope: scope})
			if asked := strings.Contains(result.AgentContent, "source_confirmation_required"); asked != asks {
				t.Fatalf("selected %v, %q: %s", len(options.Selection) > 0, description, result.AgentContent)
			}
		}
	}
}

// A call handed back to the Agent and made again in the same reply (#1463) put
// no question to the person: their next message is no yes to its model.
func TestACorrectedCallIsNoAnsweredQuestion(t *testing.T) {
	t.Parallel()
	for _, options := range []chat.TurnOptions{{}, firstSelected} {
		for _, corrected := range []bool{true, false} {
			h := twoRodins(t)
			calls := []chat.ToolCall{{ID: "refused", Name: "process_model", Arguments: []byte(secondArguments)}}
			if corrected {
				calls = append(calls, chat.ToolCall{ID: "again", Name: "process_model", Arguments: []byte(secondArguments), TaskID: "rodin-3"})
			}
			history := append(twoRodinHistory("分割成部件"), chat.Message{Role: "assistant", Content: "@model2", ToolCalls: calls},
				chat.Message{Role: "user", Content: "再来一次"})
			if result, _ := h.runWith("owner-a", "session-a", "process_model", secondArguments, history, options); result.NoSubmission != corrected {
				t.Errorf("selected %v, corrected %v: %s", len(options.Selection) > 0, corrected, result.AgentContent)
			}
		}
	}
}
