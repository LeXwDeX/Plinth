package catalog_test

import (
	"strings"
	"testing"
)

// #832: a reply that ends at an open card while a tool of the same round
// failed says so in the Schema's words, with {step} naming the failed step.
// The Schema is invalid without that text, and the text may carry no other
// placeholder, so no brace reaches the person unfilled.
func TestCardFailureNoticeIsDeclaredAndValidated_832(t *testing.T) {
	t.Parallel()
	app := loadApplication856(t)
	notice := app.Chat.Presentation.Messages.CardFailureNotice
	english := app.Localization.Bundles["en"].Fields["chat.presentation.messages.card_failure_notice"]
	containsAll856(t, "card_failure_notice", notice, "{step}", "卡片")
	containsAll856(t, "English card_failure_notice", english, "{step}", "card")
	for name, change := range map[string]struct {
		set  func(messages map[string]any)
		want string
	}{
		"no notice":    {func(messages map[string]any) { delete(messages, "card_failure_notice") }, "不能为空"},
		"blank notice": {func(messages map[string]any) { messages["card_failure_notice"] = "  " }, "不能为空"},
		"without the step": {func(messages map[string]any) {
			messages["card_failure_notice"] = "有一步没有做成。"
		}, "{step}"},
		"an unknown placeholder": {func(messages map[string]any) {
			messages["card_failure_notice"] = "这一步没有做成：{step}（{reason}）。"
		}, "只能含 {step}"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadMutatedCatalog(t, func(document map[string]any) {
				chat := document["application"].(map[string]any)["chat"].(map[string]any)
				change.set(chat["presentation"].(map[string]any)["messages"].(map[string]any))
			})
			if err == nil || !strings.Contains(err.Error(), "card_failure_notice") || !strings.Contains(err.Error(), change.want) {
				t.Fatalf("error = %v, want one about card_failure_notice containing %q", err, change.want)
			}
		})
	}
}
