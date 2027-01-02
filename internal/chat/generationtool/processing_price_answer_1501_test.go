package generationtool_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// What people add to a yes behind a remark on the price is not asked about once
// more; a no, a price or another target still is.
func TestWhatIsAddedToAYesAboutThePrice_1501(t *testing.T) {
	t.Parallel()
	whole := partCall(`"source_task_id":"@model1"`)
	for _, test := range []struct {
		request, call string
		options       chat.TurnOptions
	}{
		{"给 3 号换贴图", partN("3"), splitSelected},
		{"给 @model1 换贴图", whole, chat.TurnOptions{}},
	} {
		for answer, runs := range map[string]bool{
			"没问题": true, "就这么做": true, "确认换贴图": true, "就换贴图吧": true, "价格可以": true, "可以开始": true, "安排吧": true, "试试看": true, "不差钱": true,
			"换吧，别绑骨": true, "换吧，绑骨不用": true, "换吧，其他的不用": true, "换吧，其他部件别动": true,
			"换吧，要多久？": true, "换吧，会失败吗？": true, "换吧，行吗？": true, "换吧，下次便宜点": true, "换吧，能便宜更好": true,
			"颜色深一点": true, "保留形状": true, "按图做": true, "做完跟我说一声": true, "好了叫我": true, "尽快": true, "下班前给我": true,

			"有问题": false, "不安排": false, "不是钱的问题": false, "不值": false, "价格不可以": false, "可以开始吗？": false, "先不换贴图": false, "确认不换贴图": false, "确认一下再换贴图": false,
			"换吧，贴图算了": false, "绑骨可以，贴图不要": false, "绑骨可以贴图不要": false, "换吧，换贴图算了": false, "换贴图不要绑骨，算了": false,
			"其他的换吧": false, "2 号换吧": false, "确认 2 号换贴图": false, "要多久？": false, "行吗？": false, "能便宜更好": false,
			"换吧，要多少？": false, "换吧，能便宜吗？": false, "换吧，便宜点": false, "换吧，能便宜点吗？": false, "下次便宜点": false, "便宜一点": false, "价格少一点": false,
			"做完跟我说价格": false, "换之前跟我说一声": false, "做之前给我看看": false, "谢谢": false, "先看看效果": false, "预算有限": false, "尽快，算了": false,
		} {
			h := splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", test.call, partHistory(test.request+"，多少钱？", test.call, "有点贵，"+answer), test.options)
			if ran := len(h.gateway.frozen) == 1; ran != runs {
				t.Errorf("%q, then %q: paid %v, want %v: %s", test.request, answer, ran, runs, result.Error)
			}
		}
	}
}

// A yes wanted for a later step, a step put off and a deadline in front leave the
// step that is called alone; the same words about that step hold it back.
func TestWordsAboutALaterStepOrADeadline_1501(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		step, text string
		runs       bool
	}{
		{"remesh", "给 @model1 减面，之后再绑骨，绑骨前跟我确认", true}, {"remesh", "给 @model1 减面，明天再换贴图", true}, {"remesh", "给 @model1 减面，不急着换贴图", true},
		{"remesh", "下班前跟我说一声，给 @model1 减面", true}, {"remesh", "给 @model1 减面，能便宜更好", true},
		{"rigging", "给 @model1 先绑骨再换贴图，绑骨前跟我确认", false}, {"remesh", "给 @model1 减面，能便宜吗？", false},
		{"remesh", "下班前跟我确认，给 @model1 减面", false}, {"remesh", "下班前跟我说一声，再给 @model1 减面", false}, {"remesh", "做之前跟我说一声，给 @model1 减面", false},
		{"remesh", "等我看效果，给 @model1 减面", false}, {"remesh", "等我看过，给 @model1 减面", false},
	} {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "process_model", `{"step":"`+test.step+`","offering_id":"meshy/processing/`+test.step+`","source_task_id":"@model1"}`, partHistory(test.text, "", ""), chat.TurnOptions{})
		if ran := len(h.gateway.frozen) == 1; ran != test.runs {
			t.Errorf("%s, %q: paid %v, want %v: %s", test.step, test.text, ran, test.runs, result.Error)
		}
	}
}
