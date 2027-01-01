package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1444: get_task names the person's stop and its charge, with no refusal class
// or advice; a Task the provider ended is not the person's.
func TestAgentTaskViewOfACanceledTask1444(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chatSchema := product.Application().Chat
	texts := chatSchema.Agent.UserCanceledTexts()
	for charge, text := range map[generation.UserCancellation]string{
		generation.UserCanceledUncharged: texts.Uncharged, generation.UserCanceledMayBeCharged: texts.MayCharge, generation.UserCanceledCharged: texts.Charged,
	} {
		view := buildAgentTaskView(generation.Task{ID: "task", State: generation.TaskCanceled, Failure: &generation.Failure{Class: generation.FailureRejected,
			Reason: generation.FailureReasonCanceledByUser, UserCancellation: charge}}, chatSchema)
		if got := view.Failure; got == nil || got.Reason != text || got.Charge != string(charge) || got.Class != "canceled_by_user" ||
			got.Advice != "" || got.Retryable || !got.UserDecisionRequired {
			t.Errorf("%s = %+v", charge, got)
		}
	}
	view := buildAgentTaskView(generation.Task{ID: "task", State: generation.TaskCanceled, Failure: &generation.Failure{Class: generation.FailureRejected}}, chatSchema)
	if raw, _ := json.Marshal(view); strings.Contains(string(raw), "用户自己取消") || strings.Contains(string(raw), "canceled_by_user") || view.Failure.Class != "rejected" {
		t.Errorf("provider canceled = %s", raw)
	}
}
