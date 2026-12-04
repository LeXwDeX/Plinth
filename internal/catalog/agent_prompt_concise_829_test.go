package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #829: the Agent's reply is short and direct. The system prompt states the
// rule once, and the Schema texts that come back to the model after a failure,
// a card or a refused approval do not ask it to retell what the card, the task
// card or the tool result already shows. Shortening never drops what the
// person must be told: the failed step, the model, the reason, the cost and the
// decision that is theirs.
func TestSystemPromptAsksForShortDirectRepliesOnce(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	prompt := product.Application().Chat.Agent.SystemPrompt
	if got := strings.Count(prompt, "简短直给"); got != 1 {
		t.Fatalf("the system prompt states the brevity rule %d times, want exactly once", got)
	}
	for _, need := range []string{
		"结论先行",
		"卡片和任务卡上已展示的（选项、参数、价格、进度）不在正文重复",
		"开卡到卡为止，卡前没写字才补一句为什么要选，不列选项",
		"不写开场铺垫和总结收尾",
		"不逐条复述各服务的限制",
	} {
		if !strings.Contains(prompt, need) {
			t.Errorf("the system prompt lacks the brevity rule %q", need)
		}
	}
	// What the person must be told stays required.
	for _, kept := range []string{
		"用一两句说明哪一步、哪个模型、工具给的原因，再给下一步",
		"自检发现和剩余问题必须说",
		"价格、积分、可导出格式、模型能力一律照工具结果写",
		"如实列出剩余问题",
		"不得说成设置过",
		"说明哪部分没做出来并问是否只补",
		"不把部分完成说成全部完成",
		"不把没做完的计划说成已完成",
		"怎么继续",
		"不要说已提交",
	} {
		if !strings.Contains(prompt, kept) {
			t.Errorf("shortening the replies dropped a required disclosure: %q", kept)
		}
	}
	// The old wording asked for every field in every report.
	if strings.Contains(prompt, "汇报说清结果、供应商与模型、关键参数") {
		t.Error("the report rule still asks for every field in every reply")
	}
}

func TestCardAndRefusalTextsDoNotAskTheModelToRetellTheCard(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := product.Application().Chat
	retell := "我不在回复里再列一遍"
	listed := map[string]bool{"direction": false, "next_step": false}
	for _, kind := range chat.Choice.Kinds {
		if _, ok := listed[kind.ID]; !ok {
			continue
		}
		listed[kind.ID] = true
		if !strings.Contains(kind.Message, retell) {
			t.Errorf("the %s card result does not tell the model to leave the listed options out of the reply", kind.ID)
		}
	}
	for id, seen := range listed {
		if !seen {
			t.Errorf("choice kind %q is not declared", id)
		}
	}
	agent := chat.Agent
	// A refused approval, a waiting approval and the call limit stay honest about the state.
	for _, consent := range []struct {
		field, text string
		want        []string
	}{
		{"consent_denied_content", agent.ConsentDeniedContent, []string{"这一步没有执行", "没有花积分", "用一两句说明这一步没做"}},
		{"consent_waiting_content", agent.ConsentWaitingContent, []string{"现在还没有提交或开始任何东西", "绝不要说请求已提交", "不在正文复述卡上的积分明细"}},
		{"consent_limit_content", agent.ConsentLimitContent, []string{"生成次数已达上限", "用一两句说明已有结果", "问用户接下来怎么做"}},
	} {
		for _, need := range consent.want {
			if !strings.Contains(consent.text, need) {
				t.Errorf("%s lost %q", consent.field, need)
			}
		}
	}
	if strings.Contains(agent.ConsentLimitContent, "总结") {
		t.Error("the call-limit text still asks the model for a summary")
	}
	// The English bundle carries the same rules for an English session.
	english := product.Application().Localization.Bundles["en"].Fields
	for field, need := range map[string]string{
		"chat.choice.kinds[id=direction].message": "I will not list them again in my reply",
		"chat.choice.kinds[id=next_step].message": "I will not list them again in my reply",
		"chat.agent.consent_denied_content":       "in one or two sentences",
		"chat.agent.consent_waiting_content":      "without repeating the credit breakdown the card shows",
		"chat.agent.consent_limit_content":        "in one or two sentences",
	} {
		if !strings.Contains(english[field], need) {
			t.Errorf("the English %s lacks %q", field, need)
		}
	}
	if strings.Contains(english["chat.agent.consent_limit_content"], "summarize") {
		t.Error("the English call-limit text still asks the model for a summary")
	}
}
