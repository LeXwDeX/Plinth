package processing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1398: a new Offering revision or price while the platform's own plan is
// queued ends that plan: its grant is bound to the old price, so a continue
// would be refused for good. That holds only for a step that was certainly
// never submitted and that no person took over.
func TestAnOfferingChangeEndsAQueuedDeliveryPlan1398(t *testing.T) {
	revision := func(o *generation.Offering) { o.Revision = "v2" }
	price := func(o *generation.Offering) { o.EstimatedCredits = 2 }
	for name, tc := range map[string]struct {
		origin, state, reason string
		change                func(*generation.Offering)
		step                  func(*Step)
	}{
		"new revision":            {OriginDelivery, Failed, ReasonDeliverySkipped, revision, nil},
		"new price":               {OriginDelivery, Failed, ReasonDeliverySkipped, price, nil},
		"submission is uncertain": {OriginDelivery, Paused, ReasonSubmitUnreconciled, revision, func(s *Step) { s.SubmissionUncertain = true }},
		"a person retried it":     {OriginDelivery, Paused, ReasonOfferingChanged, revision, func(s *Step) { s.Retry = 1 }},
		"a person continued it":   {OriginDelivery, Paused, ReasonOfferingChanged, revision, func(s *Step) { s.PolicyDecidedRef = "" }},
		"a plan of the Agent":     {OriginAgent, Paused, ReasonOfferingChanged, revision, nil},
	} {
		t.Run(name, func(t *testing.T) {
			service, gateway, _, plan := deliveryFixture(t)
			judge := deliveryJudge{verdict: DeliveryWait}
			service.WithDeliveryCheck(judge.check)
			if queued := advanced(t, service, plan.ID); queued.Steps[0].AuthorizationRef == "" {
				t.Fatalf("no grant: %+v", queued)
			}
			dueAgain(t, service, plan.ID)
			store := service.store.(*memoryStore)
			plan = store.plans[plan.ID]
			plan.Origin = tc.origin
			if tc.step != nil {
				tc.step(&plan.Steps[0])
			}
			store.plans[plan.ID] = plan
			products := service.catalog.(memoryCatalog)
			offering := products["step"]
			tc.change(&offering)
			products["step"] = offering
			got := advanced(t, service, plan.ID)
			if got.State != tc.state || got.Failure != tc.reason || len(gateway.commands) != 0 {
				t.Fatalf("plan = %+v, commands = %d", got, len(gateway.commands))
			}
			if step := got.Steps[0]; tc.state == Failed && (step.AuthorizationRef != "" || step.Retryable || step.Resumable) {
				t.Fatalf("ended step = %+v", step)
			}
		})
	}
	// A submission whose answer was lost left its Task: it is followed, not ended.
	t.Run("it was submitted", func(t *testing.T) {
		service, gateway, _, plan := deliveryFixture(t)
		running := advanced(t, service, plan.ID)
		store := service.store.(*memoryStore)
		lost := store.plans[plan.ID]
		lost.State, lost.Steps[0].State, lost.Steps[0].TaskID = Pending, Pending, ""
		store.plans[plan.ID] = lost
		products := service.catalog.(memoryCatalog)
		offering := products["step"]
		offering.Revision = "v2"
		products["step"] = offering
		if got := advanced(t, service, plan.ID); got.Failure == ReasonDeliverySkipped || got.State == Failed || len(gateway.commands) != 1 {
			t.Fatalf("plan = %+v (was %+v), commands = %d", got, running, len(gateway.commands))
		}
	})
	t.Run("whether it was submitted cannot be read", func(t *testing.T) {
		service, gateway, _, plan := deliveryFixture(t)
		gateway.lookupError = errors.New("database is locked")
		products := service.catalog.(memoryCatalog)
		offering := products["step"]
		offering.Revision = "v2"
		products["step"] = offering
		if got := advanced(t, service, plan.ID); got.State != Paused || got.Failure != ReasonSubmitUnknown {
			t.Fatalf("plan = %+v", got)
		}
	})
}

// A queue for the kernel's admission is judged again before every submission,
// so the deadline of the check ends that wait as well.
func TestTheAdmissionQueueIsJudgedAgain1398(t *testing.T) {
	service, gateway, _, plan := deliveryFixture(t)
	judge := deliveryJudge{verdict: DeliverySubmit}
	service.WithDeliveryCheck(judge.check)
	gateway.submitError = &generation.Error{Code: generation.ErrTooManyRequests, RetryAfter: time.Minute}
	if queued := advanced(t, service, plan.ID); queued.State != Pending || queued.Steps[0].QueuedUntil == nil {
		t.Fatalf("plan = %+v", queued)
	}
	gateway.submitError = nil
	submitted := len(gateway.commands)
	judge.verdict = DeliveryDrop
	dueAgain(t, service, plan.ID)
	if got := advanced(t, service, plan.ID); got.Failure != ReasonDeliverySkipped || len(gateway.commands) != submitted {
		t.Fatalf("plan = %+v, commands = %d", got, len(gateway.commands))
	}
	if active, err := service.CountActiveByOrigin(context.Background(), OriginDelivery); err != nil || active != 0 {
		t.Fatalf("active = %d, %v", active, err)
	}
}
