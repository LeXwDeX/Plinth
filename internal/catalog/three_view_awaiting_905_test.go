package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #905: a view whose approval card the continuation left to a person is not
// approvable once the turn is done: the consent card stops projecting and the
// system closes it (the card then reads "已拒绝" with 「重试」). The words the
// Agent gets for that stop must say so and must not promise an approval on the
// card; they name the labels the card really shows.
func TestThreeViewAwaitingApprovalWordingMatchesWhatTheCardOffers(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	three := application.Chat.ThreeView
	denied := application.Content.Messages["ui.studio.three_view.status.denied"]
	retry := application.Content.Messages["ui.studio.three_view.retry"]
	if denied != "已拒绝" || retry != "重试" {
		t.Fatalf("the card reads %q and %q after the system closes a view's card; update the wording that names them", denied, retry)
	}
	reason := three.Continuation.Reasons["view_awaiting_approval"]
	started := three.Messages.AgentPausedStarted
	for name, text := range map[string]string{"view_awaiting_approval": reason, "agent_paused_started": started} {
		if !strings.Contains(text, "没有批准按钮") {
			t.Errorf("%s does not say the card has no approve button once the turn ends: %q", name, text)
		}
		// The old wording said the view "waits for approval on the card".
		for _, stale := range []string{"在等待批准或正在生成", "等待卡片上的批准", "批准或完成后可以在卡片上继续"} {
			if strings.Contains(text, stale) {
				t.Errorf("%s still says %q: %q", name, stale, text)
			}
		}
	}
	for _, want := range []string{denied, "「" + retry + "」", "重新请求批准", "正在生成", "不要让用户去点重试", "不要说是谁启动的"} {
		if !strings.Contains(started, want) {
			t.Errorf("agent_paused_started lacks %q: %q", want, started)
		}
	}
}
