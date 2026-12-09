package agenttools

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #978: view_rejected_continue may name why the check refused the picture
// ({reasons}). A rejected view whose reasons could not be read must not leave
// empty brackets or the raw placeholder in the Agent's receipt; one whose
// reasons were read carries them.
func TestRejectedContinueReasonWithoutReasonsLeavesNoEmptyBrackets(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	shipped := product.Application().Chat.ThreeView.Continuation.Reasons["view_rejected_continue"]
	if !strings.Contains(shipped, "{reasons}") {
		t.Fatalf("the shipped view_rejected_continue no longer names {reasons}: %q", shipped)
	}
	cases := []struct{ name, text string }{
		{"shipped", shipped},
		{"full-width", "被打回（{reasons}），需要重画"},
		{"ascii", "rejected ({reasons}), redraw"},
		{"ascii-no-space", "rejected({reasons}), redraw"},
	}
	for _, tc := range cases {
		empty := fillThreeViewReasons(tc.text, "")
		if strings.Contains(empty, "{reasons}") || strings.Contains(empty, "（）") ||
			strings.Contains(empty, "()") || strings.Contains(empty, " ,") {
			t.Errorf("%s without reasons = %q", tc.name, empty)
		}
		filled := fillThreeViewReasons(tc.text, "主色分布")
		if strings.Contains(filled, "{reasons}") || !strings.Contains(filled, "主色分布") {
			t.Errorf("%s with reasons = %q", tc.name, filled)
		}
	}
	if got := fillThreeViewReasons("rejected ({reasons}), redraw", ""); got != "rejected, redraw" {
		t.Errorf("ascii without reasons = %q, want %q", got, "rejected, redraw")
	}
}
