package sqlite

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1104 (#810): a three-view group the server finishes in one call reports the
// model its views ran on, so the reply ends with the same "model used" line a
// generation step gets. Only the call's final result reports: the started-view
// receipts and the awaiting results have delivered nothing yet.
func TestAgentToolReportsTheModelOfTheFinishedThreeViews1104(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
	_, final := f.runTool(t, executor, command)
	want := chat.ModelUse{Model: "original-model", Source: "user"}
	if final.ModelUse == nil || *final.ModelUse != want {
		t.Fatalf("final result model line = %+v, want %+v", final.ModelUse, want)
	}
}
