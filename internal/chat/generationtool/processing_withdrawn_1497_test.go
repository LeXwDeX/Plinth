package generationtool_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

// What follows the request takes it back or sets a condition (#1497).
var heldBack = []string{
	"，先别", "，先别换", "，先别换贴图", "，别", "，还是别换了", "，等一下", "，稍等", "，等等，我再想想", "，算了", "，还是算了吧", "，不用了", "，先不要", "，不要了",
	"，等我确认", "，等我确认再换", "，先等我确认", "，先报价", "，你先报个价", "，先告诉我多少钱", "，开始前先问我", "，颜色深一点，先别", "，不要太亮，等我确认", "，先别，太贵了",
	"，先别，我确认了再换贴图", "，先报价，再换贴图", "。先别。", "（先别换）", "……算了", "先别", "等我确认", "之前先告诉我",
	", ask me first", ", but ask me first", ", hold on", ", not yet", ", wait", ", wait for my ok", ", never mind", ", quote first", ", tell me the price first", " but ask me first", " once I confirm",
}

// These only say how to do it, or are about something else.
var notHeldBack = []string{
	"", "，别太亮", "，不要太亮", "，不要金属感", "，先别动其他部件", "，先别改形状", "，先别太亮", "，金属感不用了", "，形状先别动", "，换成木纹、石头等等", "，要特别一点", "，颜色深一点",
	"，不用等我确认", "，不用先报价", "，木纹的，别的部件别动", ", not too shiny", ", no metal", ", don't wait", ", I can't wait to see it",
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
		for answer, runs := range map[string]bool{"好的": true, "可以，换吧": true, "好的，先报价": false, "等一下": false, "先别": false} {
			if ran, result := run(test.request+"，先别", test.call, test.call, answer, test.options); ran != runs {
				t.Errorf("%q, then %q: paid %v: %s", test.request, answer, ran, result.Error)
			}
		}
	}
	for text, runs := range map[string]bool{
		// The words before the request are about something the request replaces.
		"等一下，给 3 号换贴图": true, "算了，还是给 3 号换贴图吧": true, "给 2 号换贴图，算了，给 3 号换贴图": true, "给 2 号换贴图，算了，3 号": true,
		"先报价，再给 3 号换贴图": false, "等我确认，再给 3 号换贴图": false,
		// They are about another part.
		"给 3 号换贴图，2 号先别动": true, "给 3 号换贴图，先别动 2 号": true, "给 3 号换贴图，绑骨先别做": true, "给 3 号换贴图，3 号先别动": false,
	} {
		if ran, result := run(text, partN("3"), "", "", splitSelected); ran != runs {
			t.Errorf("%q: paid %v: %s", text, ran, result.Error)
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
	for _, text := range []string{"给 @model2#3 换贴图，先别", "给 @model2#3 换贴图，等我确认", "retexture @model2#3, ask me first"} {
		h := splitHarness(t)
		words := &h.config.Chat.Processing.PartAnswer
		words.WithdrawWords, words.ConditionWords, words.HoldLeads = nil, nil, nil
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
