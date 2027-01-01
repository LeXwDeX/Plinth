package generationtool_test

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

// The person names the part and asks for the step, with a no or a question
// about something else beside it: it runs without another question (#1487, #1490).
var partRequests = []string{
	// The no is about something else, without a comma.
	"不要动其他部件只换 @model2#3 的贴图", "不要改形状给 @model2#3 换贴图", "不要改形状给 3 号换贴图", "别动其他部件只换 3 号的贴图", "不要碰其它部件的形状，只换 3 号的贴图",
	"不要改变外形和比例给 @model2#3 换个贴图", "don't touch the other parts just retexture @model2#3", "不要动 1 号只换 3 号的贴图",
	// The no is about how the part looks.
	"@model2#3 不要金属感，换成木纹", "@model2#3 不要金属感，改成木纹", "3 号不要反光，重新贴图", "@model2#3 not shiny, make it wood", "part 3 no metal, make it wood",
	"@model2#3 不要这种金属感了，给它换个贴图",
	// The no is a verdict on the result.
	"@model2#3 不对，重新贴图", "3 号不对，换成木纹", "3 号太暗了，不行，重新换贴图", "@model2#3 太暗了，不行，重新换贴图", "3 号不行，太暗了，重新贴图", "3 号不对，重新贴图，不要太亮",
	"3 号不行，重新贴图，不要金属感", "3 号不对，重新贴图，颜色深一点", "3 号不对，重新贴图，不要动形状", "3 号不对，重新贴图，其他部件不要动", "@model2#3 is wrong, retexture it", "part 3 is too dark, wrong, retexture it",
	// A question about its state, then the request.
	"@model2#3 为什么是灰色的？给它换个贴图", "3 号现在多少面？给它换个贴图", "why is @model2#3 grey? retexture it",
	"3 号会不会太暗了，给它换贴图", "不要动整个模型只换 3 号的贴图", "但 3 号不对，重新贴图",
	"不要改形状和其他部件只换 3 号的贴图",
	"不要改形状给 3 号换贴图，颜色深一点", "不要改颜色把 3 号换成木纹", "3 号不对！重新贴图！", "部件3不对,重新贴图", "三号不对，帮我重新贴图", "PART 3 IS WRONG, RETEXTURE IT", "3 号太丑了，不行，重新贴图",
}

// None of these asks for the step on part 3 for certain: nothing is paid before
// the person has answered.
var noPartRequests = []string{
	"不要改 3 号的贴图", "不要给 3 号换贴图", "不要再给 3 号换贴图", "不要只换 3 号的贴图", "不要改用 3 号", "不要动其他部件和 3 号", "不要动其他部件，也不要动 3 号", "不要动其他部件也不要给 3 号换贴图",
	"不要为了改形状给 3 号换贴图", "不要改形状给 3 号", "不要换贴图给 3 号", "不用麻烦给 3 号换贴图", "don't retexture part 3", "don't just retexture part 3",
	"3 号不要", "3 号不要动，换成木纹", "3 号不要处理，换成木纹", "3 号不要上色，换成木纹", "3 号不要换颜色，换成木纹", "@model2#3 不要改成付费的", "3 号不要金属感，换成 2 号那种", "3 号不要金属感",
	"3 号不要金属感，给 2 号换贴图", "3 号不要金属感，给尾巴换成木纹", "3 号不要了，重新贴图",
	"3 号不对", "3 号不行", "3 号不对，是 2 号", "3 号不对，换成尾巴", "3 号不对，换 2 号", "3 号不对，给 2 号换贴图", "3 号不对，给尾巴换贴图", "3 号不对，应该是尾巴，换贴图", "3 号不对，其他的重新贴图",
	"3 号不行，不要换贴图", "3 号太暗了，不行", "3 号太暗了，不行，先不换贴图", "3 号不对，重新贴图，算了", "3 号不对，重新贴图，算了先这样", "3 号不对，重新贴图，还是不要了", "3 号不对，重新贴图，2 号的",
	"3 号不对，重新贴图会好吗？", "3 号不对，重新贴图？", "part 3 is wrong, make it the tail", "part 3 is wrong, use the tail", "3 号不对，重新做一个模型",
	"3 号为什么是灰色的？", "3 号为什么是灰色的？换贴图能解决吗？", "3 号为什么是灰色的？换贴图要多少钱？", "3 号为什么是灰色的？给尾巴换贴图", "2 号和 3 号哪个是头？给它换个贴图",
	"3 号是不是尾巴？给它换个贴图", "3 号是尾巴吗？给它换个贴图", "3 号为什么是灰色的？先别换贴图", "why is part 3 grey? would a new texture help?",
	// The words after the request hold it back, or say nothing known.
	"3 号不对，重新贴图太贵了", "3 号不对，换贴图也没用", "3 号不对，重新贴图之前先告诉我", "3 号不对，重新贴图，先报价", "3 号不对，重新贴图，等我确认", "3 号不要金属感，换成头部",
	"3 号不要金属感，换成另一个", "3 号留着木纹，换贴图", "3 号不对，重新贴图，形状不对", "不要改形状要是 3 号换贴图", "不要改形状用 3 号的贴图", "3 号太暗了，不对？重新贴图",
	// What the step would do, not a polite request for it.
	"给 3 号换贴图会变形吗？", "给 @model2#3 换贴图会不会变形", "给 3 号换贴图会影响其他部件吗？", "if I retexture part 3 will it deform?",
	"给 3 号换贴图会不会变形？给它换个贴图",
	// The no is to part 3 after all: what the others are not to become, how much of it, or picking it.
	"不要其他部件换成 3 号的贴图", "不要动其他部件改成 3 号那样", "不要改颜色换成 3 号那种", "不要动其他部件把它们换成 3 号的贴图", "不要整体换 3 号的贴图", "不要整个都换 3 号",
	"用 3 号不对，重新贴图", "换 3 号不对，重新贴图", "用 3 号，不对，重新贴图", "不要动 3 号现在多少面？给它换个贴图",
	// It goes on to what is joined.
	"不要改形状和换 3 号的贴图", "不要改形状或换 3 号的贴图", "不要动其他部件或给 3 号换贴图", "不要动其他部件和改过的 3 号",
	"不要改颜色再给 3 号换贴图", "不要改颜色然后给 3 号换贴图", "不要改形状就给 3 号换贴图", "不要动其他部件换 2 号和 3 号的贴图",
	// What follows a request after a no holds it back, or asks.
	"不要改形状给 3 号换贴图，先报价", "不要改形状给 3 号换贴图，等我确认", "不要改形状给 3 号换贴图之前问我", "不要改形状给 3 号换贴图？", "不要动其他部件只换 3 号，先别换",
	"不要动其他部件只换 3 号的话会怎样", "不要动其他部件给 3 号换贴图就算了", "不要动其他部件只看 3 号", "don't touch the others but retexture @model2#3 later",
	// The step was done, or the person does it.
	"3 号不对，你重新贴图了", "3 号不对，换成木纹了", "3 号不对，我再重新贴图", "3 号不行，我给它换贴图", "part 3 is wrong, just retextured it",
	// The choice of the part, the price or the haste is what is wrong.
	"我选的 3 号不对，重新贴图", "选了 3 号不对，重新贴图", "换贴图 3 号不行，重新贴图", "using part 3 is wrong, retexture it", "2 号和 3 号不对，重新贴图",
	"3 号太贵了，不行，重新贴图", "3 号不对，重新贴图，不要太贵", "3 号不对，重新贴图，不要这么急",
	"3 号为什么要换贴图？换贴图", "3 号换贴图多少钱？换贴图", "3 号和其他部件多少面？换贴图", "尾巴和 3 号多少面？换贴图",
}

func TestARequestBesideANoOrAQuestionRuns_1487(t *testing.T) {
	t.Parallel()
	run := func(text, call, refused, answer string, options chat.TurnOptions) (bool, string) {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", call, partHistory(text, refused, answer), options)
		return len(h.gateway.frozen) == 1, result.AgentContent
	}
	for _, text := range partRequests {
		if ran, content := run(text, partN("3"), "", "", splitSelected); !ran {
			t.Errorf("%q: asked: %s", text, content)
		}
		// A number alone does not say which model; the handle does.
		if ran, content := run(text, partN("3"), "", "", partOtherSelected); strings.Contains(text, "@model2") && !ran {
			t.Errorf("another selected, %q: asked: %s", text, content)
		}
		if ran, result := answerRuns(t, partCall(partWhole), "哪个部件？", text, partN("3"), chat.TurnOptions{}); !ran {
			t.Errorf("answered %q: asked again: %s", text, result.AgentContent)
		}
		// The words are about part 3 only.
		if ran, _ := run(text, partN("2"), "", "", splitSelected); ran {
			t.Errorf("%q: part 2 was paid for", text)
		}
	}
	for _, text := range noPartRequests {
		if ran, _ := run(text, partN("3"), "", "", splitSelected); ran {
			t.Errorf("%q: paid", text)
		}
		if ran, _ := answerRuns(t, partCall(partWhole), "哪个部件？", text, partN("3"), chat.TurnOptions{}); ran {
			t.Errorf("answered %q: paid", text)
		}
	}
	for _, text := range []string{"给 3 号换贴图会变形吗？", "3 号不要处理，换成木纹", "3 号不对，换成尾巴"} {
		if ran, content := run(text, partN("3"), partN("3"), "好的", splitSelected); !ran {
			t.Errorf("%q, agreed: %s", text, content)
		}
	}
	// A polite request is still one.
	for _, text := range []string{"能给 @model2#3 换贴图吗？", "可以给 3 号换成会发光的吗？", "could you retexture @model2#3?"} {
		if ran, content := run(text, partN("3"), "", "", splitSelected); !ran {
			t.Errorf("%q: asked: %s", text, content)
		}
	}
}

// A Catalog with the earlier words only asks as v1.10.4 did.
func TestACatalogWithoutTheRequestWordsAsks_1487(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"不要改形状给 @model2#3 换贴图", "@model2#3 不要金属感，换成木纹", "@model2#3 不对，重新贴图", "@model2#3 为什么是灰色的？给它换个贴图"} {
		h := splitHarness(t)
		h.config.Chat.Processing.PartAnswer.PartRequestWords = catalog.PartRequestWords{}
		var err error
		if h.executor, err = generationtool.New(h.config); err != nil {
			t.Fatal(err)
		}
		if h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected); len(h.gateway.frozen) != 0 {
			t.Errorf("%q: paid", text)
		}
	}
}

// The paid revision of a free plan reads the same words.
func TestAPaidRevisionReadsARequestBesideANo_1487(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{"不要动其他部件只换 @model2#1 的面数": true, "@model2#1 不对，重新减面": true, "@model2#1 不对": false, "不要动 @model2，减面": false, "不要换 @model2#1": false} {
		h := newAgentPlanHarness(t, "manual", true)
		h.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
		_, plan := h.propose(`{"source_task_id":"split-1","source_asset_id":"split-1-model-1","steps":[{"capability":"format-conversion","parameters":{}}]}`)
		command := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) +
			`,"operation":"replace","step_index":0,"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{},"reason":"换一步"}`)
		command.History = partHistory(text, "", "")
		result, err := h.executor.ReviseProcessingPlan(context.Background(), command)
		if err != nil {
			t.Fatal(err)
		}
		if changed := h.get(plan.ID).Version != plan.Version; changed != runs {
			t.Errorf("%q: changed %v: %s", text, changed, result.Error)
		}
	}
}
