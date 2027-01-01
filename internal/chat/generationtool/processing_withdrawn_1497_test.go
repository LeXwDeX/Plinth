package generationtool_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// What follows the request takes it back or sets a condition (#1497).
var heldBack = []string{
	"，先别", "，先别换", "，先别换贴图", "，别", "，还是别换了", "，等一下", "，稍等", "，等等，我再想想", "，算了", "，还是算了吧", "，不用了", "，先不要", "，不要了",
	"，等我确认", "，等我确认再换", "，先等我确认", "，先报价", "，你先报个价", "，先告诉我多少钱", "，开始前先问我", "，颜色深一点，先别", "，不要太亮，等我确认", "，先别，太贵了",
	"，先别，我确认了再换贴图", "，先报价，再换贴图", "。先别。", "（先别换）", "……算了", "先别", "等我确认", "之前先告诉我",
	// The step or the person comes before the word.
	"，换之前先问我", "，换贴图之前先报价", "，换贴图先别换", "，要不算了", "，要不还是算了", "，我先看看报价", "，让我先看看价格", "，暂时先别", "，现在先别", "，我再想想", "，价格先告诉我",
	"，停一下", "，别做", "，不要换", "，先别换材质", ", let me check the price first", ", cancel",
	// Only the price is asked.
	"，多少钱？", "，多少钱", "多少钱？", "，要多少积分？", "，这样多少钱", "，贵不贵？", "，会很贵吗？", "，换一次多少钱？", "，贴图前先报价", "，多少钱都行，但先等我确认",
	", how much is it?", ", how much will it cost", " how much?", ", what does it cost?",
	", ask me first", ", but ask me first", ", hold on", ", not yet", ", wait", ", wait for my ok", ", never mind", ", quote first", ", tell me the price first", " but ask me first", " once I confirm",
}

// These only say how to do it, or are about something else.
var notHeldBack = []string{
	"", "，别太亮", "，不要太亮", "，不要金属感", "，先别动其他部件", "，先别改形状", "，先别太亮", "，金属感不用了", "，形状先别动", "，换成木纹、石头等等", "，要特别一点", "，颜色深一点",
	"，不用等我确认", "，不用先报价", "，木纹的，别的部件别动", "，先别绑骨", "，别急着绑骨", "，暂时不要绑骨", "，绑骨前先问我", "，先别管其他部件", "，先不用管其他部件", "，先别做其他部件", ", not too shiny", ", no metal", ", don't wait", ", I can't wait to see it",
	"，多少钱都行", "多少钱都行", "，多少钱我都要", "，不管多少钱", "不管多少钱", "，别管多少钱", "，无论花多少钱都换", "，绑骨多少钱？", ", whatever it costs", ", no matter how much it costs",
	// The words are part of what it is to look like.
	"，换成取消按钮的样子", "，要暂停键图案", "，取消原来的花纹", "，画一块停车场的牌子", "，上面写着先别说话", "，别忘了加木纹", "，以后再加动画", "，先别加动画",
	", a knight holding a stop sign", ", waiting pose", ", stop sign style", ", wait sign on it",
}

func TestARequestTakenBackAsksFirst_1497(t *testing.T) {
	t.Parallel()
	run := func(text, call, refused, answer string, options chat.TurnOptions) (bool, chat.ToolResult) {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", call, partHistory(text, refused, answer), options)
		return len(h.gateway.frozen) == 1, result
	}
	whole := partCall(`"source_task_id":"@model1"`)
	for index, test := range []struct {
		request, call, source string
		options               chat.TurnOptions
	}{
		{"给 @model2#3 换贴图", partN("3"), "@model2#3", chat.TurnOptions{}},
		{"给 3 号换贴图", partN("3"), "@model2#3", splitSelected},
		{"别动其它部件，给 3 号换贴图", partN("3"), "@model2#3", splitSelected},
		{"don't touch the other parts just retexture part 3", partN("3"), "@model2#3", splitSelected},
		// No part is written.
		{"给 @model1 换贴图", whole, "@model1", chat.TurnOptions{}},
		{"给它换贴图", whole, "@model1", partOtherSelected},
		{"给它换贴图", `{"offering_id":"meshy/processing/retexture","prompt":"mossy"}`, "@model1", partOtherSelected},
		{"retexture @model1", whole, "@model1", chat.TurnOptions{}},
	} {
		// Every ending for one part and one whole model, a few for the others.
		every := 1
		if index != 0 && index != 4 {
			every = 9
		}
		for at, held := range heldBack {
			if at%every != 0 {
				continue
			}
			ran, result := run(test.request+held, test.call, "", "", test.options)
			if ran || !strings.Contains(result.Error, test.source) {
				t.Errorf("%q: paid %v: %s", test.request+held, ran, result.Error)
			}
		}
		for at, more := range notHeldBack {
			if at%every != 0 {
				continue
			}
			if ran, result := run(test.request+more, test.call, "", "", test.options); !ran {
				t.Errorf("%q: asked: %s", test.request+more, result.Error)
			}
		}
		// One answer goes on; one that holds it back again does not.
		for answer, runs := range map[string]bool{"好的": true, "可以，换吧": true, "多少钱都行": true, "好的，先报价": false, "多少钱？": false, "等一下": false, "先别": false} {
			if ran, result := run(test.request+"，先别", test.call, test.call, answer, test.options); ran != runs {
				t.Errorf("%q, then %q: paid %v: %s", test.request, answer, ran, result.Error)
			}
		}
	}
	for text, runs := range map[string]bool{
		// The words before the request are about something the request replaces.
		"等一下，给 3 号换贴图": true, "算了，还是给 3 号换贴图吧": true, "给 2 号换贴图，算了，给 3 号换贴图": true, "给 2 号换贴图，算了，3 号": true,
		"先报价，再给 3 号换贴图": false, "等我确认，再给 3 号换贴图": false,
		"给 3 号换成龙鳞贴图多少钱？": false, "多少钱都行，给 3 号换贴图": true, "给 3 号换贴图，2 号多少钱？": true, "给 3 号加动画换贴图，先别加动画": false,
		// They are about another part.
		"给 3 号换贴图，2 号先别动": true, "给 3 号换贴图，先别动 2 号": true, "给 3 号换贴图，绑骨先别做": true, "给 3 号换贴图，3 号先别动": false,
	} {
		if ran, result := run(text, partN("3"), "", "", splitSelected); ran != runs {
			t.Errorf("%q: paid %v: %s", text, ran, result.Error)
		}
	}
}

// The question about a whole model takes a no with a reason too; the words of a
// person who was asked nothing stay as they are.
func TestANoToTheQuestionAboutAWholeModelAsksAgain_1497(t *testing.T) {
	t.Parallel()
	whole := partCall(`"source_task_id":"@model1"`)
	for answer, runs := range map[string]bool{"先别，太贵了": false, "算了，我自己来": false, "不用了，谢谢": false, "不": false, "no thanks": false, "好的": true, "等一下，还是换贴图吧": true} {
		for _, options := range []chat.TurnOptions{{}, partOtherSelected} {
			if runs && answer != "好的" && len(options.Selection) == 0 {
				continue // With nothing selected a wait is a no to the question which model.
			}
			h := splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", whole, partHistory("给 @model1 换贴图，先报价", whole, answer), options)
			if ran := len(h.gateway.frozen) == 1; ran != runs {
				t.Errorf("%q: paid %v: %s", answer, ran, result.Error)
			}
		}
	}
	h := splitHarness(t)
	if result, _ := h.runWith("owner-a", "session-a", "retexture_model", whole, partHistory("算了，用 Meshy 给 @model1 换贴图", "", ""), partOtherSelected); len(h.gateway.frozen) != 1 {
		t.Errorf("not asked before: %s", result.Error)
	}
}

// Another model by its version is another target, and a picture is none when the
// clause asks for the step with it.
func TestVersionsAndPicturesBesideARequestTakenBack_1497(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{
		"给 @model1 换贴图，3D v2 先别动": true, "给 3D v1 换贴图，先别动 3D v2": true, "给 @model1 换贴图，3D v1 先别动": false,
		"用 @img3 给它换贴图先别": false, "给 @model1 换贴图，@img3 先别用": true, "给 @model1 换贴图，先别，用 @img3 给它换贴图": true,
	} {
		h := splitHarness(t)
		h.executor.SetModelVersions(func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
			return map[generation.TaskID]int{"model-1": 1, "split-1": 2}, nil
		})
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"@model1"`), partHistory(text, "", ""), partOtherSelected)
		if ran := len(h.gateway.frozen) == 1; ran != runs {
			t.Errorf("%q: paid %v: %s", text, ran, result.Error)
		}
	}
}

// A turn on the canvas picture and a panel operation with its own source ask too.
func TestTheOtherEntriesAskWhenARequestIsTakenBack_1497(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{"给 @model1 换贴图": true, "给 @model1 换贴图，先报价": false} {
		h := splitHarness(t)
		options := chat.TurnOptions{InputSource: h.app.Chat.Context.CanvasInputSource}
		if h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"@model1"`), partHistory(text, "", ""), options); (len(h.gateway.frozen) == 1) != runs {
			t.Errorf("canvas, %q: paid %v", text, !runs)
		}
		h, command := activeHarness(t)
		command.History = partHistory(text, "", "")
		if _, err := h.executor.Execute(context.Background(), command, nil); err != nil || (len(h.gateway.frozen) == 1) != runs {
			t.Errorf("panel, %q: paid %v: %v", text, !runs, err)
		}
	}
}

// A no with a reason to the question counts there too, and a yes goes on.
func TestTheOtherEntriesTakeANoWithAReason_1497(t *testing.T) {
	t.Parallel()
	whole := partCall(`"source_task_id":"@model1"`)
	for answer, runs := range map[string]bool{"好的": true, "先别，太贵了": false, "不用了，谢谢": false} {
		history := partHistory("给 @model1 换贴图，多少钱？", whole, answer)
		h := splitHarness(t)
		options := chat.TurnOptions{InputSource: h.app.Chat.Context.CanvasInputSource}
		if h.runWith("owner-a", "session-a", "retexture_model", whole, history, options); (len(h.gateway.frozen) == 1) != runs {
			t.Errorf("canvas, %q: paid %v", answer, !runs)
		}
		h, command := activeHarness(t)
		command.History = history
		if _, err := h.executor.Execute(context.Background(), command, nil); err != nil || (len(h.gateway.frozen) == 1) != runs {
			t.Errorf("panel, %q: paid %v: %v", answer, !runs, err)
		}
		planned := newAgentPlanHarness(t, "auto", true)
		command = planned.command(`{"source_task_id":"model-1","steps":[{"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{}}]}`)
		command.History = partHistory("给 @model1 减面，多少钱？", string(command.Call.Arguments), answer)
		command.History[2].ToolCalls[0].Name = command.Call.Name
		result, err := planned.executor.Execute(context.Background(), command, nil)
		if err != nil || (result.Error == "") != runs {
			t.Errorf("plan, %q: %s %v", answer, result.AgentContent, err)
		}
	}
}

// A long run of one step word is read in a moment, not in minutes.
func TestALongRunOfAStepWordIsReadQuickly_1497(t *testing.T) {
	// Not parallel: it measures time.
	h := splitHarness(t)
	start := time.Now()
	h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"@model1"`), partHistory("给 @model1 换贴图"+strings.Repeat("换", 4000), "", ""), partOtherSelected)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %s", took)
	}
}

// A later step runs on the result before it: its retry needs no source model.
func TestARetryGoesOnWhenTheSourceWasDeleted_1497(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", true)
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	h.tick()
	h.tick()
	failed := h.gateway.tasks[h.get(plan.ID).Steps[1].TaskID]
	failed.State, failed.Failure = generation.TaskFailed, &generation.Failure{Class: generation.FailureInternal}
	h.gateway.tasks[failed.ID] = failed
	h.tick()
	h.tick()
	stopped := h.get(plan.ID)
	delete(h.gateway.tasks, "model-1")
	command := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(stopped.Version) + `,"operation":"retry","step_index":1,"reason":"重试"}`)
	command.History = partHistory("再试一次", "", "")
	result, err := h.executor.ReviseProcessingPlan(context.Background(), command)
	if err != nil || h.get(plan.ID).Version == stopped.Version {
		t.Errorf("%s: %s %v", stopped.State, result.AgentContent, err)
	}
}

// Dropping a step is what a skip does; the rest of the message still counts.
func TestASkipIsNoStepTakenBack_1497(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{"绑骨不做了，继续": true, "绑骨算了，先别继续": false, "算了": false} {
		h := newAgentPlanHarness(t, "manual", false)
		_, plan := h.propose(agentPlanArguments)
		stored := h.get(plan.ID)
		stored.State = processing.Paused
		if err := h.processingHarness.gateway.repo.SaveProcessingPlan(context.Background(), stored); err != nil {
			t.Fatal(err)
		}
		version := h.get(plan.ID).Version
		command := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(version) + `,"operation":"skip","step_index":2,"reason":"不做了"}`)
		command.History = partHistory(text, "", "")
		result, err := h.executor.ReviseProcessingPlan(context.Background(), command)
		if err != nil {
			t.Fatal(err)
		}
		if changed := h.get(plan.ID).Version != version; changed != runs {
			t.Errorf("%q: skipped %v: %s", text, changed, result.Error)
		}
		if command.History[1].Content != text {
			t.Errorf("%q: the history changed", text)
		}
	}
}

// Plans and their paid revisions read the same words.
func TestAPlanTakenBackAsksFirst_1497(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{"给 @model1 减面": true, "给 @model1 减面，不要太亮": true, "给 @model1 减面，先别": false, "remesh @model1, ask me first": false} {
		h := newAgentPlanHarness(t, "auto", true)
		command := h.command(`{"source_task_id":"model-1","steps":[{"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{}}]}`)
		command.History = partHistory(text, "", "")
		result, err := h.executor.Execute(context.Background(), command, nil)
		if err != nil {
			t.Fatal(err)
		}
		if runs != (result.Error == "") {
			t.Errorf("%q: %s", text, result.AgentContent)
		}
		h = newAgentPlanHarness(t, "manual", true)
		_, plan := h.propose(`{"source_task_id":"model-1","steps":[{"capability":"format-conversion","parameters":{}}]}`)
		revise := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) +
			`,"operation":"replace","step_index":0,"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{},"reason":"换一步"}`)
		revise.History = partHistory(text, "", "")
		revised, err := h.executor.ReviseProcessingPlan(context.Background(), revise)
		if err != nil {
			t.Fatal(err)
		}
		if changed := h.get(plan.ID).Version != plan.Version; changed != runs {
			t.Errorf("%q: revised %v: %s", text, changed, revised.Error)
		}
	}
}

// A Catalog without the words goes on as v1.10.4 did.
func TestACatalogWithoutTheWithdrawWordsRuns_1497(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"给 @model2#3 换贴图，先别", "给 @model2#3 换贴图，等我确认", "给 @model2#3 换贴图，多少钱？", "retexture @model2#3, ask me first"} {
		h := splitHarness(t)
		words := &h.config.Chat.Processing.PartAnswer
		words.WithdrawWords, words.ConditionWords, words.HoldLeads, words.WaiveWords = nil, nil, nil, nil
		words.RefusalWords = slices.DeleteFunc(slices.Clone(words.RefusalWords), func(word string) bool { return word == "先别" })
		var err error
		if h.executor, err = generationtool.New(h.config); err != nil {
			t.Fatal(err)
		}
		if h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected); len(h.gateway.frozen) != 1 {
			t.Errorf("%q: asked", text)
		}
	}
}

// So does an operation of the 加工 panel that leaves its source to the Agent.
func TestAPanelOperationTakenBackAsksFirst_1497(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{"给尾巴换贴图": true, "给尾巴换贴图，先别": false, "给 3 号换贴图，等我确认": false} {
		h, command := panelHarness(t, splitTask("split-1", partsManifestJSON(t)), "split-1-model-1")
		command.History = partHistory(text, "", "")
		command.Call.Arguments = []byte(`{"source":{"task_id":"split-1","asset_id":"split-1-model-3"},"parameters":{"prompt":"wood"}}`)
		result, err := h.executor.Execute(context.Background(), command, nil)
		if err != nil {
			t.Fatal(err)
		}
		if ran := len(h.gateway.frozen) == 1; ran != runs {
			t.Errorf("%q: paid %v: %s", text, ran, result.Error)
		}
	}
}
