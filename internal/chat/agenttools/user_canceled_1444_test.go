package agenttools

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type autoMode1444 struct{}

func (autoMode1444) SessionApprovalMode(context.Context, string, string) (string, error) {
	return approvalpolicy.ModeAuto, nil
}

// stoppedTurn1444 answers as the generation tools do; start and hold are the
// answers before a group starts and before its first view is submitted.
type stoppedTurn1444 struct{ start, hold string }

func (s stoppedTurn1444) CanceledHold(context.Context, chat.ToolCommand, generation.OfferingID) (string, error) {
	return s.hold, nil
}

func (s stoppedTurn1444) CanceledStart(context.Context, chat.ToolCommand, generation.Capability, generation.OfferingID) (string, error) {
	return s.start, nil
}
func (stoppedTurn1444) CanceledTaskText(chat.ToolCommand, generation.Task) string { return "stopped" }

// releasedPlan1444 counts the approvals whose plan reservation was given back.
type releasedPlan1444 struct {
	executiongrant.ProductionBudgetStore
	released int
}

func (p *releasedPlan1444) ReleaseUnboundBudgetReservation(context.Context, string, string) error {
	p.released++
	return nil
}

// #1444: a three-view group the session would start by itself submits no view
// after the person canceled, whether that was before the call or between the
// policy's approval and the submission.
func TestThreeViewSubmitsNothingAfterThePersonCanceled1444(t *testing.T) {
	for name, tc := range map[string]struct {
		cancellations     stoppedTurn1444
		prepares, submits int
	}{
		"before the call":  {stoppedTurn1444{start: "held", hold: "held"}, 0, 0},
		"after the policy": {stoppedTurn1444{hold: "held"}, 1, 0},
		"not canceled":     {stoppedTurn1444{}, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			executor, gateway, _, command, _ := threeViewHarnessFixture(t)
			executor.skillRuntime.Grants.Modes = autoMode1444{}
			executor.skillRuntime.Grants.Policy = approvalpolicy.New("auto", []string{"manual", "budget", "auto"}, nil, []string{string(generation.ImageToImage)})
			executor.cancellations = tc.cancellations
			plan := &releasedPlan1444{}
			executor.skillRuntime.Grants.Budgets = plan
			result, err := executor.Execute(context.Background(), command, nil)
			if err != nil || gateway.prepares != tc.prepares || gateway.submits != tc.submits ||
				(tc.submits == 0) != (result.NoSubmission && result.AgentContent == "held") {
				t.Fatalf("result = %+v, %v; %d prepares, %d submits", result, err, gateway.prepares, gateway.submits)
			}
			// An approval that is not used gives back what it holds of the plan.
			if want := tc.prepares - tc.submits; plan.released != want {
				t.Fatalf("released = %d, want %d", plan.released, want)
			}
		})
	}
}

// Whatever entry asks for it, the policy approves no paid step of such a turn:
// it waits for a person.
func TestThePolicyApprovesNothingAfterThePersonCanceled1444(t *testing.T) {
	executor, gateway, _, command, _ := threeViewHarnessFixture(t)
	executor.skillRuntime.Grants.Modes = autoMode1444{}
	executor.skillRuntime.Grants.Policy = approvalpolicy.New("auto", []string{"manual", "budget", "auto"}, nil, []string{string(generation.ImageToImage)})
	executor.skillRuntime.Grants.CanceledTurn = func(_ context.Context, _, _, turn, _ string) (bool, error) { return turn == "turn", nil }
	result, err := executor.Execute(context.Background(), command, nil)
	if err != nil || !result.Suspend || !result.NoSubmission || gateway.submits != 0 {
		t.Fatalf("result = %+v, %v; %d submits", result, err, gateway.submits)
	}
}
