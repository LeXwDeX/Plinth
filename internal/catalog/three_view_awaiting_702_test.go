package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #702: the approval mode has no production plan any more, and the approval
// window no longer stops a three-view continuation, so the reason a view is left
// to the person names only the card, never a plan's budget (#905: the words for
// a view the session would not start itself speak of the card's start button).
func TestThreeViewAwaitingApprovalReasonNamesOnlyTheCard(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	three := product.Application().Chat.ThreeView
	reason := three.Continuation.Reasons["view_awaiting_approval"]
	if !strings.Contains(reason, "卡片") {
		t.Fatalf("view_awaiting_approval = %q, want it to name the card", reason)
	}
	for _, text := range []string{reason, three.Continuation.Reasons["view_not_started_continue"],
		three.Continuation.Reasons["view_rejected_continue"], three.Continuation.Reasons["view_approval_may_lapse"],
		three.Messages.AgentPausedStarted} {
		for _, stale := range []string{"计划", "预算"} {
			if strings.Contains(text, stale) {
				t.Fatalf("three-view awaiting-approval wording mentions %q: %q", stale, text)
			}
		}
	}
}
