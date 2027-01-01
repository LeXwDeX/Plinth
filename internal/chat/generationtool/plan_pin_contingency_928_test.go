package generationtool_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #928: a plan continuation pins a capability to the service its steps name.
// A capability only the contingencies name used to be pinned to the first
// contingency, so a candidate group's second provider (#922 gives each
// provider its own contingency) was run on the first provider's service.
// Contingencies that name different services pin nothing; the plan still
// keeps the step inside the approved services through budget.Plan.Allows.
//
// The plan is stored directly, so its contingencies name text-to-3d, which the
// plan tool itself refuses (contingencies are processing capabilities only).
// It stands in for a processing capability whose tool declares
// model_argument in a custom Catalog, the only shape that reads this pin: the
// shipped Catalog runs rigging through process_model, which never reads it.
func TestPlanContinuationPinsAContingencyOnlyCapabilityToOneService(t *testing.T) {
	t.Parallel()
	const (
		offeringA = "vendor-a/default/text-to-3d"
		offeringB = "vendor-b/default/text-to-3d"
		offeringC = "vendor-c/default/text-to-3d" // never in the plan
	)
	contingency := func(id string, offering string) budget.PlanContingency {
		return budget.PlanContingency{ID: id, Trigger: []string{"skin"}, Step: budget.PlanStep{
			Capability: "text-to-3d", OfferingID: offering, Purpose: "repair", Estimate: budget.Legacy(7)}}
	}
	step := func(offering string) budget.PlanStep {
		return budget.PlanStep{Capability: "text-to-3d", OfferingID: offering, Purpose: "主体", Estimate: budget.Legacy(7)}
	}
	cases := []struct {
		name          string
		steps         []budget.PlanStep
		contingencies []budget.PlanContingency
		defaultID     string
		model         string // the model the Agent names; empty names none
		want          string // the Offering the call runs; empty when the plan waits for a person
	}{
		{name: "two services in contingencies pin nothing: the default runs, not the first service",
			steps:         []budget.PlanStep{step("")},
			contingencies: []budget.PlanContingency{contingency("repair", offeringA), contingency("repair@"+offeringB, offeringB)},
			defaultID:     offeringB, want: offeringB},
		{name: "two services in contingencies: a call that follows no pin and no model still needs the plan",
			steps:         []budget.PlanStep{step("")},
			contingencies: []budget.PlanContingency{contingency("repair", offeringA), contingency("repair@"+offeringB, offeringB)},
			defaultID:     offeringC, want: ""},
		{name: "two services in contingencies: the Agent's model on the first service runs there without a card",
			steps:         []budget.PlanStep{step("")},
			contingencies: []budget.PlanContingency{contingency("repair", offeringA), contingency("repair@"+offeringB, offeringB)},
			defaultID:     offeringC, model: "model-a", want: offeringA},
		{name: "two services in contingencies: the Agent's model on the second service runs there without a card",
			steps:         []budget.PlanStep{step("")},
			contingencies: []budget.PlanContingency{contingency("repair", offeringA), contingency("repair@"+offeringB, offeringB)},
			defaultID:     offeringC, model: "model-b", want: offeringB},
		{name: "one service in contingencies stays pinned",
			steps:         []budget.PlanStep{step("")},
			contingencies: []budget.PlanContingency{contingency("repair", offeringA), contingency("again", offeringA)},
			defaultID:     offeringB, want: offeringA},
		{name: "a step that pins a service wins over the contingencies",
			steps:         []budget.PlanStep{step(offeringA)},
			contingencies: []budget.PlanContingency{contingency("repair", offeringB), contingency("again", offeringC)},
			defaultID:     offeringB, want: offeringA},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo, err := sqlitetest.Open(filepath.Join(t.TempDir(), "plan-pin-928.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.Close() })
			now := time.Now().UTC()
			if _, err := repo.CreateSession(ctx, chat.Session{ID: "session-a", OwnerID: "owner-a", OwnerName: "Owner",
				Title: "test", CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := repo.StartTurn(ctx, "owner-a",
				chat.Message{ID: "user-a", SessionID: "session-a", Role: "user", Content: "go", CreatedAt: now},
				chat.Message{ID: "turn-a", SessionID: "session-a", Role: "assistant", Content: "pending", CreatedAt: now},
				chat.Event{SessionID: "session-a", Data: map[string]any{"type": "message.created"}, CreatedAt: now},
				chat.Stream{SessionID: "session-a", Status: "active"},
				chat.Turn{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
					State: "running", CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			application := product.Application()
			var tool catalog.ChatToolSchema
			for _, candidate := range application.Chat.Tools {
				if candidate.Name == "create_model_3d" {
					tool = candidate
				}
			}
			if tool.Name == "" {
				t.Fatal("create_model_3d missing")
			}
			tool.IdempotencyKeyTemplate = "agent:{session_id}:{call_id}"
			var offerings []generation.Offering
			for _, spec := range []struct{ id, model string }{
				{offeringA, "model-a"}, {offeringB, "model-b"}, {offeringC, "model-c"}} {
				offerings = append(offerings, generation.Offering{ID: generation.OfferingID(spec.id), Revision: "rev-a",
					ModelID: spec.model, ProviderID: "vendor", Capability: generation.TextTo3D,
					Domain: generation.DomainModel3D, Enabled: true, Default: spec.id == tc.defaultID,
					Timeout: time.Second, EstimatedCredits: 7,
					Parameters: []generation.Parameter{{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt}}})
			}
			gateway := &grantGateway{fakeGateway: &fakeGateway{offerings: offerings}, repo: repo}
			var manual, known []string
			for _, capability := range application.Chat.ApprovalPolicy.ManualApprovalCapabilities {
				manual = append(manual, string(capability))
			}
			for _, capability := range application.Capabilities {
				known = append(known, string(capability.ID))
			}
			grants := &executiongrant.Service{
				Grants: repo, Prepared: repo, Budgets: repo, Modes: sessionMode{mode: "budget"},
				Policy: approvalpolicy.New(application.Chat.ApprovalPolicy.DefaultMode, application.Chat.ApprovalPolicy.Modes, manual, known),
			}
			executor, err := generationtool.New(generationtool.Config{
				Gateway: gateway, References: &fakeReferences{}, Operations: repo, Grants: grants,
				Chat: application.Chat, TaskStates: application.TaskStates,
				StopRequested: func(context.Context, string, string, string) (bool, error) { return false, nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			stored, err := repo.CreateProductionBudget(ctx, budget.ProductionBudget{
				ID: "pb-928", OwnerID: "owner-a", SessionID: "session-a",
				Plan: budget.Plan{Title: "制作计划", Steps: tc.steps, Contingencies: tc.contingencies},
				// The limit covers every quote, so the plan's services alone decide the approval.
				Limits: []budget.Amount{budget.Legacy(100)}, State: budget.StatePending, CreatedAt: now,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := repo.DecideProductionBudget(ctx, "owner-a", stored.ID, "human-a", true, now.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			arguments := `{"prompt":"go"}`
			if tc.model != "" {
				arguments = `{"prompt":"go","model":"` + tc.model + `"}`
			}
			command := chat.ToolCommand{
				OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Tool: tool,
				Options: chat.TurnOptions{PlanContinuation: stored.ID},
				Call:    agents.ToolCall{ID: "call-a", Name: tool.Name, Arguments: []byte(arguments)},
			}
			result := executeBudgetCall(t, executor, command, "call-a")
			content := budgetContent(t, result)
			if tc.want == "" {
				if !result.NoSubmission || gateway.submitCount != 0 || content[tool.ResultFields.Reason] != budget.ReasonOffPlan {
					t.Fatalf("a step no plan service covers must wait for a person: %+v reasons=%v submits=%d",
						result, content, gateway.submitCount)
				}
				return
			}
			if result.Suspend || result.NoSubmission || gateway.submitCount != 1 {
				t.Fatalf("the planned step waited: %+v reasons=%v submits=%d", result, content, gateway.submitCount)
			}
			if executed := executedOffering(t, repo, "call-a"); string(executed) != tc.want {
				t.Fatalf("executed offering = %q, want %q", executed, tc.want)
			}
			if content[tool.ResultFields.Approval] != "policy" {
				t.Fatalf("approval = %v, want policy: no off-plan card", content[tool.ResultFields.Approval])
			}
		})
	}
}
