package generationtool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

var splitSelected = chat.TurnOptions{Selection: []chat.Attachment{
	{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: "split-1-model-1"}}}

func partN(number string) string { return partCall(`"source_task_id":"@model2#` + number + `"`) }

// answerRuns reports whether a paid call on a part runs right after the answer.
func answerRuns(t *testing.T, refused, offer, answer, call string, options chat.TurnOptions) (bool, chat.ToolResult) {
	t.Helper()
	h := splitHarness(t)
	history := partHistory("换贴图", refused, answer)
	history[2].Content = offer
	result, _ := h.runWith("owner-a", "session-a", "retexture_model", call, history, options)
	return len(h.gateway.frozen) == 1, result
}

func TestAnOrdinalPicksAPartOnlyWhenSeveralAreInQuestion_1475(t *testing.T) {
	const ask = "要加工哪个部件：@model2#1 到 @model2#3？"
	for _, options := range []chat.TurnOptions{{}, partOtherSelected} {
		for answer, runs := range map[string]bool{"第 3 个": true, "第3个部件": true, "第三个吧": true, "三号": true, "3 号": true, "第 3 个，颜色深一点": true,
			"第 3 个方案": false, "第 3 张图那种": false, "做 3 个": false} {
			if ran, result := answerRuns(t, partCall(partWhole), ask, answer, partN("3"), options); ran != runs {
				t.Errorf("whole asked, %q: %s", answer, result.AgentContent)
			}
		}
		// One part was in question: the ordinal is the Agent's own numbering.
		for answer, runs := range map[string]bool{"第 2 个": false, "第 2 个部件": false, "2 号": true} {
			if ran, result := answerRuns(t, partN("3"), "用 @model2#3 吗？", answer, partN("2"), options); ran != runs {
				t.Errorf("one asked, %q: %s", answer, result.AgentContent)
			}
		}
	}
}

func TestANumberOfAnOptionIsNoPart_1475(t *testing.T) {
	for offer, runs := range map[string]bool{"@model2#3 换成哪种？1. 木纹 2. 石头": false, "@model2#3 换成哪种？\n1、木纹\n2、石头": false,
		"用哪个部件？\n1. @model2#1\n2. @model2#2": true, "用 @model2#3 吗？": true} {
		if ran, result := answerRuns(t, partN("3"), offer, "2", partN("2"), chat.TurnOptions{}); ran != runs {
			t.Errorf("%q: %s", offer, result.AgentContent)
		}
		// The part they were asked about still runs.
		if ran, result := answerRuns(t, partN("3"), offer, "2", partN("3"), chat.TurnOptions{}); !runs && !ran {
			t.Errorf("%q, the part in question: %s", offer, result.AgentContent)
		}
	}
	if ran, result := answerRuns(t, partN("3"), "@model2#3 换成哪种？1. 木纹 2. 石头", "部件 2", partN("2"), chat.TurnOptions{}); !ran {
		t.Errorf("a part named as one: %s", result.AgentContent)
	}
}

func TestADeclinedOrQueriedPartIsNotPaidFor_1475(t *testing.T) {
	for _, options := range []chat.TurnOptions{{}, partOtherSelected, splitSelected} {
		for answer, runs := range map[string]bool{"不要 3 号，其他随便": false, "3 号不要": false, "3 号，不要": false, "@model2#3 不要改": false,
			"不是 3 号": false, "别动 3 号": false, "除了 3 号都要": false, "3 号现在多少面？": false, "@model2#3 长什么样": false,
			"3 号，不要超过 10000 面": true, "不要 1 号用 3 号": true, "不要 1 号，要 3 号": true, "3 号，1 号不要": true, "不要再弄错了，3 号": true, "3 号，不要金属感": true,
			"第 3 个部件不要": false, "要 3 号不要 1 号": true,
			"用 @model2#3 不要 1 号": true, "3 号颜色不要太深": true, "3 号的贴图不要换": false, "3 号换成不要反光的": true} {
			if ran, result := answerRuns(t, partCall(partWhole), "哪个部件？", answer, partN("3"), options); ran != runs {
				t.Errorf("%q: %s", answer, result.AgentContent)
			}
		}
	}
	// Written in the first message, too, and once they agree it runs.
	for text, runs := range map[string]bool{"@model2#3 现在多少面？": false, "@model2#3 不要换贴图": false, "给 @model2#3 换贴图": true} {
		h := splitHarness(t)
		h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected)
		if ran := len(h.gateway.frozen) == 1; ran != runs {
			t.Errorf("%q: ran %v", text, ran)
		}
		h = splitHarness(t)
		if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, partN("3"), "好的"), splitSelected); len(h.gateway.frozen) != 1 {
			t.Errorf("%q, agreed: %s", text, result.AgentContent)
		}
	}
	// "不要 @model2#1，用 #3" means part 3.
	h := splitHarness(t)
	if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory("不要 @model2#1，用 @model2#3", "", ""), chat.TurnOptions{}); len(h.gateway.frozen) != 1 {
		t.Errorf("the other part: %s", result.AgentContent)
	}
}

func TestAllPartsAreOneAnswer_1475(t *testing.T) {
	for _, options := range []chat.TurnOptions{{}, partOtherSelected} {
		for answer, runs := range map[string]bool{"都要": true, "全部": true, "每个部件都换": true, "all of them": true, "不要全部": false, "蓝色": false} {
			for _, part := range []string{"1", "2"} {
				if ran, result := answerRuns(t, partCall(partWhole), "哪个部件？", answer, partN(part), options); ran != runs {
					t.Errorf("%q, part %s: %s", answer, part, result.AgentContent)
				}
			}
		}
		// Asked about one part, "全部" is about the look; the whole model is not.
		for answer, runs := range map[string]bool{"好的，全部换成木纹": false, "不，整个模型都换": true} {
			if ran, result := answerRuns(t, partN("3"), "用 @model2#3 吗？", answer, partN("1"), options); ran != runs {
				t.Errorf("one asked, %q: %s", answer, result.AgentContent)
			}
		}
	}
}

// insist makes the same call again in a later round of the same reply.
func insist(h *processingHarness, tool, call string, history []chat.Message, options chat.TurnOptions) (first, again chat.ToolResult) {
	command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Tool: h.tool(tool), History: history, Options: options,
		Call: agents.ToolCall{ID: round0Of, Name: tool, Arguments: []byte(call)}}
	first, _ = h.execute(command)
	command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: tool, Arguments: []byte(call)}}
	command.Call.ID = round1Of
	again, _ = h.execute(command)
	return first, again
}

func TestInsistingOnAnotherPartAsksThePerson_1475(t *testing.T) {
	wrong := partN("1")
	history := partHistory("给 @model2#3 换贴图", "", "")
	for _, options := range []chat.TurnOptions{{}, splitSelected} {
		h := splitHarness(t)
		first, again := insist(h, "retexture_model", wrong, history, options)
		if !strings.Contains(first.Error, "原样再调用一次") || len(h.gateway.frozen) != 0 || h.content(again)["source_confirmation_required"] != true ||
			!strings.Contains(again.Error, "@model2#1") || !strings.Contains(again.Error, "@model2#3") {
			t.Fatalf("insisted: %s | %s", first.Error, again.AgentContent)
		}
		// Their yes to that question runs it, once.
		asked := chat.Message{Role: "assistant", Content: "确定改用第 1 个部件吗？", ToolCalls: []chat.ToolCall{
			{ID: round0Of, Name: "retexture_model", Arguments: []byte(wrong)}, {ID: round1Of, Name: "retexture_model", Arguments: []byte(wrong)}}}
		for answer, runs := range map[string]bool{"可以": true, "不": false} {
			h = splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", wrong,
				append(partHistory("给 @model2#3 换贴图", "", ""), asked, chat.Message{Role: "user", Content: answer}), options)
			if ran := len(h.gateway.frozen) == 1; ran != runs {
				t.Errorf("%q: %s", answer, result.AgentContent)
			}
		}
	}
	// A plan is stopped the same way; a free step still runs when repeated.
	plan := newAgentPlanHarness(t, "manual", true)
	plan.nothingSelected = true
	plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	command := plan.command(`{"source_task_id":"@model2#1","steps":[{"capability":"remesh","parameters":{"target_polycount":20000}}]}`)
	command.History, command.Call.ID = partHistory("给 @model2#3 减面", "", ""), round1Of
	command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: command.Call.Name, Arguments: command.Call.Arguments}}
	if result, _ := plan.execute(command); plan.content(result)["source_confirmation_required"] != true {
		t.Errorf("a plan: %s", result.AgentContent)
	}
	command.Call.Arguments = []byte(`{"source_task_id":"@model2#1","steps":[{"capability":"format-conversion","offering_id":"local/static-glb/to-gltf","parameters":{}}]}`)
	command.EarlierCalls[0].Arguments = command.Call.Arguments
	if result, _ := plan.execute(command); plan.content(result)["plan_id"] == nil {
		t.Errorf("a free plan: %s %s", result.Error, result.AgentContent)
	}
}

// #1467: a no is no yes, neither to the model proposed nor to the part.
func TestANoDoesNotRunWhatWasAsked_1467(t *testing.T) {
	model := func(answer string, options chat.TurnOptions, source string) (bool, chat.ToolResult) {
		h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
			return []generation.Task{savedGLBTask("model-1"), savedGLBTask("split-1")}
		})
		h.nothingSelected = true
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory("换贴图", partCall(partWhole), answer), options)
		return len(h.gateway.frozen) == 1, result
	}
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for answer, runs := range map[string]bool{"不": false, "不用了": false, "不换，还是原来那个": false, "No": false, "别用它": false,
			"好的": true, "不要红色，换成蓝色": true, "不错，就这个": true} {
			if ran, result := model(answer, options, partWhole); ran != runs {
				t.Errorf("%s, %q: %s", name, answer, result.AgentContent)
			}
		}
	}
	// The selected model runs after the no to the other one.
	if ran, result := model("不", partOtherSelected, `"source_task_id":"@model1"`); !ran {
		t.Errorf("the selected model: %s", result.AgentContent)
	}
	for _, options := range []chat.TurnOptions{{}, partOtherSelected, splitSelected} {
		for _, part := range []string{"3", "1"} {
			if ran, result := answerRuns(t, partN("3"), "用 @model2#3 吗？", "不", partN(part), options); ran {
				t.Errorf("part %s ran after a no: %s", part, result.AgentContent)
			}
		}
	}
	// A no to the service leaves the part agreed on.
	other := strings.Replace(partN("3"), "meshy/processing/retexture", "hyper3d/other", 1)
	if ran, result := answerRuns(t, other, "用 Hyper3D 吗？", "不", partN("3"), splitSelected); !ran {
		t.Errorf("another service: %s", result.AgentContent)
	}
}

// #1479: the question named the model; the refused call named what a free step
// of that reply made of it. The yes counts when the free step runs anew.
func TestAYesAfterAFreeStepIsAskedOnce_1479(t *testing.T) {
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
			tasks := []generation.Task{savedGLBTask("model-1"), savedGLBTask("split-1")}
			for _, id := range []string{"made-1", "made-2"} {
				made := savedGLBTask(id)
				made.Offering.Parameters = []generation.Parameter{{Name: "source_asset_id", Type: "asset", Semantic: schema.SemanticSourceAsset}}
				made.Input = []byte(`{"source_asset_id":"split-1-glb"}`)
				tasks = append(tasks, made)
			}
			return tasks
		})
		h.nothingSelected = true
		free := func(id, made string) chat.ToolCall {
			return chat.ToolCall{ID: id, Name: "process_model", TaskID: made, Arguments: []byte(`{"step":"format-conversion",` + partWhole + `}`)}
		}
		history := append(partHistory("转格式再换贴图", "", ""), chat.Message{Role: "assistant", Content: "要用这个模型吗？", ToolCalls: []chat.ToolCall{
			free(round0Of, "made-1"), {ID: round1Of, Name: "retexture_model", Arguments: []byte(partCall(`"source_task_id":"made-1"`))}}},
			chat.Message{Role: "user", Content: "好的"})
		turn := chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{free(round0Of, "made-2")}}
		if result, _ := h.runInReply("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"made-2"`), history, turn, options); result.NoSubmission {
			t.Errorf("%s: asked again: %s", name, result.AgentContent)
		}
	}
}

// #1475: "谷歌的 Nano Banana 3" is the Gemini connection, the Catalog's alias.
func TestAnAliasNamesTheProvider_1475(t *testing.T) {
	google, meshy := `,"model":"gemini-nano-banana-3"`, `,"model":"nano-banana-3"`
	for _, text := range []string{"用谷歌的 Nano Banana 3 画一把木剑", "用 谷歌 Nano Banana 3 画一把木剑", "draw a wooden sword with Google's Nano Banana 3", "不要 Meshy 的，用谷歌的 Nano Banana 3"} {
		fixture1471(t, text, meshy).wantCorrected(text, "model=gemini-nano-banana-3)")
		fixture1471(t, text, google).wantSubmitted(text)
	}
	for _, text := range []string{"用 Meshy 提供的谷歌 Nano Banana 3 画一把木剑", "不要谷歌的 Nano Banana 3，画一把木剑", "谷歌风格的木剑，用 Nano Banana 3"} {
		fixture1471(t, text, meshy).wantSubmitted(text)
	}
	old := fixture1471(t, "用谷歌的 Nano Banana 3 画一把木剑", meshy)
	old.schema.Processing.SellerAliases = nil
	old.wantSubmitted("a Catalog without aliases")
}

// #1476: a free step on a whole split model says it took the first part only.
func TestAFreeStepOnAWholeSplitModelSaysSo_1476(t *testing.T) {
	for source, noted := range map[string]bool{partWhole: true, partThree: false, `"source_task_id":"@model2#1"`: false, `"source_task_id":"@model1"`: false} {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "convert_model_format", `{"format":"gltf",`+source+`}`,
			partHistory("转格式", "", ""), chat.TurnOptions{})
		note, _ := h.content(result)["source_note"].(string)
		if result.NoSubmission || strings.Contains(note, "@model2#1") != noted || !noted && note != "" {
			t.Errorf("%s: %q %s", source, note, result.AgentContent)
		}
	}
	plan := newAgentPlanHarness(t, "manual", true)
	plan.nothingSelected = true
	plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	command := plan.command(`{` + partWhole + `,"steps":[{"capability":"format-conversion","offering_id":"local/static-glb/to-gltf","parameters":{}}]}`)
	command.History = partHistory("转格式", "", "")
	result, _ := plan.execute(command)
	if note, _ := plan.content(result)["source_note"].(string); !strings.Contains(note, "@model2#1") {
		t.Errorf("a plan: %s", result.AgentContent)
	}
}

func panelHarness(t *testing.T, split generation.Task, preferred string) (*processingHarness, chat.ToolCommand) {
	t.Helper()
	h, command := activeHarness(t)
	for index := range split.Assets {
		split.Assets[index].SHA256 = strings.Repeat("a", 64)
	}
	h.gateway.tasks[split.ID] = split
	resolver := resolve.Service{Store: h.gateway.repo, Schema: h.app.Chat.Harness, Tools: h.app.Chat.Tools, Catalog: h.gateway.product, Gateway: h.gateway}
	selection := command.Options.Harness.Selection
	selection.Sources = []harness.Source{{Kind: harness.SourceTaskAsset, SelectionMode: "agent", Parameter: "*"}}
	if _, err := resolver.Update(context.Background(), "owner-a", "session-a", selection.Revision, selection); err != nil {
		t.Fatal(err)
	}
	ctx := resolve.WithPreferredSources(context.Background(), []harness.Source{{TaskID: "split-1", AssetID: preferred}})
	snapshot, err := resolver.Snapshot(ctx, "owner-a", "session-a")
	if err != nil || snapshot.DefaultSource == nil {
		t.Fatalf("snapshot %+v %v", snapshot, err)
	}
	command.Options.Harness = &snapshot
	return h, command
}

// #1476: the 加工 panel with the source left to the Agent asks which part too.
func TestAPanelOperationOnASplitModelAsksForThePart_1476(t *testing.T) {
	source := func(part string) string {
		return `{"source":{"task_id":"split-1","asset_id":"split-1-model-` + part + `"},"parameters":{"prompt":"wood"}}`
	}
	const unnamed = `{"parameters":{"prompt":"wood"}}`
	single := splitTask("split-1", partsManifestJSON(t))
	single.Assets = append(single.Assets[:1:1], single.Assets[3])
	for name, test := range map[string]struct {
		text, answer, call, selected string
		task                         *generation.Task
		runs                         bool
	}{
		"the selected whole":          {text: "换贴图", call: unnamed},
		"the first file by itself":    {text: "换贴图", call: source("1")},
		"a yes":                       {text: "换贴图", answer: "好的", call: unnamed},
		"all, without a file":         {text: "换贴图", answer: "都要", call: unnamed},
		"all":                         {text: "换贴图", answer: "都要", call: source("1"), runs: true},
		"the look of all":             {text: "全部换成木纹", call: source("1")},
		"the answer names it":         {text: "换贴图", answer: "第 1 个", call: source("1"), runs: true},
		"the answer describes it":     {text: "换贴图", answer: "头那个", call: source("1"), runs: true},
		"the message names it":        {text: "给第 1 个部件换贴图", call: unnamed, runs: true},
		"another part than named":     {text: "换贴图", answer: "3 号", call: source("2")},
		"a declined part":             {text: "换贴图", answer: "不要 2 号", call: source("2")},
		"a later part":                {text: "给尾巴换贴图", call: source("3"), runs: true},
		"a later part selected":       {text: "换贴图", call: unnamed, selected: "split-1-model-3", runs: true},
		"one part is the whole model": {text: "换贴图", call: unnamed, task: &single, runs: true},
	} {
		task := splitTask("split-1", partsManifestJSON(t))
		if test.task != nil {
			task = *test.task
		}
		selected := test.selected
		if selected == "" {
			selected = "split-1-model-1"
		}
		h, command := panelHarness(t, task, selected)
		command.History = partHistory(test.text, "", "")
		if test.answer != "" {
			command.History = append(command.History, chat.Message{Role: "assistant", Content: "哪个部件？",
				ToolCalls: []chat.ToolCall{{ID: "earlier", Name: command.Call.Name, Arguments: []byte(unnamed)}}}, chat.Message{Role: "user", Content: test.answer})
		}
		command.Call.Arguments = []byte(test.call)
		result, err := h.executor.Execute(context.Background(), command, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if ran := len(h.gateway.frozen) == 1; ran != test.runs || !test.runs && !strings.Contains(result.Error, "#3 = split-1-model-3") {
			t.Errorf("%s: %+v", name, result)
		}
	}
}

// #1473: a merge takes the handles the conversation shows.
func TestAMergeTakesHandlesAndParts_1473(t *testing.T) {
	for sources, want := range map[string]string{
		`"@model1","@model2#3"`:                "model-1-glb,split-1-model-3",
		`"@model2"`:                            "split-1-model-1,split-1-model-2,split-1-model-3",
		`"@model1","@model2"`:                  "model-1-glb,split-1-model-1,split-1-model-2,split-1-model-3",
		`"model-1","split-1#2"`:                "model-1-glb,split-1-model-2",
		`"split-1-model-2","split-1-model-1"`:  "split-1-model-2,split-1-model-1",
		`"@model2#1","split-1-model-1"`:        "",
		`"@model1"`:                            "",
		`"@model1","@model9"`:                  "",
		`"@model1","@model2#8"`:                "",
		`"@model1","somebody-else-model-file"`: "",
	} {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "process_model", `{"step":"model-merge","source_assets":[`+sources+`]}`, partHistory("合并", "", ""), chat.TurnOptions{})
		if want == "" {
			if !result.NoSubmission || len(h.gateway.frozen) != 0 {
				t.Errorf("%s ran: %s", sources, result.AgentContent)
			}
			continue
		}
		if len(h.gateway.frozen) != 1 {
			t.Errorf("%s: %s %s", sources, result.Error, result.AgentContent)
			continue
		}
		var input struct {
			Sources []string `json:"source_assets"`
		}
		_ = json.Unmarshal(h.gateway.frozen[0].Input, &input)
		if got := strings.Join(input.Sources, ","); got != want {
			t.Errorf("%s merged %s", sources, got)
		}
	}
}

// #1473: the Agent reads why the model cannot be split, not the generic text.
func TestTheReasonAModelCannotBeSplitReachesTheAgent_1473(t *testing.T) {
	cause := &generation.Error{Code: generation.ErrUnsupportedModelInput, Detail: "rigged", UserFacing: true, DetailKey: "error.model_parts_rigged"}
	h, _ := refusalHarness(t, &generation.Error{Code: generation.ErrUnsupportedModelInput, Operation: "validate_provider_input", Detail: "diagnostic", Cause: cause})
	var err error
	if h.config.Texts, err = catalog.NewTextLocalizer(h.app); err != nil {
		t.Fatal(err)
	}
	if h.executor, err = generationtool.New(h.config); err != nil {
		t.Fatal(err)
	}
	result, _ := h.run("process_model", `{"step":"mesh-segmentation","source_task_id":"meshy71-1"}`)
	if !strings.Contains(result.Error, "骨骼或动画") || strings.Contains(result.Error, "上传格式") {
		t.Errorf("reason: %s", result.Error)
	}
}

// #1450: a step billed in credits without a declared price is stored as 0; the
// plan says its price is unknown, and only a free step is 0.
func TestAPlanSaysAPriceIsUnknown_1450(t *testing.T) {
	for _, unknown := range []bool{true, false} {
		h := newAgentPlanHarness(t, "manual", true)
		h.processingHarness.gateway.tasks["model-1"] = savedGLBTask("model-1")
		if unknown {
			h.processingHarness.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
				offering.CreditsMetered = offering.CreditsMetered || offering.ID == "local/static-glb/to-gltf"
				return offering
			}
		}
		result, _ := h.propose(`{"source_task_id":"model-1","steps":[{"capability":"format-conversion","offering_id":"local/static-glb/to-gltf","parameters":{}}]}`)
		content := h.content(result)
		step := content["steps"].([]any)[0].(map[string]any)
		for name, view := range map[string]map[string]any{"plan": content, "step": step} {
			credits, stated := view["estimated_credits"]
			if stated == unknown || view["price_unknown"] == true != unknown || stated && credits != float64(0) {
				t.Errorf("unknown=%v, %s: %v", unknown, name, view)
			}
		}
	}
}

// The paid revision of a free plan reads the answer the same way.
func TestAPaidRevisionReadsTheAnswerAboutThePart_1475(t *testing.T) {
	for answer, runs := range map[string]bool{"第 1 个部件": true, "第一个": true, "一号": true, "1 号，不要超过 10000 面": true, "不要 3 号，1 号": true,
		"1 号不要": false, "@model2#1 不要改成付费的": false, "不是 1 号": false, "别动 1 号": false, "@model2#1 现在多少面？": false} {
		h := newAgentPlanHarness(t, "manual", true)
		h.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
		_, plan := h.propose(`{"source_task_id":"split-1","source_asset_id":"split-1-model-1","steps":[{"capability":"format-conversion","parameters":{}}]}`)
		command := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) +
			`,"operation":"replace","step_index":0,"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{},"reason":"换一步"}`)
		command.History = append(partHistory("改用付费的重拓扑", "", ""), chat.Message{Role: "assistant", Content: "要加工哪个部件？",
			ToolCalls: []chat.ToolCall{{ID: "earlier", Name: command.Call.Name, Arguments: command.Call.Arguments}}}, chat.Message{Role: "user", Content: answer})
		result, err := h.executor.ReviseProcessingPlan(context.Background(), command)
		if err != nil {
			t.Fatal(err)
		}
		if changed := h.get(plan.ID).Version != plan.Version; changed != runs {
			t.Errorf("%q: changed %v: %s", answer, changed, result.Error)
		}
	}
}
