package generationtool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

func reviseCommand(arguments string) chat.ToolCommand {
	return chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-revise",
		Call: agents.ToolCall{ID: "revise-call", Name: "revise_processing_plan", Arguments: []byte(arguments)}}
}

func TestReviseProcessingPlanSkipsAnUnstartedStep(t *testing.T) {
	t.Parallel()
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	arguments := `{"plan_id":"` + plan.ID + `","expected_plan_version":` +
		jsonNumber(plan.Version) + `,"operation":"skip","step_index":2,"reason":"用户不需要动画"}`
	result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(arguments))
	if err != nil {
		t.Fatal(err)
	}
	var content map[string]any
	if json.Unmarshal([]byte(result.AgentContent), &content) != nil {
		t.Fatalf("result = %s", result.AgentContent)
	}
	if content["success"] != true || content["message"] == "" {
		t.Fatalf("revision result = %v", content)
	}
	revised := h.get(plan.ID)
	if revised.Steps[2].State != "SKIPPED" || revised.Steps[2].RevisionOperation != "skip" ||
		revised.Steps[2].RevisionReason != "用户不需要动画" {
		t.Fatalf("revised step = %+v", revised.Steps[2])
	}
}

// #1495: a revision that puts a step on a model over its limit is refused with the
// reason the plan tool gives, not only as an invalid revision.
func TestReviseProcessingPlanSaysWhyTheSourceIsRefused1495(t *testing.T) {
	t.Parallel()
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	const reason = "来源模型有 400000 个三角面，超过上限"
	h.gateway.inputErr = &generation.Error{Code: generation.ErrInvalidInput, Operation: "validate_provider_input", Detail: reason,
		UserFacing: true, Cause: generation.ErrSourceOverLimit}
	// Without the remesh the rig works on the plan's own model.
	result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(`{"plan_id":"`+plan.ID+`","expected_plan_version":`+
		jsonNumber(plan.Version)+`,"operation":"skip","step_index":0,"reason":"不减面"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Error, reason) || !strings.Contains(result.AgentContent, reason) {
		t.Fatalf("refusal = %q %s", result.Error, result.AgentContent)
	}
	if kept := h.get(plan.ID); kept.Steps[0].State != processing.Pending {
		t.Fatalf("refused revision changed the plan: %+v", kept.Steps[0])
	}
}

func TestReviseProcessingPlanRefusesStaleAndUnsupportedRequests(t *testing.T) {
	t.Parallel()
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	cases := map[string]string{
		"unknown plan":  `{"plan_id":"missing","expected_plan_version":1,"operation":"skip","step_index":0,"reason":"x"}`,
		"stale version": `{"plan_id":"` + plan.ID + `","expected_plan_version":99,"operation":"skip","step_index":2,"reason":"x"}`,
		"insert without an approved contingency": `{"plan_id":"` + plan.ID + `","expected_plan_version":` +
			jsonNumber(plan.Version) + `,"operation":"insert","step_index":0,"contingency_id":"pivot","parameters":{},"reason":"x"}`,
		"reason required": `{"plan_id":"` + plan.ID + `","expected_plan_version":` +
			jsonNumber(plan.Version) + `,"operation":"skip","step_index":2,"reason":" "}`,
	}
	for name, arguments := range cases {
		result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(arguments))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if result.Error == "" {
			t.Fatalf("%s accepted: %+v", name, result)
		}
	}
}

// #521: a revision without a reason is refused with the Schema's own
// reason_required text, the declaration that names why, and not with the
// generic invalid-arguments wording that says nothing about the missing reason.
func TestReviseProcessingPlanWithoutAReasonUsesTheDeclaredRefusal(t *testing.T) {
	t.Parallel()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	want := loaded.Application().Chat.Processing.Failures.ReasonRequired
	if want == "" {
		t.Fatal("the default Catalog declares no reason_required text")
	}
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	for _, reason := range []string{` "reason":" "`, ` "reason":""`} {
		arguments := `{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) +
			`,"operation":"skip","step_index":2,` + reason + `}`
		result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(arguments))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.AgentContent, want) {
			t.Fatalf("reason %q refusal = %s, want the declared text %q", reason, result.AgentContent, want)
		}
	}
	// A call that omits the field is the same mistake.
	omitted := `{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) +
		`,"operation":"skip","step_index":2}`
	result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(omitted))
	if err != nil || !strings.Contains(result.AgentContent, want) {
		t.Fatalf("omitted reason refusal = %s %v", result.AgentContent, err)
	}
	if revised := h.get(plan.ID); revised.Steps[2].State == "SKIPPED" {
		t.Fatal("a revision without a reason was applied")
	}
}

func TestReviseProcessingPlanRefusesAnUnstartedStepWithFrozenInput(t *testing.T) {
	t.Parallel()
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	// Simulate a prepared step: replace/skip may not move it.
	stored, err := h.processingHarness.gateway.repo.GetProcessingPlan(context.Background(), "owner-a", plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.Steps[2].PreparedInputID = "prepared-1"
	stored.Steps[2].AuthorizationRef = "grant-1"
	if err := h.processingHarness.gateway.repo.SaveProcessingPlan(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	plan.Version = stored.Version
	arguments := `{"plan_id":"` + plan.ID + `","expected_plan_version":` +
		jsonNumber(plan.Version) + `,"operation":"skip","step_index":2,"reason":"x"}`
	result, _ := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(arguments))
	if !strings.Contains(result.AgentContent, `"success":false`) {
		t.Fatalf("skip with frozen input = %+v", result)
	}
}

// #251 fix: a frozen step is refused with the Schema text that says which
// steps may move, not the generic "the plan changed" advice.
func TestReviseProcessingPlanMapsAStartedStepToItsDeclaredText(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	h.tick() // auto-approve and submit the first step
	current := h.get(plan.ID)
	arguments := `{"plan_id":"` + plan.ID + `","expected_plan_version":` +
		jsonNumber(current.Version) + `,"operation":"replace","step_index":0,"reason":"替换已开始的步骤"}`
	result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(arguments))
	if err != nil {
		t.Fatal(err)
	}
	text := h.tool("plan_model_processing").Processing.Messages.RevisionNotStarted
	if text == "" || !strings.Contains(result.AgentContent, text) || result.Error != text {
		t.Fatalf("started-step refusal = %+v, want %q", result, text)
	}
}

// #518: a step whose credit-metered Task failed after the upstream may have
// charged reads like the task view (TaskFailureReport): the person decides and
// no retry is offered, not "contact admin, retryable".
func TestProcessingPlanAttributesAChargedStepFailureLikeTheTaskView(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", true)
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	h.tick()
	h.tick() // remesh succeeds; rigging accepted
	plan = h.get(plan.ID)
	failed := h.gateway.tasks[plan.Steps[1].TaskID]
	failed.State = generation.TaskFailed
	failed.Offering.CreditsMetered = true
	failed.Failure = &generation.Failure{Class: generation.FailureIntegrity, Retryable: true}
	h.gateway.tasks[failed.ID] = failed
	h.tick()
	h.tick()
	if stopped := h.get(plan.ID); stopped.State != processing.Failed {
		t.Fatalf("plan after charged failure = %s/%s", stopped.State, stopped.Failure)
	}
	want, _ := generationtool.TaskFailureReport(h.app.Chat, failed)
	if want.Action != generation.ActionAskUser || want.Retryable || !want.UserDecisionRequired {
		t.Fatalf("fixture is not a charged failure: %+v", want)
	}
	result, err := h.executor.Execute(context.Background(), h.command(agentPlanArguments), nil)
	if err != nil {
		t.Fatal(err)
	}
	detail, _ := h.content(result)["failure_detail"].(map[string]any)
	if detail == nil || detail["step_index"] != float64(1) || detail["category"] != string(want.Category) ||
		detail["next_action"] != "ask_user" || detail["retryable"] != false || detail["user_decision_required"] != true {
		t.Fatalf("plan failure detail = %v, want the task view's %+v", detail, want)
	}
}

// #251 fix: an ambiguous retry may already have been charged; the Schema says
// the person decides, and the result marks user_decision_required.
func TestReviseProcessingPlanMarksAnAmbiguousRetryForThePerson(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", true)
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	h.tick()
	h.tick() // remesh succeeds; rigging accepted
	plan = h.get(plan.ID)
	failed := h.gateway.tasks[plan.Steps[1].TaskID]
	failed.State = generation.TaskFailed
	failed.Failure = &generation.Failure{Class: generation.FailureInternal, Ambiguous: true}
	h.gateway.tasks[failed.ID] = failed
	h.tick()
	h.tick()
	stopped := h.get(plan.ID)
	if stopped.State != processing.Failed {
		t.Fatalf("plan after ambiguous failure = %s/%s", stopped.State, stopped.Failure)
	}
	submissions := len(h.gateway.commands)
	arguments := `{"plan_id":"` + plan.ID + `","expected_plan_version":` +
		jsonNumber(stopped.Version) + `,"operation":"retry","step_index":1,"reason":"重试可能已扣费"}`
	result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(arguments))
	if err != nil {
		t.Fatal(err)
	}
	var content map[string]any
	if json.Unmarshal([]byte(result.AgentContent), &content) != nil {
		t.Fatalf("result = %s", result.AgentContent)
	}
	text := h.tool("plan_model_processing").Processing.Messages.RevisionRetryPerson
	if text == "" || content["error"] != text || content["user_decision_required"] != true || content["next_action"] != "ask_user" {
		t.Fatalf("ambiguous retry refusal = %v, want %q", content, text)
	}
	if !result.NotFailure || result.Failed {
		// #832: the person decides whether to charge again; not a failed step.
		t.Fatalf("the decision for the person counts as a failure: %+v", result)
	}
	if len(h.gateway.commands) != submissions {
		t.Fatal("an ambiguous retry submitted paid work")
	}
	if after := h.get(plan.ID); after.State != processing.Failed || after.Version != stopped.Version {
		t.Fatalf("refused retry mutated the plan: %+v", after)
	}
}

func jsonNumber(value int64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

// #1356: the Agent's retry of a step whose result is, or was, fetched again for
// free is refused with the reason, and reading the plan says the same.
func TestReviseProcessingPlanDoesNotRetryDuringAFreeRefetch1356(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", false)
	messages := h.tool("plan_model_processing").Processing.Messages
	refuseRetryDuringARefetch1356(t, h, messages.StepRefetching, messages.StepDelivered)
}

// A custom Catalog written before the two texts existed: the refusal is still
// one the Schema declares.
func TestReviseProcessingPlanRefusesARefetchedStepWithAnOlderCatalog1356(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", false)
	messages := &h.tool("plan_model_processing").Processing.Messages
	messages.StepRefetching, messages.StepDelivered = "", ""
	actions := h.app.Chat.Processing.Failures.Actions
	refuseRetryDuringARefetch1356(t, h, actions[string(generation.ActionRetryLater)], actions[string(generation.ActionAskUser)])
}

// A historical Catalog declares no processing failure texts at all: the refusal
// and the plan still give the reason, not an empty message.
func TestReviseProcessingPlanNamesTheRefetchWithAHistoricalCatalog1356(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for reason, view := range map[string]generation.RefetchEligibility{
		processing.ReasonRetryRefetching: {Eligible: true, RefetchTaskID: "refetch", RefetchState: generation.TaskRunning},
		processing.ReasonRetryDelivered:  {Reason: generation.RefetchDelivered, RefetchTaskID: "refetch", RefetchState: generation.TaskSucceeded},
	} {
		h := newAgentPlanHarness(t, "auto", false)
		messages := &h.tool("plan_model_processing").Processing.Messages
		messages.StepRefetching, messages.StepDelivered = "", ""
		clear(h.app.Chat.Processing.Failures.Actions)
		_, plan := h.propose(agentPlanArguments)
		h.tick()
		failed := h.gateway.tasks[h.get(plan.ID).Steps[0].TaskID]
		failed.State, failed.Failure = generation.TaskFailed, &generation.Failure{Class: generation.FailureIntegrity}
		h.gateway.tasks[failed.ID] = failed
		h.tick()
		h.gateway.refetches = map[generation.TaskID]generation.RefetchEligibility{failed.ID: view}
		result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(`{"plan_id":"`+plan.ID+`","expected_plan_version":`+
			jsonNumber(h.get(plan.ID).Version)+`,"operation":"retry","step_index":0,"reason":"重试"}`))
		if err != nil || !strings.Contains(result.Error, "fetched again for free") {
			t.Fatalf("%s: retry = %+v %v", reason, result, err)
		}
		read, err := h.executor.Execute(context.Background(), h.command(agentPlanArguments), nil)
		if err != nil || h.content(read)["message"] != result.Error {
			t.Fatalf("%s: plan = %s %v", reason, read.AgentContent, err)
		}
	}
}

func refuseRetryDuringARefetch1356(t *testing.T, h *agentPlanHarness, refetching, delivered string) {
	t.Helper()
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	plan = h.get(plan.ID)
	failed := h.gateway.tasks[plan.Steps[0].TaskID]
	failed.State = generation.TaskFailed
	failed.Failure = &generation.Failure{Class: generation.FailureIntegrity}
	h.gateway.tasks[failed.ID] = failed
	h.tick()
	stopped := h.get(plan.ID)
	if stopped.State != processing.Failed {
		t.Fatalf("plan = %s/%s", stopped.State, stopped.Failure)
	}
	submissions := len(h.gateway.commands)
	for text, view := range map[string]generation.RefetchEligibility{
		refetching: {Eligible: true, RefetchTaskID: "refetch", RefetchState: generation.TaskRunning},
		delivered:  {Reason: generation.RefetchDelivered, RefetchTaskID: "refetch", RefetchState: generation.TaskSucceeded},
	} {
		h.gateway.refetches = map[generation.TaskID]generation.RefetchEligibility{failed.ID: view}
		result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(`{"plan_id":"`+plan.ID+`","expected_plan_version":`+
			jsonNumber(stopped.Version)+`,"operation":"retry","step_index":0,"reason":"重试"}`))
		if err != nil || text == "" || result.Error != text || !result.NoSubmission {
			t.Fatalf("retry = %+v %v, want %q", result, err, text)
		}
		read, err := h.executor.Execute(context.Background(), h.command(agentPlanArguments), nil)
		if err != nil || h.content(read)["message"] != text {
			t.Fatalf("plan = %s %v, want %q", read.AgentContent, err, text)
		}
	}
	if len(h.gateway.commands) != submissions {
		t.Fatal("a refused retry submitted paid work")
	}
}

// The repair inserted for a failed step is held by that step's free refetch:
// the failure detail is the repair's, not the one the replaced step keeps.
func TestProcessingPlanReportsAHeldRepairNotTheStepItReplaced1356(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	plan = h.get(plan.ID)
	failed := h.gateway.tasks[plan.Steps[0].TaskID]
	failed.State = generation.TaskFailed
	failed.Failure = &generation.Failure{Class: generation.FailureIntegrity}
	h.gateway.tasks[failed.ID] = failed
	h.tick()
	repo := h.processingHarness.gateway.repo
	stored, err := repo.GetProcessingPlan(context.Background(), "owner-a", plan.ID)
	if err != nil || stored.State != processing.Failed {
		t.Fatalf("plan = %+v %v", stored, err)
	}
	// As holdRetry leaves an inserted repair once the refetch delivered.
	repair := stored.Steps[0]
	repair.RevisionOperation = processing.OperationInsert
	stored.Steps[0].State = processing.Skipped
	stored.Steps[1] = repair
	if err := repo.SaveProcessingPlan(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	h.gateway.refetches = map[generation.TaskID]generation.RefetchEligibility{
		failed.ID: {Reason: generation.RefetchDelivered, RefetchTaskID: "refetch", RefetchState: generation.TaskSucceeded}}
	read, err := h.executor.Execute(context.Background(), h.command(agentPlanArguments), nil)
	if err != nil {
		t.Fatal(err)
	}
	detail, _ := h.content(read)["failure_detail"].(map[string]any)
	if detail["code"] != processing.ReasonRetryDelivered || detail["step_index"] != float64(1) ||
		detail["next_action"] != string(generation.ActionAskUser) || detail["user_decision_required"] != true {
		t.Fatalf("failure detail = %v", detail)
	}
}

// #1358: a retry whose price moved waits for the person, so the Agent is told
// that, not that the plan continues.
func TestReviseProcessingPlanSaysARepricedRetryWaits1358(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	h := newAgentPlanHarness(t, "auto", false)
	_, plan := h.propose(agentPlanArguments)
	h.tick()
	failed := h.gateway.tasks[h.get(plan.ID).Steps[0].TaskID]
	failed.State, failed.Failure = generation.TaskFailed, &generation.Failure{Class: generation.FailureIntegrity}
	h.gateway.tasks[failed.ID] = failed
	h.tick()
	repo := h.processingHarness.gateway.repo
	stored, err := repo.GetProcessingPlan(context.Background(), "owner-a", plan.ID)
	if err != nil || stored.State != processing.Failed {
		t.Fatalf("plan = %+v %v", stored, err)
	}
	// Frozen at a price the Catalog no longer has, under the same revision.
	quote := *stored.Steps[0].NativeQuote
	quote.BaseAmount, quote.TotalAmount = "12", "12"
	stored.Steps[0].NativeQuote = &quote
	if err := repo.SaveProcessingPlan(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(`{"plan_id":"`+plan.ID+`","expected_plan_version":`+
		jsonNumber(h.get(plan.ID).Version)+`,"operation":"retry","step_index":0,"reason":"重试"}`))
	if err != nil {
		t.Fatal(err)
	}
	content := h.content(result)
	want := h.tool("plan_model_processing").Processing.Plan.WaitingContent
	if content["state"] != processing.Paused || content["failure"] != processing.ReasonOfferingChanged || content["message"] != want {
		t.Fatalf("repriced retry = %v, want %q", content, want)
	}
}
