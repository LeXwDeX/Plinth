package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #905: a view the continuation does not start itself stays unstarted on its
// card, and the person continues it with the card's 「继续生成」. The words the
// Agent gets for every stop of that kind say so with the label the card really
// shows; they no longer talk about a pending approval, a missing approve button
// or a rejected card, which the new flow never leaves behind.
func TestThreeViewPausedWordingSendsThePersonToContinueOnTheCard(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	three := application.Chat.ThreeView
	start := application.Content.Messages["ui.studio.three_view.start"]
	if start != "继续生成" {
		t.Fatalf("the card's start button reads %q; update the wording that names it", start)
	}
	reasons := three.Continuation.Reasons
	retry := application.Content.Messages["ui.studio.three_view.retry"]
	if retry != "重试" {
		t.Fatalf("the card's retry button reads %q; update the wording that names it", retry)
	}
	for _, key := range []string{"view_awaiting_approval", "view_not_started_continue", "view_rejected_continue"} {
		if reasons[key] == "" {
			t.Errorf("continuation reason %q is not declared", key)
		}
	}
	texts := map[string]string{
		"view_awaiting_approval":    reasons["view_awaiting_approval"],
		"view_not_started_continue": reasons["view_not_started_continue"],
		"view_rejected_continue":    reasons["view_rejected_continue"],
		"agent_paused_started":      three.Messages.AgentPausedStarted,
	}
	for name, text := range texts {
		// A view already started (a person's click whose approval is still open, or the
		// continuation's own request that lost a race) has no 「继续生成」 on its card yet:
		// its words name the chat's approval card; the others send the person to the card.
		// A rejected view (#976) keeps its picture and reasons on the card, where its button
		// is 「重试」, not 「继续生成」; the Agent's wording names both.
		retryHere := name == "view_rejected_continue" || name == "agent_paused_started"
		if name == "view_awaiting_approval" {
			if !strings.Contains(text, "批准卡") {
				t.Errorf("%s does not name the chat's approval card: %q", name, text)
			}
		} else if name == "view_rejected_continue" {
			if !strings.Contains(text, "「"+retry+"」") || strings.Contains(text, "「"+start+"」") {
				t.Errorf("%s does not send the person to the card's %q alone: %q", name, retry, text)
			}
		} else if !strings.Contains(text, "「"+start+"」") {
			t.Errorf("%s does not send the person to the card's %q: %q", name, start, text)
		}
		if name == "agent_paused_started" && !strings.Contains(text, "「"+retry+"」") {
			t.Errorf("%s does not name the card's %q for a rejected view: %q", name, retry, text)
		}
		if retryHere {
			// Only the rejected view's branch names 「重试」 (once); the other branches
			// keep the #905 wording. A retry redoes that one view only (#765).
			if strings.Count(text, retry) != 1 {
				t.Errorf("%s names %q outside the rejected view's branch: %q", name, retry, text)
			}
			if !strings.Contains(text, "其余视角不会因此自动开始") {
				t.Errorf("%s does not say the card's retry leaves the other views unstarted: %q", name, text)
			}
		}
		for _, stale := range []string{"等待批准", "没有批准按钮", "已拒绝", "重试", "重新请求批准", "一步继续"} {
			if stale == "重试" && retryHere {
				continue
			}
			if strings.Contains(text, stale) {
				t.Errorf("%s still says %q: %q", name, stale, text)
			}
		}
	}
	// Each unstarted view takes its own click; the card's button for the rest is named.
	rest := application.Content.Messages["ui.studio.three_view.generate_rest"]
	if rest == "" || !strings.Contains(three.Messages.AgentPausedStarted, "「"+rest+"」") {
		t.Errorf("agent_paused_started does not name the card's %q: %q", rest, three.Messages.AgentPausedStarted)
	}
	started := three.Messages.AgentPausedStarted
	for _, want := range []string{"正在生成", "不要说是谁启动的", "不是失败"} {
		if !strings.Contains(started, want) {
			t.Errorf("agent_paused_started lacks %q: %q", want, started)
		}
	}
	// The panel's own text for a view whose approval waits on the chat's approval card
	// names that card and the button that follows; it does not claim the view's card
	// has an approve button.
	waiting := application.Content.Messages["ui.studio.three_view.waiting_approval"]
	if !strings.Contains(waiting, "批准卡") || !strings.Contains(waiting, "「"+start+"」") || strings.Contains(waiting, "按钮") {
		t.Errorf("waiting_approval = %q, want it to point to the approval card and the card's %q", waiting, start)
	}
	if application.Content.Messages["ui.studio.three_view.recharge_hint"] == "" {
		t.Error("ui.studio.three_view.recharge_hint is not declared: the card's line for a person's start the #294 guard does not hold")
	}
}

// #978: the continuation's own approval that is left pending lapses when its
// turn ends and the view then reads refused with a retry, so its words say so
// and name the card's retry (the other pending-approval wording promises a card
// that stays); a rejected view's words carry the failed checks, which the Agent
// tells the person (the card shows them too).
func TestThreeViewLapsingApprovalAndRejectedReasonWording978(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	reasons := application.Chat.ThreeView.Continuation.Reasons
	retry := application.Content.Messages["ui.studio.three_view.retry"]
	lapse := reasons["view_approval_may_lapse"]
	if lapse == "" {
		t.Fatal("continuation reason view_approval_may_lapse is not declared")
	}
	for _, want := range []string{"批准卡", "已拒绝", "「" + retry + "」", "不是失败"} {
		if !strings.Contains(lapse, want) {
			t.Errorf("view_approval_may_lapse lacks %q: %q", want, lapse)
		}
	}
	for _, stale := range []string{"计划", "预算", "没有批准按钮"} {
		if strings.Contains(lapse, stale) {
			t.Errorf("view_approval_may_lapse mentions %q: %q", stale, lapse)
		}
	}
	if !strings.Contains(reasons["view_rejected_continue"], "{reasons}") {
		t.Errorf("view_rejected_continue does not carry {reasons}: %q", reasons["view_rejected_continue"])
	}
	if !strings.Contains(application.Chat.ThreeView.Messages.AgentPausedStarted, "批准请求") {
		t.Errorf("agent_paused_started has no branch for the lapsing approval: %q", application.Chat.ThreeView.Messages.AgentPausedStarted)
	}
}
