package generationtool_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

// More ways to ask the price, to want a say first and to take a request back
// (#1501), written after the request.
var heldBack1501 = []string{
	// The price.
	"，价格？", "，费用？", "，几个积分？", "，扣多少积分", "，要扣钱吗", "，先问价格", "，想知道多少钱", ", cost?", ", price?",
	"，价格呢？", "，费用呢", "，多少积分？", "，要多少点数", "，需要几个积分？", "，几积分？", "，扣费吗？", "，会扣钱吗？", "，先问问价格", "，先问一下价格", "，先问多少钱", "，我想知道价格", "，想知道要多少钱", "，先了解一下价格",
	", price first", ", the cost?", ", what's it cost?", ", how much does it cost?", "？价格？", "，价钱？", "，成本多少？", "，怎么收钱？",
	"，先算一下价格", "，先看下费用", "，这个要几积分", "，积分够吗？", "，余额够吗", ", what would that cost?", ", before that tell me the price",
	// A say first.
	"，得我同意才行", "，必须我确认", "，要先经过我", "，我批准了再做", "，等我点头再做", "，等通知", "，先出个方案",
	"，确认后再做", "，没我同意别做", "，做之前跟我说一声", ", confirm with me first", ", after my approval",
	"，我确认后再做", "，确认了再做", "，确认后再换", "，同意后再做", "，没我确认别换", "，没有我同意不要做", "，没经我同意别做", "，未经我同意不要做", "，换之前跟我说一声", "，做之前告诉我一声", "，先跟我说一声", "，先跟我确认", "，先和我确认一下", "，先让我确认", "，先给我看看再做",
	", check with me first", ", not without my approval", ", confirm first",
	// Taken back.
	"，我考虑下", "，让我想想", "，明天再做", "，别提交", "，别付费", ", maybe later", ", don't submit", "、先别", "，我还没想好",
	"，考虑下", "，我再考虑考虑", "，我考虑考虑", "，我想想", "，我想想再说", "，容我想想", "，让我考虑一下", "，明天再换", "，明天再说", "，过会再做", "，等会再做", "，晚点做", "，改天再做", "，以后再说", "，回头再说", "，先不提交", "，不要提交", "，先别付费", "，别扣费", "，不要扣费", "，别花钱", "，别运行", "，别执行", "，还没想好", "，没想好", "，我还没决定", "，还没决定", "，我还在考虑", "，还是下次吧", "，下次吧",
	", don't pay", ", don't run it", ", let me think", ", let me think about it", ", I'll think about it", ", not sure yet", ", later", ", tomorrow", ", not today", ", another time",
	"，先缓缓", "，别动手", "，我后悔了", "，不想换了", "，不需要了", "，没必要了", "，再说吧", "，还是不换了", ", on second thought no", ", hold it",
	// Traditional Chinese.
	"，先別", "，多少錢", "，多少錢？", "，價格？", "，費用？", "，等我確認", "，先報價", "，不用了，謝謝", "，還是算了", "，我考慮下", "，讓我想想", "，別換", "，等一下，我再想想", "，先別換貼圖",
	"，總共多少錢", "，大約多少錢", "，怎麼收費？", "，什麼價", "，沒經我同意別做", "，未經我同意不要做", "，別執行", "，別運行", "，慢著", "，現在先別",
	// Looking later is no request to go on.
	"，以后再看", "，回头再看", "，下次再看", "，晚点再看效果", "，改天看", "，等我看",
	"，没必要", "，没我允许别做", "，算了没事", "，不用了没事", "，先别没事", "，先确认用木纹", "，我确认后用金色", "，再想想用木纹", "，我允许后再做", "，先经过我同意", "，30 积分？", "，预算 500 够吗",
	// Wherever "等我" opens a clause, as in v1.10.5.
	"，等我回来看", "，等我回来再看", "，等我晚上看", "，等我看效果", "，等我晚上回来看效果",
	// Found in review.
	"，不用换了", "，不搞了", "，不要扣积分", "，不想花钱", "，当我没说", "，撤回", "，先搁着", "，待会再做", "，一会再说", "，过两天再说", "，下周再做", "，晚上再做", "，我再看看", "，不用換了",
	"，免费吗？", "，收费不？", "，给个价", "，先说下价格", "，先看看要多少钱", "，这要多少积分啊", "，要幾點積分？", "，做之前问我", "，我同意了你再换", "，我说可以再做", "，经我确认后再换", "，确认一下价格再做",
	", hang on", ", let's hold off", ", let me sleep on it", ", I'm still deciding", ", don't spend credits", ", actually no", ", is it free?", ", ask before you start", ", only after I approve", ", let me check first",
}

// These say how to do it, or that the price or the time does not matter.
var notHeldBack1501 = []string{
	"，先别用金色", "，先别加花纹", "，多少积分都没事",
	"，先别用红色", "，先不用金属感", "，多少积分都行", "，花多少都没事", "，价格无所谓", "，费用不是问题", "，不用管价格", "，不考虑价格", "，多少钱都没问题", "，我明天看", "，明天要用", "，明天给客户看",
	"，不用跟我确认", "，不用问我", "，不用跟我说", "，我同意", "，我确认", "，已经确认了", "，同意付费", "，可以扣费", "，直接提交", "，确认提交", "，确认换", "，价格我知道", "，做完告诉我", "，做好了跟我说一声", "，换完告诉我一声", "，做完提醒我",
	"，我确认过了", "，我已经同意了", "，我同意付费", "，不急着要", "，没必要太亮", "，不需要金属感", "，看一下效果",
	"，想想办法做旧", "，和我说的一样", "，跟我确认过的那版一样", "，后面明天再加动画", "，明天再做绑骨", "，预算够", "，别太贵", "，用便宜的", "，能不能亮一点", "，还要木纹", "，红色、蓝色、绿色",
	"，加价格标签的图案", "，做成价格牌的样子", "，上面写着“价格”", "，像积分卡一样", "，做旧一点", "，画一个提交按钮",
	", with a price tag on it", ", like a price tag", ", no need to confirm", ", cost doesn't matter", ", price is no object", ", don't worry about the price", ", I approve", ", tell me when it's done", ", a sign that says later", ", I need it tomorrow",
	"，別太亮", "，不要金屬感", "，多少錢都行", "，先別用黃色", "，先別發光",
	"，没必要保留原来的花纹", "，没必要做得很精细", "，没必要那么精细",
	"，我允许扣费", "，我允许你换", "，经过我同意了", "，预算 500", "，预算 100 积分", "，不管换贴图价格",
	"后告诉我一声", "后再告诉我一声", "，换贴图后再告诉我一声", "后跟我说一声", "，换贴图后让我确认",
	"，给个价格标签的图案", "，待会再绑骨", "，晚上再加动画", "，这颜色亮一点", "，先看看木纹效果", "，经我确认过的木纹", "，和之前问我的一样", "，以后都用木纹", ", actually no scratches", ", hang a sign on it",
}

func TestMoreWordsThatHoldARequestBack_1501(t *testing.T) {
	t.Parallel()
	whole := partCall(`"source_task_id":"@model1"`)
	for _, test := range []struct {
		request, call string
		options       chat.TurnOptions
	}{
		{"给 3 号换贴图", partN("3"), splitSelected},
		{"给 @model1 换贴图", whole, chat.TurnOptions{}},
	} {
		run := func(text string) (bool, string) {
			h := splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", test.call, partHistory(text, "", ""), test.options)
			return len(h.gateway.frozen) == 1, result.Error
		}
		for _, held := range heldBack1501 {
			if ran, _ := run(test.request + held); ran {
				t.Errorf("PAID %q", test.request+held)
			}
		}
		for _, more := range notHeldBack1501 {
			if ran, asked := run(test.request + more); !ran {
				t.Errorf("ASKED %q: %s", test.request+more, asked)
			}
		}
	}
}

// A yes wanted between two steps holds the second one back; word of the result
// wanted behind a step does not.
func TestAYesWantedBetweenTwoSteps_1501(t *testing.T) {
	t.Parallel()
	run := func(text string) bool {
		h := splitHarness(t)
		h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"@model1"`), partHistory(text, "", ""), chat.TurnOptions{})
		return len(h.gateway.frozen) == 1
	}
	for _, step := range []string{"减面", "绑骨", "减面，减面"} {
		for _, behind := range []string{"后", "后再"} {
			for _, tell := range []string{"跟我确认", "和我确认", "让我确认", "给我确认"} {
				for _, then := range []string{"后再换贴图", "后，再换贴图", "之后再换贴图", "了再换贴图", "一下再换贴图"} {
					if text := "给 @model1 " + step + behind + tell + then; run(text) {
						t.Errorf("PAID %q", text)
					}
				}
			}
		}
	}
	for _, text := range []string{"给 @model1 先减面，等我看效果，再换贴图", "给 @model1 减面后等我回来看，再换贴图", "给 @model1 减面再换贴图，减面后等我看效果", "给 @model1 换贴图前等我看效果",
		"给 @model1 换贴图，换之前等我回来看", "给 @model1 换贴图，等我回来看，再换", "给 @model1 换贴图，做之前跟我确认", "给 @model1 换贴图，换之前让我确认", "给 @model1 换贴图，跟我确认了再换",
		"给 @model1 减面，等我看效果，再换贴图", "等我回来看，再给 @model1 换贴图", "给 @model1 换贴图，我想知道换贴图价格", "给 @model1 换贴图，不知道换贴图价格", "给 @model1 换贴图，预算 3 个积分？", "给 @model1 换贴图，不用绑骨，换之前跟我确认",
		"给 @model1 减面，换贴图前跟我确认", "给 @model1 减面，绑骨之前跟我确认，再换贴图", "给 @model1 换贴图，按之前的要求换之前跟我确认", "给 @model1 换贴图，换之前一定要先跟我确认", "给 @model1 换贴图，提前跟我说",
		"给 @model1 换贴图，我得先知道换贴图价格", "给 @model1 换贴图，先让我知道换贴图价格，再换", "给 @model1 换贴图，希望知道换贴图价格", "给 @model1 换贴图，你知道换贴图价格吗",
		"给 @model1 换贴图，但要减面后等我看效果，再换", "给 @model1 换贴图，但要减面后等我看效果，再换贴图", "给 @model1 换贴图，明天前先跟我确认再换", "给 @model1 换贴图，明天前跟我确认再换", "给 @model1 换贴图，下班前跟我确认后再换", "给 @model1 换贴图，下班前跟我确认，再换", "给 @model1 换贴图，今晚之前先跟我确认", "给 @model1 换贴图，按之前的要求先跟我确认", "给 @model1 换贴图，按之前的流程先跟我确认再换", "给 @model1 换贴图，像之前那样先跟我确认再换", "给 @model1 换贴图，换之前做完预览给我确认", "给 @model1 换贴图，换之前弄好方案给我确认", "给 @model1 换贴图，换之前先减完面跟我确认", "给 @model1 换贴图，减面前跟我确认，再换贴图", "给 @model1 换贴图，绑骨前跟我确认，再换贴图", "给 @model1 换贴图，减面后等我看效果，再换贴图", "给 @model1 先减面再换贴图，减面前跟我确认", "给 @model1 换贴图，每个部件分别跟我确认了再换", "给 @model1 换贴图，分别提前跟我说",
		"给 @model1 换贴图，动手必须等我回来看", "给 @model1 换贴图，动手等我回来看", "给 @model1 换贴图，必须等我看效果", "给 @model1 换贴图，先等我回来看", "给 @model1 换贴图，开始要等我回来看", "给 @model1 换贴图，付费等我回来看", "给 @model1 换贴图，得等我回来看", "给 @model1 减面，做完等我看效果，再换贴图", "给 @model1 减面，做完等我看效果，然后换贴图", "给 @model1 减面，做完等我看效果，继续贴图",
		"给 @model1 换贴图的时候等我回来看", "给 @model1 减面，做完等我看效果，再给 @model1 换贴图", "给 @model1 换贴图，做之前跟我确认，再给 @model2 换贴图", "给 @model1 换贴图，不急，明天再换", "给 @model1 减面，做完等我看效果，把贴图换成木纹", "给 @model1 先减面，下班前跟我确认，换成木纹", "给 @model1 减面，做完等我看效果，加贴图", "给 @model1 减面，做完等我看效果，再换成木纹", "给 @model1 换贴图，下班前跟我确认，接着换贴图", "给 @model1 换贴图，然后等我看效果", "给 @model1 换贴图吧等我回来看", "给 @model1 换贴图，等我回来看", "给 @model1 换贴图不用，等我回来看", "给 @model1 换贴图，别动，等我回来看", "给 @model1 换贴图，不用急着做，等我回来看",
		"给 @model1 换贴图，换的时候等我回来看", "给 @model1 换贴图，做的时候等我回来看", "给 @model1 换贴图，换贴图的时候等我回来看", "给 @model1 换贴图，启动等我回来看", "给 @model1 换贴图，正式做等我回来看", "给 @model1 换贴图，还是等我回来看", "给 @model1 换贴图，请等我回来看", "给 @model1 换贴图，直接等我回来看"} {
		if run(text) {
			t.Errorf("PAID %q", text)
		}
	}
	for _, text := range []string{"给 @model1 换贴图，绑骨之前跟我确认", "给 @model1 换贴图，绑骨前等我看效果", "给 @model1 换贴图，按之前的要求做完后跟我确认一下", "给 @model1 换贴图，下班前跟我说一声", "给 @model1 换贴图，今晚之前做完跟我说", "给 @model1 换贴图，明天前做完跟我说一声",
		"给 @model1 换贴图，做之前别跟我确认了", "给 @model1 换贴图，不用每次做之前跟我确认", "给 @model1 换贴图，不用换之前跟我确认", "给 @model1 换贴图，别每次之前都跟我确认", "给 @model1 换贴图，你之前跟我说可以用木纹", "给 @model1 换贴图，按照之前和我说好的来", "给 @model1 换贴图，不用等我回来看", "给 @model1 换贴图，下班前跟我说一声，再给 @model2 换贴图", "给 @model1 换贴图，不急", "给 @model1 换贴图，不急，慢慢来", "给 @model1 换贴图，睡觉前跟我说一声", "给 @model1 换贴图，下班前跟我说一声，贴图用蓝色", "给 @model1 换贴图，下班前跟我说一声，颜色换成蓝色", "给 @model1 换贴图，不必等我看效果", "给 @model1 换贴图，别等我回来看", "给 @model1 换贴图，结果等我回来看", "给 @model1 换贴图，做完就等我回来看", "给 @model1 换贴图，换好了等我回来看",
		"给 @model1 换贴图，做完等我看结果，谢谢", "给 @model1 换贴图，做完后等我看效果，颜色用蓝色",
		"给 @model1 换贴图，不用事前跟我确认", "给 @model1 换贴图，换之前不用跟我确认", "给 @model1 换贴图，不需要提前跟我说", "给 @model1 换贴图，我已经知道换贴图价格", "给 @model1 换贴图，预算 3 个积分", "给 @model1 换贴图，预算 3 积分",
		"给 @model1 换贴图，做完等我看效果", "给 @model1 换贴图，像之前和我说的那样", "给 @model1 换贴图，跟之前跟我确认过的一样", "给 @model1 换贴图后跟我确认一下", "给 @model1 换贴图后再跟我确认一下", "给 @model1 换贴图后告诉我一声", "给 @model1 减面后换贴图", "给 @model1 减面后再换贴图，换贴图后跟我说一声"} {
		if !run(text) {
			t.Errorf("ASKED %q", text)
		}
	}
}

// A price waived for one part, with the step asked for on another, picks that one.
func TestAWaivedPricePicksNoPart_1501(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{
		"3 号多少钱都行，2 号换贴图": false, "3 号多少钱都行，换贴图": true, "3 号多少钱都行，2 号先别换贴图": true, "3 号多少钱都行，2 号也换贴图": true, "给 3 号换贴图，多少钱都行": true, "3 号多少钱都行，换贴图，2 号先别动": true,
	} {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected)
		if ran := len(h.gateway.frozen) == 1; ran != runs {
			t.Errorf("%q: paid %v: %s", text, ran, result.Error)
		}
	}
}

// A "、" between two parts ends no clause: what follows is about both.
func TestAListOfPartsIsHeldBackTogether_1501(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"给 3 号、1 号换贴图先别", "给部件 3、部件 1 换贴图先别", "给 @model2#3、@model2#1 换贴图先别", "给 2 号、3 号、1 号换贴图先别", "给 3 号换贴图、先别"} {
		h := splitHarness(t)
		if h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected); len(h.gateway.frozen) != 0 {
			t.Errorf("PAID %q", text)
		}
	}
}

// What answers the question about a request held back: a word about the price or
// the time is a no, a yes goes on.
func TestAnswersToTheQuestionAboutAHeldRequest_1501(t *testing.T) {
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
			"太贵了": false, "能便宜点吗": false, "下次吧": false, "too expensive": false, "有点贵": false, "贵了": false, "太贵了，算了": false, "能不能便宜一点？": false, "便宜点行吗": false, "不划算": false,
			"明天再说": false, "我考虑下": false, "我再想想": false, "价格？": false, "多少积分？": false, "maybe later": false, "that's too much": false, "还没想好": false, "太貴了": false,
			"好的": true, "可以": true, "不贵，换吧": true, "不贵": true, "贵也换": true, "贵点没关系，换吧": true, "确认": true, "同意": true, "继续": true, "ok": true, "多少积分都没事": true, "便宜，换吧": true,
			"有点贵，换吧": true, "有点贵，不过可以": true, "太贵了，但还是换贴图吧": true, "太贵了，可以便宜吗？": false, "太贵了，换个便宜的": false, "有点贵，可以，算了": false,
			"有点贵，换贴图吧，绑骨多少钱？": true, "有点贵，换吧，2 号多少钱？": true, "有点贵，换吧，@model2 多少钱？": false, "有点贵，2 号多少钱？": false, "有点贵，换吧，多少钱？": false, "有点贵，换吧，不急": true, "有点贵，不急": false, "有点贵，换吧，先不急": false, "有点贵，换吧，不急，明天再换": false, "有点贵，绑骨多少钱？": false, "有点贵，但我同意付费": true, "有点贵，直接做": true, "有点贵，先做吧": true, "有点贵，开始吧": true, "有点贵，来吧": true, "有点贵，能接受": true, "有点贵，可以接受": true, "有点贵，确定": true, "有点贵，要做": true, "有点贵，继续做": true, "有点贵，用金色": true, "有点贵，试试吧": true, "有点贵，做完告诉我": true, "有点贵，别用金色，便宜点": false, "有点贵，换便宜的": false, "有点贵，不能接受": false, "有点贵，不确定": false, "有点贵，不值得": false, "有点贵，试试别的": false, "有点贵，直接换别的": false, "有点贵，用金色，先别": false, "有点贵，做完告诉我价格": false, "有点贵，我付费": true, "有点贵，付费吧": true, "有点贵，那我付费": true, "有点贵，我付费？": false, "有点贵，谁付费": false, "有点贵，我先不付费": false, "有点贵，别用金色": true, "有点贵，不要金属感": true, "有点贵，别换": false, "有点贵，别用": false, "有点贵，别用金色，算了": false, "有点贵，可以扣费": true, "有点贵，可以不扣费吗": false, "有点贵，我不同意付费": false, "有点贵，扣费": false, "有点贵，换贴图吧，换的时候等我回来看": false, "有点贵，换贴图吧，绑骨和换贴图多少钱？": false, "有点贵，换贴图吧，换贴图多少钱？": false, "不要换这么贵的贴图，绑骨吧": false, "太贵了，绑骨吧": false, "太贵了，那就绑骨吧": false, "超预算了，换吧": true, "too much, go ahead": true, "超预算了，绑骨吧": false, "有点贵，换吧，再绑骨": true,
			"好贵": false, "这么贵？": false, "超预算了": false, "以后吧": false, "不考虑了": false, "不用换了": false, "好贵，换吧": true, "不用换贵的，换吧，做之前跟我确认": false, "别换贵的，换吧，跟我确认了再换": false, "好的，先减面，等我看效果，再换贴图": false, "好的，等我回来看": false, "好的，别动，等我回来看": false, "pricey, but go ahead": true,
			"太贵了，好吧，那就不换": false, "太贵了，好吧，不做这个了": false, "太贵了，可以，不换贴图": false, "有点贵，好吧，别用金色": true, "有点贵，换吧，不要金色": true, "有点贵，换吧，不要绑骨": true, "有点贵，换吧，不用绑骨": true, "太贵了，好吧，那不换了": false,
			"就这个价格": true, "可以，就这个价格": true, "好，就这个价格，换吧": true, "我就想知道价格": false, "就这个多少积分": false, "就这个给个价": false, "就这个先问价格": false,
		} {
			h := splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", test.call, partHistory(test.request+"，多少钱？", test.call, answer), test.options)
			if ran := len(h.gateway.frozen) == 1; ran != runs {
				t.Errorf("%q, then %q: paid %v, want %v: %s", test.request, answer, ran, runs, result.Error)
			}
		}
	}
}

// A "、" before another step keeps the two together: what follows, or the no
// before them, is about both. A look is taken back only after it was asked for.
func TestStepsInAListAreHeldBackTogether_1501(t *testing.T) {
	t.Parallel()
	for more, runs := range map[string]bool{
		"、绑骨多少钱？": false, "、绑骨先别": false, "、再绑骨先报价": false, "、绑骨等我确认": false, "，先别换贴图、绑骨": false,
		"、先别绑骨": true, "，绑骨先别": true, "、绑骨": true, "，就这个价格": true, "，我就想知道价格": false,
		"，换成木纹，先别用木纹": false, "，换成木纹，先别用金色": true,
		"，先问价格、再绑骨": false, "，先报价、再绑骨": false, "，等一下、先报价、再绑骨": false, "，多少钱都行、再绑骨": true,
	} {
		for _, test := range []struct {
			request, call string
			options       chat.TurnOptions
		}{
			{"给 3 号换贴图", partN("3"), splitSelected},
			{"给 @model1 换贴图", partCall(`"source_task_id":"@model1"`), chat.TurnOptions{}},
		} {
			h := splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", test.call, partHistory(test.request+more, "", ""), test.options)
			if ran := len(h.gateway.frozen) == 1; ran != runs {
				t.Errorf("%q: paid %v: %s", test.request+more, ran, result.Error)
			}
		}
	}
}

// The price asked before the step of a list is asked first, as in v1.10.5.
func TestThePriceBeforeAStepInAListIsAskedFirst_1501(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"等一下、先给 3 号报价、再换贴图", "给 3 号先问价格、再换贴图"} {
		h := splitHarness(t)
		if h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected); len(h.gateway.frozen) != 0 {
			t.Errorf("PAID %q", text)
		}
	}
}

// A Catalog of v1.10.5 has neither of the new lists and keeps its own words.
func TestACatalogWithoutTheNewListsRuns_1501(t *testing.T) {
	t.Parallel()
	for text, runs := range map[string]bool{"给 @model2#3 换贴图，价格？": true, "给 @model2#3 换贴图，先别": false} {
		h := splitHarness(t)
		words := &h.config.Chat.Processing.PartAnswer
		words.PriceWords = nil
		var err error
		if h.executor, err = generationtool.New(h.config); err != nil {
			t.Fatal(err)
		}
		if h.runWith("owner-a", "session-a", "retexture_model", partN("3"), partHistory(text, "", ""), splitSelected); (len(h.gateway.frozen) == 1) != runs {
			t.Errorf("%q: paid %v", text, !runs)
		}
	}
}

// A custom Catalog may hold its words in traditional characters, which the text
// is read without.
func TestTraditionalWordsOfACatalogStillHold_1501(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"给 @model1 换贴图，等我確認", "给 @model1 换贴图，等我确认"} {
		h := splitHarness(t)
		h.config.Chat.Processing.PartAnswer.ConditionWords = []string{"等我確認"}
		var err error
		if h.executor, err = generationtool.New(h.config); err != nil {
			t.Fatal(err)
		}
		h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"@model1"`), partHistory(text, "", ""), chat.TurnOptions{})
		if len(h.gateway.frozen) != 0 || len(h.config.Chat.Processing.PartAnswer.ConditionWords) != 1 {
			t.Errorf("PAID %q, or changed the Catalog", text)
		}
	}
}

// A yes wanted before a later step leaves the one called before it alone.
func TestAYesWantedBeforeALaterStepLeavesThisOne_1501(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		step, text string
		runs       bool
	}{
		{"remesh", "给 @model1 减面，绑骨之前跟我确认", true}, {"remesh", "给 @model1 减面，换贴图之前跟我确认", true}, {"remesh", "给 @model1 减面，绑骨之前跟我确认，再换贴图", true}, {"rigging", "给 @model1 绑骨，减面之前跟我确认，再换贴图", true}, {"remesh", "给 @model1 减面，做之前跟我确认，再换贴图", false}, {"remesh", "给 @model1 减面，先跟我确认，再换贴图", false}, {"rigging", "给 @model1 绑骨，减面之前跟我确认", true},
		{"remesh", "给 @model1 减面，减面之前跟我确认", false}, {"remesh", "给 @model1 绑骨，减面之前跟我确认", false}, {"rigging", "给 @model1 减面，绑骨之前跟我确认", false},
		{"remesh", "给 @model1 减面，做之前跟我确认", false}, {"remesh", "给 @model1 减面，绑骨之前跟我确认，再减面", false},
	} {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "process_model", `{"step":"`+test.step+`","offering_id":"meshy/processing/`+test.step+`","source_task_id":"@model1"}`, partHistory(test.text, "", ""), chat.TurnOptions{})
		if ran := len(h.gateway.frozen) == 1; ran != test.runs {
			t.Errorf("%s, %q: paid %v, want %v: %s", test.step, test.text, ran, test.runs, result.Error)
		}
	}
}
