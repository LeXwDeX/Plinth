package processing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1345 item 24: the platform's own step is judged again right before it is
// submitted, on the first round and after every wait in the queue.

type deliveryJudge struct {
	verdict DeliveryVerdict
	err     error
	asked   int
}

func (j *deliveryJudge) check(context.Context, Plan) (DeliveryVerdict, error) {
	j.asked++
	return j.verdict, j.err
}

// dueAgain lets the queued step's retry time come.
func dueAgain(t *testing.T, service *Service, id string) {
	t.Helper()
	store := service.store.(*memoryStore)
	plan := store.plans[id]
	if plan.Steps[0].QueuedUntil == nil {
		t.Fatalf("the step is not queued: %+v", plan)
	}
	past := time.Now().UTC().Add(-time.Second)
	plan.Steps[0].QueuedUntil = &past
	store.plans[id] = plan
}

func advanced(t *testing.T, service *Service, id string) Plan {
	t.Helper()
	if err := service.advanceAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	return service.store.(*memoryStore).plans[id]
}

func TestDeliveryStepIsJudgedBeforeEverySubmission1345(t *testing.T) {
	for name, tc := range map[string]struct {
		waiting deliveryJudge
		then    DeliveryVerdict
		submits int
		state   string
	}{
		"still owed":            {deliveryJudge{verdict: DeliveryWait}, DeliverySubmit, 1, Running},
		"no longer to be paid":  {deliveryJudge{verdict: DeliveryWait}, DeliveryDrop, 0, Failed},
		"unreadable, then owed": {deliveryJudge{verdict: DeliverySubmit, err: errors.New("database is locked")}, DeliverySubmit, 1, Running},
	} {
		t.Run(name, func(t *testing.T) {
			service, gateway, _, plan := deliveryFixture(t)
			judge := tc.waiting
			service.WithDeliveryCheck(judge.check)
			queued := advanced(t, service, plan.ID)
			if queued.State != Pending || queued.Steps[0].QueuedUntil == nil || len(gateway.commands) != 0 {
				t.Fatalf("waiting plan = %+v, commands = %d", queued, len(gateway.commands))
			}
			key := queued.Steps[0].IdempotencyKey
			if advanced(t, service, plan.ID); judge.asked != 1 {
				t.Fatalf("asked %d times before the retry time", judge.asked)
			}
			dueAgain(t, service, plan.ID)
			judge.verdict, judge.err = tc.then, nil
			got := advanced(t, service, plan.ID)
			if got.State != tc.state || len(gateway.commands) != tc.submits {
				t.Fatalf("plan = %+v, commands = %d", got, len(gateway.commands))
			}
			if tc.submits == 1 {
				if gateway.commands[0].IdempotencyKey != key {
					t.Fatalf("submitted under %q, want %q", gateway.commands[0].IdempotencyKey, key)
				}
				return
			}
			if step := got.Steps[0]; step.Failure != ReasonDeliverySkipped || step.Retryable || step.Resumable || step.AuthorizationRef != "" {
				t.Fatalf("dropped step = %+v", step)
			}
			if active, err := service.CountActiveByOrigin(context.Background(), OriginDelivery); err != nil || active != 0 {
				t.Fatalf("active = %d, %v: the dropped plan still takes a slot", active, err)
			}
			if advanced(t, service, plan.ID); judge.asked != 2 {
				t.Fatal("the dropped plan was looked at again")
			}
		})
	}
}

// What a person or the Agent asked for is never judged.
func TestOnlyAutomaticStepsAreJudged1345(t *testing.T) {
	ctx := context.Background()
	drop := func(t *testing.T, service *Service) *deliveryJudge {
		judge := &deliveryJudge{verdict: DeliveryDrop}
		service.WithDeliveryCheck(judge.check)
		return judge
	}
	submitted := func(t *testing.T, service *Service, gateway *gatewayFake, judge *deliveryJudge, id string, want int) {
		t.Helper()
		if got := advanced(t, service, id); got.State != Running || len(gateway.commands) != want || judge.asked != 0 {
			t.Fatalf("plan = %+v, commands = %d, asked = %d", got, len(gateway.commands), judge.asked)
		}
	}
	t.Run("a browser's plan", func(t *testing.T) {
		service, gateway, _, plan := deliveryFixtureAs(t, OriginBrowser, "browser-processing-plan-0001")
		judge := drop(t, service)
		advanced(t, service, plan.ID) // waits for the person
		if _, err := service.Resume(ctx, ResumeCommand{OwnerID: "owner", PlanID: plan.ID, ExpectedPlanVersion: service.store.(*memoryStore).plans[plan.ID].Version,
			ExpectedOfferingRevision: "v1", AuthorizationRef: "test-human-approved"}); err != nil {
			t.Fatal(err)
		}
		submitted(t, service, gateway, judge, plan.ID, 1)
	})
	t.Run("a retried delivery plan", func(t *testing.T) {
		service, gateway, _, plan := deliveryFixture(t)
		running := advanced(t, service, plan.ID)
		task := gateway.tasks[running.Steps[0].TaskID]
		task.State, task.Failure = generation.TaskFailed, &generation.Failure{Class: generation.FailureRejected}
		gateway.tasks[task.ID] = task
		failed := advanced(t, service, plan.ID)
		judge := drop(t, service)
		if _, err := service.Retry(ctx, RetryCommand{OwnerID: "owner", PlanID: plan.ID, ExpectedPlanVersion: failed.Version, ExpectedOfferingRevision: "v1"}); err != nil {
			t.Fatal(err)
		}
		submitted(t, service, gateway, judge, plan.ID, 2)
	})
	// Continued before it had a grant, and with the grant the policy gave it.
	for _, granted := range []bool{false, true} {
		t.Run(map[bool]string{false: "a continued delivery plan", true: "a continued delivery plan with a grant"}[granted], func(t *testing.T) {
			service, gateway, _, plan := deliveryFixture(t)
			if granted {
				waiting := &deliveryJudge{verdict: DeliveryWait}
				service.WithDeliveryCheck(waiting.check)
				advanced(t, service, plan.ID)
				dueAgain(t, service, plan.ID)
			}
			products := service.catalog.(memoryCatalog)
			offering := products["step"]
			offering.Enabled = false
			products["step"] = offering
			paused := advanced(t, service, plan.ID)
			if paused.State != Paused || (paused.Steps[0].AuthorizationRef != "") != granted {
				t.Fatalf("paused plan = %+v", paused)
			}
			offering.Enabled = true
			products["step"] = offering
			judge := drop(t, service)
			if _, err := service.Resume(ctx, ResumeCommand{OwnerID: "owner", PlanID: plan.ID, ExpectedPlanVersion: paused.Version, ExpectedOfferingRevision: "v1"}); err != nil {
				t.Fatal(err)
			}
			submitted(t, service, gateway, judge, plan.ID, 1)
		})
	}
}
