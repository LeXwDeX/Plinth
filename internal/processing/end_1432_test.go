package processing

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func endNow(service *Service, plan Plan) (Plan, error) {
	return service.Resume(context.Background(), ResumeCommand{OwnerID: plan.OwnerID, PlanID: plan.ID,
		ExpectedPlanVersion: plan.Version, ExpectedOfferingRevision: plan.Steps[0].Revision, EndPlan: true})
}

func switchOff(service *Service) {
	setOffering(service, func(o *generation.Offering) { o.Enabled = false })
}

// #1432: whatever a plan stopped at, the person can end it while its service is
// off, and nothing is ever submitted for it afterwards.
func TestAPausedPlanEndsWhileItsServiceIsOff1432(t *testing.T) {
	for name, pause := range pricePauses {
		t.Run(name, func(t *testing.T) {
			service, gateway, paused := pause(t)
			switchOff(service)
			ended, err := endNow(service, paused)
			if err != nil || ended.State != Failed || ended.Failure != ReasonEnded || ended.Steps[0].Retryable || ended.Steps[0].Resumable || ended.Steps[0].AuthorizationRef != "" {
				t.Fatalf("ended = %+v, %v", ended, err)
			}
			if _, err := endNow(service, paused); !errors.Is(err, ErrConflict) {
				t.Fatalf("second click = %v", err)
			}
			setOffering(service, func(o *generation.Offering) { o.Enabled = true })
			if got := advanced(t, service, paused.ID); got.State != Failed || len(gateway.commands) != 0 {
				t.Fatalf("plan = %+v, commands = %+v", got, gateway.commands)
			}
			if _, err := service.Retry(context.Background(), RetryCommand{OwnerID: "owner", PlanID: paused.ID, ExpectedPlanVersion: ended.Version,
				ExpectedOfferingRevision: "v1"}); !errors.Is(err, ErrConflict) {
				t.Fatalf("retry of an ended plan = %v", err)
			}
		})
	}
}

// A step whose Task may still run is not ended; one whose Task is known to be
// over, or gone with its record, is, and says that it may have been charged.
func TestEndingAPlanThatMayHaveSubmitted1432(t *testing.T) {
	grantAs := func(status executiongrant.Status) func(*Service, *gatewayFake, *Plan) {
		return func(service *Service, _ *gatewayFake, plan *Plan) {
			grants := service.grants.Grants.(*memoryGrants)
			grant := grants.grants[plan.Steps[0].AuthorizationRef]
			grant.Status = status
			grants.grants[grant.RequestID] = grant
		}
	}
	for name, tc := range map[string]struct {
		reason string
		arrive func(*Service, *gatewayFake, *Plan)
		want   string // "" keeps the plan as it is
	}{
		"its Task exists": {ReasonSubmitUnknown, func(_ *Service, gateway *gatewayFake, plan *Plan) {
			gateway.tasks["paid"] = generation.Task{ID: "paid", OwnerID: "owner"}
			gateway.byKey[plan.Steps[0].IdempotencyKey] = "paid"
		}, ""},
		"it is being submitted": {ReasonReconciledAbsent, grantAs(executiongrant.Claimed), ""},
		"its key cannot be read": {ReasonOfferingUnavailable, func(_ *Service, gateway *gatewayFake, _ *Plan) {
			gateway.lookupError = &generation.Error{Code: generation.ErrConflict}
		}, ""},
		"its grant is not recorded": {ReasonSubmitUnknown, func(service *Service, _ *gatewayFake, _ *Plan) { clear(service.grants.Grants.(*memoryGrants).grants) }, ""},
		"its Task was removed":      {ReasonReconciledAbsent, grantAs(executiongrant.Bound), ReasonEndedUnverified},
		"its Task was canceled": {ReasonTaskCanceled, func(service *Service, gateway *gatewayFake, plan *Plan) {
			gateway.tasks["canceled"] = generation.Task{ID: "canceled", OwnerID: "owner", State: generation.TaskCanceled}
			plan.Steps[0].TaskID = "canceled"
			service.store.(*memoryStore).plans[plan.ID] = frozenAt(*plan)
		}, ReasonEndedUnverified},
	} {
		t.Run(name, func(t *testing.T) {
			service, gateway, paused := approvedPause(t, tc.reason)
			tc.arrive(service, gateway, &paused)
			switchOff(service)
			ended, err := endNow(service, paused)
			stored := service.store.(*memoryStore).plans[paused.ID]
			if tc.want == "" {
				if !errors.Is(err, ErrReconcileUndetermined) || stored.State != Paused || stored.Version != paused.Version {
					t.Fatalf("err = %v, stored = %+v", err, stored)
				}
			} else if err != nil || ended.State != Failed || stored.Failure != tc.want {
				t.Fatalf("ended = %+v, %v", ended, err)
			}
			if len(gateway.commands) != 0 {
				t.Fatalf("commands = %+v", gateway.commands)
			}
		})
	}
}
