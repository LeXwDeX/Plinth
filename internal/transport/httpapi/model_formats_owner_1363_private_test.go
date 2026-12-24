package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/access"
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func TestHideOwnerCoverageFacts1363(t *testing.T) {
	t.Parallel()
	refetch := &modeldelivery.StepRefetch{Eligible: true, TaskID: "refetch-task"}
	build := func() modeldelivery.Coverage {
		return modeldelivery.Coverage{OwnerID: "owner-a", Steps: []modeldelivery.Step{{
			State: "FAILED", PlanID: "plan-1", PlanVersion: 2, ResultTaskID: "result-task",
			ChargedCredits: 7, ChargedAmount: &schema.NativeAmount{Unit: "meshy.credit", Amount: "9"}, Refetch: refetch,
			CanceledRun: &modeldelivery.LastRun{Canceled: true, Charge: modeldelivery.ChargePossible},
		}},
			Formats:          []modeldelivery.Format{{ID: "fbx", LastRun: &modeldelivery.LastRun{Charge: modeldelivery.ChargeConfirmed, RefetchTaskID: "direct-task"}}},
			CompletionCharge: modeldelivery.ChargeConfirmed}
	}
	facts := []string{"plan-1", "plan_version", "result-task", "refetch-task", "charged_credits", "charged_amount", "last_run", "direct-task", "canceled_run", "completion_charge"}
	for reader, owns := range map[string]bool{"owner-a": true, "administrator": false} {
		coverage := build()
		hideOwnerCoverageFacts(&coverage, access.Principal{Claims: access.Claims{ID: reader}})
		raw, err := json.Marshal(coverage)
		if err != nil {
			t.Fatal(err)
		}
		for _, fact := range append(facts, `"state":"FAILED"`) {
			if want := owns || strings.HasPrefix(fact, `"state"`); strings.Contains(string(raw), fact) != want {
				t.Errorf("%s reads %s = %v, want %v: %s", reader, fact, !want, want, raw)
			}
		}
	}
	if refetch.TaskID != "refetch-task" {
		t.Error("the shared refetch was changed")
	}
}
