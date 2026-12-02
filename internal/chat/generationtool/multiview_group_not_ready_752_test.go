package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

// #752 PR3: a three-view group without its front view refuses an ordered
// Offering with the ordered copy (only the front is missing); a labelled
// Offering keeps group_not_ready.
func TestOrderedMultiviewGroupWithoutTheFrontSaysOnlyTheFrontIsMissing(t *testing.T) {
	views := &fakeThreeViews{groups: map[string][]generationtool.GroupView{
		"owner-a/session-a/run-1": {
			{View: "left", TaskID: "task-left", AssetID: "asset-left"},
			{View: "back", TaskID: "task-back", AssetID: "asset-back"},
		},
	}}
	run := runMultiviewIn(t, meshyScenario(nil), views, `{"model":"meshy-7.1-multiview","three_view_group":"run-1"}`, nil)
	messages := run.chat.ThreeView.Messages
	if messages.GroupNotReadyOrdered == "" || messages.GroupNotReadyOrdered == messages.GroupNotReady {
		t.Fatalf("the shipped Catalog must declare a distinct group_not_ready_ordered: %q", messages.GroupNotReadyOrdered)
	}
	if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" ||
		!strings.Contains(run.result.AgentContent, messages.GroupNotReadyOrdered) {
		t.Fatalf("ordered group without the front = %+v %v, want group_not_ready_ordered", run.result, run.err)
	}

	labelled := runMultiviewIn(t, multiviewScenario{}, views, `{"model":"tripo-v3.1-multiview","three_view_group":"run-1"}`, nil)
	if labelled.err != nil || !labelled.result.NoSubmission ||
		!strings.Contains(labelled.result.AgentContent, messages.GroupNotReady) ||
		strings.Contains(labelled.result.AgentContent, messages.GroupNotReadyOrdered) {
		t.Fatalf("labelled group without the front = %+v %v, want group_not_ready", labelled.result, labelled.err)
	}
}
