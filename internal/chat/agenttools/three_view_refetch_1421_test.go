package agenttools

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// refetchedGrants holds the approved retry and, by its operation, the grant of
// the failed attempt before it.
type refetchedGrants struct{ oneGrant }

func (refetchedGrants) GetExecutionGrantByOperation(context.Context, string, string, string, string) (executiongrant.Grant, bool, error) {
	return executiongrant.Grant{TaskID: "task-failed", Status: executiongrant.Bound}, true, nil
}

type refetchedTasks struct {
	skillrun.GenerationGateway
	refetch generation.RefetchEligibility
	err     error
}

func (g refetchedTasks) AttemptRefetch(context.Context, generation.OwnerID, generation.TaskID) (generation.RefetchEligibility, error) {
	return g.refetch, g.err
}

// A person's retry, approved or waiting on its card, is submitted by no turn and
// never expires. Once the view's picture was fetched for free it is never
// submitted at all, so it must not refuse a new group of the same picture for good.
func TestApprovalOfARefetchedViewBlocksNoNewGroup1421(t *testing.T) {
	retry := []skillrun.Step{{Spec: skillrun.StepSpec{Key: "front"}, Attempt: 1, Phase: skillrun.GrantPending, GrantRequestID: "grant-earlier"}}
	broken := errors.New("database is locked")
	for name, tt := range map[string]struct {
		status  executiongrant.Status
		tasks   refetchedTasks
		refused bool
		err     error
	}{
		"delivered":          {executiongrant.Approved, refetchedTasks{refetch: generation.RefetchEligibility{Reason: generation.RefetchDelivered, RefetchTaskID: "refetch"}}, false, errDuplicateTestCreate},
		"running":            {executiongrant.Approved, refetchedTasks{refetch: generation.RefetchEligibility{Eligible: true, RefetchTaskID: "refetch"}}, true, nil},
		"none":               {executiongrant.Approved, refetchedTasks{}, true, nil},
		"unread":             {executiongrant.Approved, refetchedTasks{err: broken}, false, broken},
		"pending, delivered": {executiongrant.Pending, refetchedTasks{refetch: generation.RefetchEligibility{Reason: generation.RefetchDelivered, RefetchTaskID: "refetch"}}, false, errDuplicateTestCreate},
		"pending, running":   {executiongrant.Pending, refetchedTasks{refetch: generation.RefetchEligibility{Eligible: true, RefetchTaskID: "refetch"}}, true, nil},
		"claimed":            {executiongrant.Claimed, refetchedTasks{refetch: generation.RefetchEligibility{Reason: generation.RefetchDelivered, RefetchTaskID: "refetch"}}, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			creates := 0
			grant := executiongrant.Grant{RequestID: "grant-earlier", Identity: executiongrant.Identity{OwnerID: "owner",
				SessionID: "session"}, Status: tt.status, Source: executiongrant.HumanBrowser, DecidedBy: "human:owner"}
			executor, command := duplicateGuardExecutor(t, retry, grant, false, false, &creates)
			executor.skillRuntime.Grants.Grants = refetchedGrants{oneGrant{grant: grant}}
			executor.skillRuntime.Generation = tt.tasks
			result, err := executor.createThreeView(context.Background(), command, nil)
			if !errors.Is(err, tt.err) || (result.AgentContent == "already running: run-earlier") != tt.refused {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		})
	}
}
