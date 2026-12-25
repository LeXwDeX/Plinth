package catalog

import (
	"strings"
	"testing"
)

// #1444: the shipped texts, in both languages, tell the three charges apart and
// blame nobody else; a custom Catalog without them reads the built-in ones.
func TestUserCanceledTexts1444(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts := application.Chat.Agent.UserCanceledTexts()
	if application.Chat.Agent.UserCanceled == nil || *application.Chat.Agent.UserCanceled != texts {
		t.Fatalf("the built-in Catalog leaves a text out: %+v", application.Chat.Agent.UserCanceled)
	}
	localizer, err := NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	for charge, words := range map[string][2]string{
		"none": {"没有提交付费任务，不扣费", "nothing is charged"}, "possible": {"供应商可能已扣费", "may have charged"}, "charged": {"供应商已扣费", "has charged"},
	} {
		text := texts.For(charge)
		english := localizer.Text("en", text)
		if !strings.Contains(text, words[0]) || !strings.Contains(text, "用户自己取消") || !strings.Contains(text, "不是供应商拒绝") ||
			!strings.Contains(english, words[1]) || !strings.Contains(english, "canceled this task themselves") || !strings.Contains(english, "did not refuse") {
			t.Errorf("%s = %q / %q", charge, text, english)
		}
	}
	english := localizer.Text("en", texts.Hold)
	for _, words := range []string{"用户刚取消", "没有提交任何东西", "先说明", "等用户决定"} {
		if !strings.Contains(texts.Hold, words) {
			t.Errorf("hold lacks %q: %q", words, texts.Hold)
		}
	}
	if !strings.Contains(english, "just canceled") || !strings.Contains(english, "submitted nothing") {
		t.Errorf("hold in English = %q", english)
	}
	if got := (ChatAgentSchema{}).UserCanceledTexts(); got != texts {
		t.Errorf("without the texts = %+v", got)
	}
	partial := ChatAgentSchema{UserCanceled: &ChatUserCanceledSchema{Hold: "custom"}}.UserCanceledTexts()
	if partial.Hold != "custom" || partial.Charged != texts.Charged {
		t.Errorf("partial = %+v", partial)
	}
}
