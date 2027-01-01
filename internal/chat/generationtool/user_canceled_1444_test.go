package generationtool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func content1444(t *testing.T, result chat.ToolResult) map[string]any {
	t.Helper()
	var content map[string]any
	if err := json.Unmarshal([]byte(result.AgentContent), &content); err != nil {
		t.Fatalf("content %q: %v", result.AgentContent, err)
	}
	return content
}

// guarded1444 gives the harness's grants the guard of the App.
func guarded1444(t *testing.T) (*uploadedHarness, func(call string) chat.ToolResult) {
	t.Helper()
	h := newUploadedHarness(t)
	h.config.Grants.CanceledTurn = generationtool.CanceledTurnGuard(h.repo.TurnUserCanceled, h.product.Get)
	return h, func(call string) chat.ToolResult {
		t.Helper()
		command := h.command
		command.Call.ID = call
		result, err := h.executor.Execute(context.Background(), command, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
}

func (h *uploadedHarness) work1444(t *testing.T) {
	t.Helper()
	if _, err := h.kernel.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: "test-1444", BatchSize: 10, Concurrency: 1}); err != nil {
		t.Fatal(err)
	}
}

// #1444, over the real kernel and database in an automatic session: once the
// person stopped a Task of the turn, a paid call submits nothing and reaches no
// provider; a Task submitted before goes on; a call the policy approved before
// the cancellation is held too, also after a restart; the next message submits.
func TestAutomaticTurnHoldsPaidCallsAfterThePersonCanceled1444(t *testing.T) {
	t.Parallel()
	h, call := guarded1444(t)
	ctx := context.Background()
	first, parallel := call("first"), call("parallel")
	if !first.AwaitTask || !parallel.AwaitTask {
		t.Fatalf("submissions = %+v, %+v", first, parallel)
	}
	for range 5 { // The kernel may take one Task a round.
		h.work1444(t)
	}
	starts := len(h.provider.requests)
	if starts != 2 {
		t.Fatalf("provider starts = %d", starts)
	}
	if _, err := h.kernel.Cancel(ctx, "owner-a", generation.TaskID(first.TaskID)); err != nil {
		t.Fatal(err)
	}
	held := func(name string, result chat.ToolResult) {
		t.Helper()
		hold := h.config.Chat.Agent.UserCanceledTexts().Hold
		content := content1444(t, result)
		if !result.NoSubmission || !result.NotFailure || result.TaskID != "" || result.Error != hold ||
			content["submitted"] != false || content["user_decision_required"] != true {
			t.Fatalf("%s = %+v", name, result)
		}
		h.work1444(t)
		if h.kernel.submits != 2 || h.count(t, "generation_tasks") != 2 || len(h.provider.requests) != starts {
			t.Fatalf("%s submitted: %d submits, %d tasks, %d starts", name, h.kernel.submits, h.count(t, "generation_tasks"), len(h.provider.requests))
		}
	}
	held("another call", call("again"))

	repo, err := sqlitetest.Open(h.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	restarted := h.config
	grants := *h.config.Grants
	grants.Grants, grants.Prepared = repo, repo
	grants.CanceledTurn = generationtool.CanceledTurnGuard(repo.TurnUserCanceled, h.product.Get)
	restarted.Grants, restarted.Operations, restarted.Harness, restarted.StopRequested = &grants, repo, repo, repo.TurnStopRequested
	if h.executor, err = generationtool.New(restarted); err != nil {
		t.Fatal(err)
	}
	held("a call after the restart", call("after restart"))

	if result := call("parallel"); result.TaskID != parallel.TaskID || result.Error != "" {
		t.Fatalf("the parallel Task = %+v", result)
	}
	if task, err := h.kernel.Get(ctx, "owner-a", generation.TaskID(parallel.TaskID)); err != nil || task.State == generation.TaskCanceled {
		t.Fatalf("the parallel Task = %s, %v", task.State, err)
	}

	if err := h.repo.UpdateTurnState(ctx, h.command.AssistantMessageID, "done", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	next, err := h.chat.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: h.command.SessionID, Content: "go on"})
	if err != nil {
		t.Fatal(err)
	}
	h.command.AssistantMessageID = next.ID
	if result := call("next message"); result.TaskID == "" || h.kernel.submits != 3 {
		t.Fatalf("the next message = %+v, %d submits", result, h.kernel.submits)
	}
}

// A call that the policy approved, and that waited for admission or a restart
// when the person canceled, is held at the last step before its submission.
func TestApprovedButUnsubmittedCallIsHeld1444(t *testing.T) {
	t.Parallel()
	h, call := guarded1444(t)
	first := call("first")
	canceled := false
	real := h.config.Grants.CanceledTurn
	h.config.Grants.CanceledTurn = func(ctx context.Context, owner, session, turn, offering string) (bool, error) {
		held, err := real(ctx, owner, session, turn, offering)
		// The policy's own look is the second one: cancel right behind it.
		if !canceled && err == nil && !held && h.kernel.prepares == 2 && h.count(t, "agent_generation_operations") == 2 {
			canceled = true
			_, err = h.kernel.Cancel(ctx, "owner-a", generation.TaskID(first.TaskID))
		}
		return held, err
	}
	if result := call("racing"); !canceled || !result.NoSubmission || h.kernel.submits != 1 {
		t.Fatalf("canceled=%t result=%+v submits=%d", canceled, result, h.kernel.submits)
	}
}

// Only paid steps are held, and one that has its card anyway keeps it.
func TestCanceledTurnLeavesFreeStepsAndCardsAlone1444(t *testing.T) {
	t.Parallel()
	stopped := func(context.Context, string, string, string) (bool, error) { return true, nil }
	for name, tc := range map[string]struct {
		mode    string
		change  func(*generation.Offering)
		submits int
		held    bool
	}{
		"paid": {"auto", func(*generation.Offering) {}, 0, true},
		"free": {"auto", func(o *generation.Offering) { o.EstimatedCredits, o.Cost = 0, &schema.CostDeclaration{} }, 1, false},
		"priced zero": {"auto", func(o *generation.Offering) {
			o.CreditsMetered = true
			o.NativePricing = &schema.NativePricing{BaseAmount: "0"}
		}, 1, false},
		"has its card": {"manual", func(*generation.Offering) {}, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			var service *executiongrant.Service
			executor, command, gateway, _ := policyHarnessConfigured(t, sessionMode{mode: tc.mode}, "refine_image", "text-to-image",
				func(s *executiongrant.Service) { service = s })
			tc.change(&gateway.offerings[0])
			service.CanceledTurn = generationtool.CanceledTurnGuard(stopped, func(generation.OfferingID) (generation.Offering, bool) { return gateway.offerings[0], true })
			result, err := executor.Execute(context.Background(), command, nil)
			if err != nil || gateway.submitCount != tc.submits || strings.Contains(result.AgentContent, "用户刚取消") != tc.held {
				t.Fatalf("result = %+v, %v; submits = %d", result, err, gateway.submitCount)
			}
		})
	}
}

// The result of a stopped Task says who stopped it and what it cost, with no
// refusal, advice or retry; one the provider ended reads as before.
func TestCanceledTaskResultNamesThePersonAndTheCharge1444(t *testing.T) {
	t.Parallel()
	h, call := guarded1444(t)
	texts := h.config.Chat.Agent.UserCanceledTexts()
	first := call("first")
	set := func(failure generation.Failure) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(failure)
		if _, err := h.db.Exec(`UPDATE generation_tasks SET state='CANCELED', failure_json=? WHERE id=?`, string(raw), first.TaskID); err != nil {
			t.Fatal(err)
		}
		return content1444(t, call("first"))
	}
	for charge, text := range map[generation.UserCancellation]string{
		generation.UserCanceledUncharged: texts.Uncharged, generation.UserCanceledMayBeCharged: texts.MayCharge, generation.UserCanceledCharged: texts.Charged,
	} {
		content := set(generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUserMayCharge, UserCancellation: charge})
		if content[h.command.Tool.ResultFields.Error] != text || content["canceled_by_user"] != true || content["charge"] != string(charge) ||
			content["next_action"] != "ask_user" || content["retryable"] != false {
			t.Errorf("%s = %v", charge, content)
		}
		for _, key := range []string{"failure_advice", "advice", "category", "failure_category", "failure_class"} {
			if content[key] != nil {
				t.Errorf("%s states %s: %v", charge, key, content[key])
			}
		}
	}
	if _, err := h.db.Exec(`UPDATE generation_tasks SET failure_json='{"class":"rejected"}' WHERE id=?`, first.TaskID); err != nil {
		t.Fatal(err)
	}
	command := h.command
	command.Call.ID = "first"
	result, err := h.executor.Execute(context.Background(), command, nil)
	content := content1444(t, result)
	if err == nil || content["canceled_by_user"] != nil || strings.Contains(result.AgentContent, "用户自己取消") || content["failure_category"] == nil {
		t.Errorf("provider canceled = %v, %v", content, err)
	}
}

// A plan view gives the same text for a step the person stopped, and neither a
// new plan nor a revision sets paid steps going in that turn.
func TestProcessingPlanAfterThePersonCanceled1444(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	plan = h.get(plan.ID)
	stopped := h.gateway.tasks[plan.Steps[0].TaskID]
	stopped.State = generation.TaskCanceled
	stopped.Failure = &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUserMayCharge, UserCancellation: generation.UserCanceledCharged}
	h.gateway.tasks[stopped.ID] = stopped
	h.tick()
	if plan = h.get(plan.ID); plan.State != processing.Failed && plan.State != processing.Paused {
		t.Fatalf("plan = %s", plan.State)
	}
	texts := h.app.Chat.Agent.UserCanceledTexts()
	result, err := h.executor.Execute(context.Background(), h.command(agentPlanArguments), nil)
	if err != nil {
		t.Fatal(err)
	}
	detail, _ := h.content(result)["failure_detail"].(map[string]any)
	if raw, _ := json.Marshal(detail); detail["category"] != "canceled_by_user" || detail["retryable"] != false || !strings.Contains(string(raw), "供应商已扣费") {
		t.Fatalf("failure detail = %v", detail)
	}

	h.grants.CanceledTurn = func(context.Context, string, string, string, string) (bool, error) { return true, nil }
	retry := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) + `,"operation":"retry","step_index":0,"reason":"again"}`)
	result, err = h.executor.ReviseProcessingPlan(context.Background(), retry)
	if err != nil || result.Error != texts.Hold || h.get(plan.ID).Version != plan.Version {
		t.Fatalf("retry = %+v, %v", result, err)
	}
	again := h.command(agentPlanArguments)
	again.Call.ID = "plan-again"
	result, err = h.executor.Execute(context.Background(), again, nil)
	if err != nil || result.Error != texts.Hold || !result.NoSubmission {
		t.Fatalf("new plan = %+v, %v", result, err)
	}
	h.grants.CanceledTurn = nil
	result, err = h.executor.Execute(context.Background(), again, nil)
	if err != nil || result.Error != "" {
		t.Fatalf("without the cancellation = %+v, %v", result, err)
	}
}

// In the approve mode a step the capability list leaves to a person runs without
// a card once the approved production plan names it, so it is held too; without
// such a plan it keeps its card.
func TestProcessingPlanCoveredByTheProductionPlanIsHeld1444(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mode    string
		planned bool
		held    bool
	}{
		"planned":     {"budget", true, true},
		"no plan":     {"budget", false, false},
		"strict mode": {"manual", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newAgentPlanHarness(t, tc.mode, true)
			repo := h.processingHarness.gateway.repo
			h.grants.Budgets = repo
			if tc.planned {
				createActiveBudgetPlan(t, repo, "pb-1444", 100, "remesh", "rigging", "animation")
			}
			h.grants.CanceledTurn = func(context.Context, string, string, string, string) (bool, error) { return true, nil }
			result, err := h.executor.Execute(context.Background(), h.command(agentPlanArguments), nil)
			if held := result.Error == h.app.Chat.Agent.UserCanceledTexts().Hold; err != nil || held != tc.held || !held && result.Error != "" {
				t.Fatalf("result = %+v, %v", result, err)
			}
		})
	}
}
