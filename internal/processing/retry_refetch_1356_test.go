package processing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var (
	refetchRuns1356      = generation.RefetchEligibility{Eligible: true, RefetchTaskID: "refetch", RefetchState: generation.TaskRunning}
	refetchDelivered1356 = generation.RefetchEligibility{Reason: generation.RefetchDelivered, RefetchTaskID: "refetch", RefetchState: generation.TaskSucceeded}
	refetchEnded1356     = generation.RefetchEligibility{Eligible: true, FailedRefetches: 1}
)

func (gateway *gatewayFake) refetch1356(id generation.TaskID, view generation.RefetchEligibility) {
	gateway.refetches = map[generation.TaskID]generation.RefetchEligibility{id: view}
}

func retry1356(service *Service, plan Plan) (Plan, error) {
	return service.Retry(context.Background(), RetryCommand{OwnerID: "owner", PlanID: plan.ID, ExpectedPlanVersion: plan.Version, ExpectedOfferingRevision: "v1"})
}

func shown1356(t *testing.T, service *Service, plan Plan) Plan {
	t.Helper()
	shown, err := service.Get(context.Background(), "owner", plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	return shown
}

// A plan's retry follows the free refetch of its failed step: refused with the
// reason while it runs and once it delivered, offered again when it failed.
func TestPlanRetryFollowsTheFreeRefetch1356(t *testing.T) {
	service, gateway, failed := failedOldPlan(t, true)
	for _, held := range []struct {
		view   generation.RefetchEligibility
		reason string
		err    error
	}{{refetchRuns1356, ReasonRetryRefetching, ErrRetryRefetching}, {refetchDelivered1356, ReasonRetryDelivered, ErrRetryDelivered}} {
		gateway.refetch1356("step-1", held.view)
		plan := shown1356(t, service, failed)
		if plan.State != Failed || plan.Failure != held.reason || plan.Steps[0].Failure != held.reason || plan.Steps[0].Retryable {
			t.Fatalf("shown = %+v", plan)
		}
		if _, err := retry1356(service, failed); !errors.Is(err, held.err) || !errors.Is(err, ErrConflict) {
			t.Fatalf("retry = %v, want %v", err, held.err)
		}
		if _, err := service.Revise(context.Background(), ReviseCommand{OwnerID: "owner", SessionID: "session", PlanID: failed.ID,
			ExpectedPlanVersion: failed.Version, Operation: OperationRetry, Reason: "again"}); !errors.Is(err, held.err) {
			t.Fatalf("Agent retry = %v, want %v", err, held.err)
		}
	}
	// What cannot be read is not paid for.
	gateway.refetchError = errors.New("database is locked")
	if _, err := retry1356(service, failed); !errors.Is(err, gateway.refetchError) {
		t.Fatalf("retry = %v", err)
	}
	gateway.refetchError = nil
	if stored := service.store.(*memoryStore).plans[failed.ID]; stored.Version != failed.Version || len(gateway.commands) != 1 {
		t.Fatalf("a refused retry changed the plan: %+v, %d tasks", stored, len(gateway.commands))
	}
	gateway.refetch1356("step-1", refetchEnded1356)
	if plan := shown1356(t, service, failed); !plan.Steps[0].Retryable {
		t.Fatalf("shown = %+v", plan)
	}
	if _, err := retry1356(service, failed); err != nil {
		t.Fatal(err)
	}
	if err := advanceApproved(context.Background(), service); err != nil {
		t.Fatal(err)
	}
	if len(gateway.commands) != 2 {
		t.Fatalf("tasks = %d", len(gateway.commands))
	}
}

// The refetch starts after the retry was accepted, while it waits for the
// person: confirming it pays nothing until the refetch ended without a result.
func TestAWaitingPlanRetryIsHeldByALaterRefetch1356(t *testing.T) {
	ctx := context.Background()
	resume := func(service *Service, plan Plan) (Plan, error) {
		return service.Resume(ctx, ResumeCommand{OwnerID: "owner", PlanID: plan.ID, ExpectedPlanVersion: plan.Version,
			ExpectedOfferingRevision: "v1", AuthorizationRef: "test-human-approved"})
	}
	service, gateway, failed := failedOldPlan(t, true)
	if _, err := retry1356(service, failed); err != nil {
		t.Fatal(err)
	}
	if err := service.advanceAll(ctx); err != nil {
		t.Fatal(err)
	}
	store := service.store.(*memoryStore)
	waiting := store.plans[failed.ID]
	if waiting.Failure != ReasonConsentRequired {
		t.Fatalf("fixture = %+v", waiting)
	}
	gateway.refetch1356("step-1", refetchRuns1356)
	if plan := shown1356(t, service, waiting); plan.State != Paused || plan.Failure != ReasonRetryRefetching || plan.Steps[0].Resumable {
		t.Fatalf("shown = %+v", plan)
	}
	if _, err := resume(service, waiting); !errors.Is(err, ErrRetryRefetching) {
		t.Fatalf("resume = %v", err)
	}
	gateway.refetch1356("step-1", refetchDelivered1356)
	if plan := shown1356(t, service, waiting); plan.State != Failed || plan.Failure != ReasonRetryDelivered || plan.Steps[0].TaskID != "step-1" {
		t.Fatalf("shown = %+v", plan)
	}
	if _, err := resume(service, waiting); !errors.Is(err, ErrRetryDelivered) {
		t.Fatalf("resume = %v", err)
	}
	gateway.refetch1356("step-1", refetchEnded1356)
	confirmed, err := resume(service, waiting)
	if err != nil {
		t.Fatal(err)
	}

	// Confirmed, but another refetch started before the submission.
	gateway.refetch1356("step-1", refetchRuns1356)
	if err := service.advanceAll(ctx); err != nil {
		t.Fatal(err)
	}
	queued := store.plans[confirmed.ID]
	if queued.State != Pending || queued.Steps[0].QueuedUntil == nil || len(gateway.commands) != 1 {
		t.Fatalf("queued = %+v, %d tasks", queued, len(gateway.commands))
	}
	queued.Steps[0].QueuedUntil = nil
	store.plans[queued.ID] = queued
	gateway.refetch1356("step-1", refetchDelivered1356)
	if err := service.advanceAll(ctx); err != nil {
		t.Fatal(err)
	}
	ended := store.plans[queued.ID]
	if ended.State != Failed || ended.Steps[0].TaskID != "step-1" || ended.Steps[0].AuthorizationRef != "" || len(gateway.commands) != 1 {
		t.Fatalf("ended = %+v, %d tasks", ended, len(gateway.commands))
	}
	if _, err := retry1356(service, ended); !errors.Is(err, ErrRetryDelivered) {
		t.Fatalf("retry = %v", err)
	}
}

// A Task the retry already created is recovered under its key, also while a
// refetch runs: nothing is submitted twice.
func TestAnAcceptedPlanRetryIsRecoveredDuringARefetch1356(t *testing.T) {
	ctx := context.Background()
	service, gateway, failed := failedOldPlan(t, true)
	if _, err := retry1356(service, failed); err != nil {
		t.Fatal(err)
	}
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	store := service.store.(*memoryStore)
	plan := store.plans[failed.ID]
	created := plan.Steps[0].TaskID
	task := gateway.tasks[created]
	task.Offering, _ = service.catalog.Get("retexture")
	task.Input = gateway.prepared[plan.Steps[0].PreparedInputID].NormalizedInput
	gateway.tasks[created] = task
	// The response of the submission was lost.
	plan.State, plan.Steps[0].State, plan.Steps[0].TaskID = Pending, Pending, ""
	store.plans[plan.ID] = plan
	gateway.refetch1356("step-1", refetchRuns1356)
	if err := service.advanceAll(ctx); err != nil {
		t.Fatal(err)
	}
	if plan := store.plans[plan.ID]; created == "" || plan.Steps[0].TaskID != created || len(gateway.commands) != 2 {
		t.Fatalf("plan = %+v, %d tasks", plan, len(gateway.commands))
	}
}

// The Agent's declared repair of a failed step is paid in its place, so it
// waits for the refetch too.
func TestThePaidRepairOfAFailedStepWaitsForItsRefetch1356(t *testing.T) {
	service, gateway, failed := failedOldPlan(t, true)
	contingency := budget.PlanContingency{ID: "again", Trigger: []string{"task_failed"},
		Step: budget.PlanStep{Capability: "retexture", OfferingID: "retexture", Estimate: budget.Legacy(15)}}
	insert := func() error {
		_, err := service.Revise(context.Background(), ReviseCommand{OwnerID: "owner", SessionID: "session", PlanID: failed.ID,
			ExpectedPlanVersion: failed.Version, Operation: OperationInsert, ContingencyID: "again", Contingency: &contingency,
			Parameters: json.RawMessage(`{}`), Reason: "repair"})
		return err
	}
	gateway.refetch1356("step-1", refetchRuns1356)
	if err := insert(); !errors.Is(err, ErrRetryRefetching) {
		t.Fatalf("insert = %v", err)
	}
	gateway.refetch1356("step-1", refetchEnded1356)
	if err := insert(); err != nil {
		t.Fatal(err)
	}
}

// The refetch starts after the repair was inserted: the repair waits for it as
// an accepted retry does, and is not paid once the result came for free.
func TestAnInsertedRepairIsHeldByALaterRefetch1356(t *testing.T) {
	ctx := context.Background()
	service, gateway, failed := failedOldPlan(t, true)
	contingency := budget.PlanContingency{ID: "again", Trigger: []string{"task_failed"},
		Step: budget.PlanStep{Capability: "retexture", OfferingID: "retexture", Estimate: budget.Legacy(15)}}
	if _, err := service.Revise(ctx, ReviseCommand{OwnerID: "owner", SessionID: "session", PlanID: failed.ID,
		ExpectedPlanVersion: failed.Version, Operation: OperationInsert, ContingencyID: "again", Contingency: &contingency,
		Parameters: json.RawMessage(`{}`), Reason: "repair"}); err != nil {
		t.Fatal(err)
	}
	store := service.store.(*memoryStore)
	gateway.refetch1356("step-1", refetchRuns1356)
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	queued := store.plans[failed.ID]
	if queued.State != Pending || queued.Steps[1].QueuedUntil == nil || len(gateway.commands) != 1 {
		t.Fatalf("queued = %+v, %d tasks", queued, len(gateway.commands))
	}
	queued.Steps[1].QueuedUntil = nil
	store.plans[queued.ID] = queued
	gateway.refetch1356("step-1", refetchDelivered1356)
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	if plan := shown1356(t, service, failed); plan.State != Failed || plan.Failure != ReasonRetryDelivered || len(gateway.commands) != 1 {
		t.Fatalf("shown = %+v, %d tasks", plan, len(gateway.commands))
	}
}

// A retry held before it is prepared is still unstarted. The Agent cannot
// replace it to pay for the step while, or after, its result came for free.
func TestAHeldPlanRetryIsNotReplaced1356(t *testing.T) {
	ctx := context.Background()
	service, gateway, failed := failedOldPlan(t, true)
	retried, err := retry1356(service, failed)
	if err != nil {
		t.Fatal(err)
	}
	replace := func() error {
		_, err := service.Revise(ctx, ReviseCommand{OwnerID: "owner", SessionID: "session", PlanID: retried.ID,
			ExpectedPlanVersion: retried.Version, Operation: OperationReplace, Parameters: json.RawMessage(`{}`), Reason: "another way"})
		return err
	}
	gateway.refetch1356("step-1", refetchRuns1356)
	if err := replace(); !errors.Is(err, ErrRetryRefetching) {
		t.Fatalf("replace = %v", err)
	}
	gateway.refetch1356("step-1", refetchDelivered1356)
	if err := replace(); !errors.Is(err, ErrRetryDelivered) {
		t.Fatalf("replace = %v", err)
	}
	gateway.refetch1356("step-1", refetchEnded1356)
	if err := replace(); err != nil {
		t.Fatal(err)
	}
	// Another refetch starts after the replacement: the new step waits as well.
	gateway.refetch1356("step-1", refetchRuns1356)
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	if plan := service.store.(*memoryStore).plans[failed.ID]; plan.Steps[0].QueuedUntil == nil || len(gateway.commands) != 1 {
		t.Fatalf("replaced = %+v, %d tasks", plan, len(gateway.commands))
	}
}
