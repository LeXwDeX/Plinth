package generationtool_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #810: a plan quotes and pins a step before the step's input exists. When the
// continuation turn carries a frozen selection mask and the pinned Offering
// cannot bind it, the step is not refused (it was, before #810's pin moved onto
// the purpose's recommendation): resolution goes on to the layers below and the
// step runs on an Offering that takes the mask. A pin that takes the mask stays.
func TestAPlanPinThatCannotBindTheMaskDoesNotRefuseTheContinuation810(t *testing.T) {
	t.Parallel()
	const (
		plainID  = "vendor/plain/image-to-image"
		maskedID = "vendor/masked/image-to-image"
		otherID  = "vendor/other-masked/image-to-image"
	)
	image := func(id, model string, mask, flagged bool) generation.Offering {
		parameters := []generation.Parameter{
			{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt},
			{Name: "reference", Type: "asset-array", Semantic: generation.SemanticReferenceImage},
		}
		if mask {
			parameters = append(parameters, generation.Parameter{Name: "mask", Type: "asset", Semantic: generation.SemanticMask})
		}
		return generation.Offering{ID: generation.OfferingID(id), Revision: "rev-a", ModelID: model, ModelName: model,
			ProviderID: "vendor", Capability: generation.ImageToImage, Domain: generation.DomainImage, Enabled: true,
			Default: flagged, Timeout: time.Second, EstimatedCredits: 7, Parameters: parameters}
	}
	for _, test := range []struct {
		name   string
		pinned string
		want   generation.OfferingID
	}{
		{name: "the pin cannot bind the mask", pinned: "plain-model", want: maskedID},
		{name: "the pin binds the mask and stays", pinned: "other-model", want: otherID},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			repo, err := sqlitetest.Open(filepath.Join(t.TempDir(), "plan-pin-fit.db"))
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
			tool := application.Chat.Tools[0]
			if tool.Name != "refine_image" || tool.SelectionMask != "bind" {
				t.Fatalf("refine_image mask declaration = %q/%q", tool.Name, tool.SelectionMask)
			}
			tool.IdempotencyKeyTemplate = "agent:{session_id}:{call_id}"
			offerings := []generation.Offering{
				image(plainID, "plain-model", false, true),
				image(maskedID, "masked-model", true, false),
				image(otherID, "other-model", true, false),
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
			planner := &chat.Service{}
			planner.SetProductionPlans(chat.ProductionPlanPolicy{
				Budget:            application.Chat.ApprovalPolicy.Budget,
				Offerings:         func() []generation.Offering { return offerings },
				OfferingAvailable: func(generation.OfferingID) bool { return true },
				Store:             grants,
				Usage:             application.Chat.Model3DUsage,
				Image2D:           application.Chat.Image2DUsage,
				Production:        application.Chat.ModelReview.Inspect.Production,
			})
			proposed, err := planner.ProposeProductionPlan(ctx, chat.ToolCommand{
				OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", FrozenIdempotencyKey: "idem-a",
				Call: agents.ToolCall{ID: "plan-call", Name: "propose_production_plan", Arguments: []byte(`{
					"title":"改图",
					"steps":[{"capability":"image-to-image","model":"` + test.pinned + `","purpose":"局部修改"}],
					"budgets":[{"unit":"legacy.credits","amount":7}]
				}`)},
			})
			if err != nil || proposed.Error != "" || !proposed.NoSubmission {
				t.Fatalf("proposal = %+v err=%v", proposed, err)
			}
			plan := storedPlan(t, repo, proposed, "owner-a")
			if len(plan.Plan.Steps) != 1 || plan.Plan.Steps[0].OfferingID == "" {
				t.Fatalf("stored plan = %+v", plan)
			}
			if _, err := repo.DecideProductionBudget(ctx, "owner-a", plan.ID, "human-a", true, now.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			command := chat.ToolCommand{
				OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Tool: tool,
				History: []chat.Message{{Role: "user", ImageURLs: []string{"upload-url"}}},
				Options: chat.TurnOptions{
					PlanContinuation:      plan.ID,
					ReferenceImageIndices: []int{1},
					SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
						BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
				},
				Call: agents.ToolCall{ID: "call-a", Name: tool.Name, Arguments: []byte(`{"prompt":"fill"}`)},
			}
			result := executeBudgetCall(t, executor, command, "call-a")
			if result.NoSubmission && gateway.submitCount == 0 && result.Error != "" && !result.NotFailure {
				t.Fatalf("the continuation was refused instead of moving to an Offering that binds the mask: %+v", result)
			}
			if executed := executedOffering(t, repo, "call-a"); executed != test.want {
				t.Fatalf("executed offering = %q, want %q (plan pinned %q)", executed, test.want, plan.Plan.Steps[0].OfferingID)
			}
		})
	}
}
