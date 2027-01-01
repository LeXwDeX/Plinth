package processing

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

func checkpointPause(t *testing.T) (*Service, *memoryStore, *gatewayFake, Plan) {
	t.Helper()
	service, store, gateway, plan := checkpointFixture(t)
	return service, store, gateway, pausedAtCheckpoint(t, service, store, gateway, plan.ID)
}

func pausedAtCheckpoint(t *testing.T, service *Service, store *memoryStore, gateway *gatewayFake, id string) Plan {
	t.Helper()
	if err := advanceApproved(context.Background(), service); err != nil {
		t.Fatal(err)
	}
	succeedTask(gateway, "step-1")
	if err := advanceApproved(context.Background(), service); err != nil {
		t.Fatal(err)
	}
	paused := store.plans[id]
	if paused.State != Paused || paused.Failure != ReasonCheckpointFailed || len(gateway.commands) != 1 {
		t.Fatalf("fixture = %+v, commands = %d", paused, len(gateway.commands))
	}
	return frozenAt(paused)
}

// #1490: a plan that a failed check stopped before a paid step can be ended,
// also while that step's service is off. The step that ran keeps its result and
// nothing is submitted afterwards.
func TestAPlanStoppedAtACheckpointEnds1490(t *testing.T) {
	ctx := context.Background()
	service, store, gateway, paused := checkpointPause(t)
	products := service.catalog.(memoryCatalog)
	rigging := products["rigging"]
	off := rigging
	off.Enabled = false
	products["rigging"] = off
	ended, err := endNow(service, paused)
	if err != nil || ended.State != Failed || ended.Failure != ReasonEnded {
		t.Fatalf("ended = %+v, %v", ended, err)
	}
	first, next := ended.Steps[0], ended.Steps[1]
	if first.State != Succeeded || first.Failure != "" || first.TaskID != "step-1" || first.Checkpoint.State != CheckpointFailed ||
		next.State != Failed || next.Failure != ReasonEnded || next.Retryable || next.Resumable || next.AuthorizationRef != "" {
		t.Fatalf("steps = %+v", ended.Steps)
	}
	products["rigging"] = rigging
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	if got := store.plans[paused.ID]; got.State != Failed || len(gateway.commands) != 1 {
		t.Fatalf("plan = %+v, commands = %d", got, len(gateway.commands))
	}
	if _, err := endNow(service, paused); !errors.Is(err, ErrConflict) {
		t.Fatalf("second click = %v", err)
	}
	if _, err := service.Retry(ctx, RetryCommand{OwnerID: "owner", PlanID: paused.ID, ExpectedPlanVersion: ended.Version,
		ExpectedOfferingRevision: "v1"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry of an ended plan = %v", err)
	}
	if _, err := service.Revise(ctx, ReviseCommand{OwnerID: "owner", SessionID: "session", PlanID: paused.ID, ExpectedPlanVersion: ended.Version,
		Operation: OperationWaiveCheckpoint, StepIndex: 0, Reason: "x"}); err == nil || len(gateway.commands) != 1 {
		t.Fatal("an ended plan was revised")
	}
}

// A later step that may have been submitted is never ended as if it had not run.
func TestAPlanStoppedAtACheckpointDoesNotEndOverPaidWork1490(t *testing.T) {
	for name, arrive := range map[string]func(*gatewayFake, *Step){
		"its Task is known": func(_ *gatewayFake, step *Step) { step.State, step.TaskID = Running, "paid" },
		"its key has a Task": func(gateway *gatewayFake, step *Step) {
			gateway.tasks["paid"] = generation.Task{ID: "paid", OwnerID: "owner"}
			gateway.byKey[step.IdempotencyKey] = "paid"
		},
		"its outcome is unknown": func(_ *gatewayFake, step *Step) { step.SubmissionUncertain = true },
		"it was approved":        func(_ *gatewayFake, step *Step) { step.AuthorizationRef = "grant" },
		"its key cannot be read": func(gateway *gatewayFake, _ *Step) { gateway.lookupError = errors.New("database is busy") },
	} {
		t.Run(name, func(t *testing.T) {
			service, store, gateway, paused := checkpointPause(t)
			paused.Steps[1].IdempotencyKey = "later-key"
			arrive(gateway, &paused.Steps[1])
			store.plans[paused.ID] = frozenAt(paused)
			if _, err := endNow(service, paused); !errors.Is(err, ErrReconcileUndetermined) {
				t.Fatalf("err = %v", err)
			}
			if stored := store.plans[paused.ID]; stored.State != Paused || stored.Version != paused.Version || len(gateway.commands) != 1 {
				t.Fatalf("stored = %+v, commands = %d", stored, len(gateway.commands))
			}
		})
	}
}

// Nothing is left to end after the last step: the free continue completes it.
func TestAPlanWhoseLastStepFailedItsCheckIsNotEnded1490(t *testing.T) {
	service, store, gateway, plan := singleStepCheckpointFixture(t)
	paused := pausedAtCheckpoint(t, service, store, gateway, plan.ID)
	if _, err := endNow(service, paused); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if stored := store.plans[plan.ID]; stored.State != Paused || stored.Version != paused.Version {
		t.Fatalf("stored = %+v", stored)
	}
}
