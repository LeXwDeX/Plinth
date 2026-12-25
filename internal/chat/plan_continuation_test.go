package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/project"
)

// continuationPlanStore holds the session's current plan and the stored plan
// the continuation reads its proposing turn from.
type continuationPlanStore struct {
	promptBudgetStore
	production budget.ProductionBudget
}

func (store continuationPlanStore) GetBudget(_ context.Context, _ string, budgetID string) (budget.ProductionBudget, error) {
	if budgetID != store.production.ID {
		return budget.ProductionBudget{}, budget.ErrNotFound
	}
	return store.production, nil
}

type continuationRig struct {
	service  *chat.Service
	schema   catalog.ChatSchema
	store    *continuationPlanStore
	session  chat.Session
	proposer chat.Message
	brief    chat.ProductionBrief
}

// newContinuationRig is a session whose Agent turn proposed an approved plan
// pb_1, with a brief and an explicit 3D model frozen by the service.
func newContinuationRig(t *testing.T) continuationRig {
	t.Helper()
	ctx := context.Background()
	shipped, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	schema := configuredChatSchema(t)
	schema.ApprovalPolicy = shipped.Application().Chat.ApprovalPolicy
	repository := newMemoryChatRepository()
	service := newChatServiceWith(t, repository, nil)
	store := &continuationPlanStore{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget:    schema.ApprovalPolicy.Budget,
		Offerings: func() []generation.Offering { return nil },
		Store:     planStoreView{store},
	})
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetExplicitModel3D(ctx, "owner-a", session.ID, "rodin-gen-2.5"); err != nil {
		t.Fatal(err)
	}
	brief := chat.ProductionBrief{"purpose": json.RawMessage(`"game_prop"`)}
	if _, _, err := repository.ReplaceSessionBrief(ctx, "owner-a", session.ID, nil, brief); err != nil {
		t.Fatal(err)
	}
	proposer, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "做一个骑士",
		Options: chat.TurnOptions{CreativeDomain: "model-3d", AIModel: "tripo-3d",
			DomainModels: map[string]string{"model-3d": "tripo-3d"}, Locale: "en"}})
	if err != nil {
		t.Fatal(err)
	}
	store.production = budget.ProductionBudget{ID: "pb_1", OwnerID: "owner-a", SessionID: session.ID,
		MessageID: proposer.ID, State: budget.StateActive, Limits: []budget.Amount{budget.Legacy(40)},
		Plan: budget.Plan{Title: "骑士", Steps: []budget.PlanStep{{Capability: "text-to-3d", Purpose: "主体", Estimate: budget.Legacy(30)}}}}
	store.summary = budget.SummaryOf(store.production, nil)
	store.found = true
	return continuationRig{service: service, schema: schema, store: store, session: session, proposer: proposer, brief: brief}
}

// planStoreView serves the rig's current store state to the service.
type planStoreView struct{ store *continuationPlanStore }

func (view planStoreView) CreateProductionPlan(ctx context.Context, owner, session, key, message, call string,
	plan budget.Plan, limits []budget.Amount) (budget.ProductionBudget, error) {
	return view.store.CreateProductionPlan(ctx, owner, session, key, message, call, plan, limits)
}

func (view planStoreView) BudgetSummary(ctx context.Context, owner, session string) (budget.Summary, bool, error) {
	return view.store.BudgetSummary(ctx, owner, session)
}

func (view planStoreView) PendingBudgets(ctx context.Context, owner, session string) ([]budget.ProductionBudget, error) {
	return view.store.PendingBudgets(ctx, owner, session)
}

func (view planStoreView) GetBudget(ctx context.Context, owner, budgetID string) (budget.ProductionBudget, error) {
	return view.store.GetBudget(ctx, owner, budgetID)
}

// #134: approving a plan starts an ordinary turn that runs it. The service
// freezes the brief and the model lock as for any turn, carries over the
// proposing turn's workspace choices and locale, and marks the turn with the
// plan; only the session's active plan continues.
func TestApprovedPlanStartsAnOrdinaryContinuationTurn(t *testing.T) {
	ctx := context.Background()
	rig := newContinuationRig(t)
	assistant, options, err := rig.service.StartPlanContinuation(ctx, "owner-a", rig.session.ID, "pb_1", "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := rig.service.GetTurn(ctx, "owner-a", rig.session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	frozen := turn.Options
	if frozen.PlanContinuation != "pb_1" || options.PlanContinuation != "pb_1" ||
		frozen.CreativeDomain != "model-3d" || frozen.AIModel != "tripo-3d" || frozen.DomainModels["model-3d"] != "tripo-3d" ||
		frozen.Locale != "en" || frozen.ExplicitModel3D != "rodin-gen-2.5" || !reflect.DeepEqual(frozen.ProductionBrief, rig.brief) {
		t.Fatalf("continuation turn options = %+v (scheduled %+v)", frozen, options)
	}
	messages, err := rig.service.ListMessages(ctx, "owner-a", rig.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(rig.schema.ApprovalPolicy.Budget.Continuation.Message, "{title}", "骑士")
	if len(messages) < 2 || messages[len(messages)-2].Content != want || messages[len(messages)-1].ID != assistant.ID {
		t.Fatalf("continuation messages = %+v, want the go-ahead %q", messages, want)
	}

	// Only the session's active plan continues.
	if _, _, err := rig.service.StartPlanContinuation(ctx, "owner-a", rig.session.ID, "pb_other", ""); !errors.Is(err, chat.ErrPlanNotActive) {
		t.Fatalf("another plan: %v", err)
	}
	rig.store.summary.State = budget.StateExhausted
	if _, _, err := rig.service.StartPlanContinuation(ctx, "owner-a", rig.session.ID, "pb_1", ""); !errors.Is(err, chat.ErrPlanNotActive) {
		t.Fatalf("exhausted plan: %v", err)
	}
	if _, _, err := (&chat.Service{}).StartPlanContinuation(ctx, "owner-a", rig.session.ID, "pb_1", ""); !errors.Is(err, chat.ErrProductionPlanUnavailable) {
		t.Fatalf("deployment without plans: %v", err)
	}
}

// The continuation's request carries the Schema's continuation text after the
// go-ahead, so the Agent runs the plan instead of waiting to be told; an
// ordinary turn never does, whatever the caller puts in its options.
func TestPlanContinuationTurnTellsTheAgentToRunThePlan(t *testing.T) {
	ctx := context.Background()
	rig := newContinuationRig(t)
	agentTemplate := rig.schema.ApprovalPolicy.Budget.Continuation.AgentTemplate
	lastUser := func(t *testing.T, assistantID string, options chat.TurnOptions) string {
		t.Helper()
		agent := &scriptedAgent{responses: []agents.Completion{{Content: "ok"}}}
		orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
			Service: rig.service, Schema: rig.schema, Model: "m", Agent: agent, Tools: &scopeToolExecutor{},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := orchestrator.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: rig.session.ID,
			AssistantMessageID: assistantID, Options: options}); err != nil {
			t.Fatal(err)
		}
		if len(agent.requests) == 0 {
			t.Fatal("the Agent was never called")
		}
		request := agent.requests[0]
		for index := len(request.Messages) - 1; index >= 0; index-- {
			message := request.Messages[index]
			if message.Role != rig.schema.Roles.User {
				continue
			}
			text := message.Content
			for _, part := range message.Parts {
				text += part.Text
			}
			return text
		}
		t.Fatal("no user message in the request")
		return ""
	}

	// The proposing turn is ordinary, even when the caller claims a plan.
	if text := lastUser(t, rig.proposer.ID, chat.TurnOptions{PlanContinuation: "pb_1"}); strings.Contains(text, agentTemplate) {
		t.Fatalf("an ordinary turn read the continuation text: %q", text)
	}
	assistant, options, err := rig.service.StartPlanContinuation(ctx, "owner-a", rig.session.ID, "pb_1", "")
	if err != nil {
		t.Fatal(err)
	}
	// The scheduler may hand Process only part of the options; the mark is the turn's.
	options.PlanContinuation = ""
	text := lastUser(t, assistant.ID, options)
	if !strings.Contains(text, "骑士") || !strings.Contains(text, agentTemplate) {
		t.Fatalf("continuation request user message = %q", text)
	}
}

// #1360: a production-list item waits for the plan its turn proposed; the turn
// that runs the approved plan is still the item's, so the Agent can report it.
func TestPlanContinuationOfAListItemKeepsTheItem1360(t *testing.T) {
	ctx := context.Background()
	repository := newItemTurnRepository()
	service := newItemTurnService(t, itemTurnRunsWith(workingItemTurnItem()), repository)
	shipped, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	proposer, _, err := service.StartItemTurn(ctx, itemTurnInput("继续"))
	if err != nil {
		t.Fatal(err)
	}
	store := &continuationPlanStore{production: budget.ProductionBudget{ID: "pb_1", OwnerID: itemTurnOwnerID,
		SessionID: itemTurnSessionID, MessageID: proposer.ID, State: budget.StateActive}}
	store.summary, store.found = budget.SummaryOf(store.production, nil), true
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget:    shipped.Application().Chat.ApprovalPolicy.Budget,
		Offerings: func() []generation.Offering { return nil },
		Store:     planStoreView{store},
	})
	assistant, _, err := service.StartPlanContinuation(ctx, itemTurnOwnerID, itemTurnSessionID, "pb_1", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, itemTurnOwnerID, itemTurnSessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Options.PlanContinuation != "pb_1" || turn.Options.AssetListItemID != itemTurnItemID ||
		!reflect.DeepEqual(turn.Options.AssetListReferences, workingItemTurnItem().References) {
		t.Fatalf("continuation options = %+v; want the plan and the item", turn.Options)
	}
	messages := repository.messages[itemTurnSessionID]
	if goAhead := messages[len(messages)-2]; goAhead.ServerGenerated {
		t.Fatalf("go-ahead = %+v; want the person's approval to count as theirs", goAhead)
	}
}

// missingItemReferences resolves the item's references except the deleted ones,
// which read the way the asset store and the Task module report them.
type missingItemReferences struct {
	itemTurnAttachments
	gone map[string]error
}

func (refs *missingItemReferences) ItemReferenceAttachments(
	_ context.Context, _ string, references []project.Reference,
) ([]chat.Attachment, error) {
	var found []chat.Attachment
	for _, reference := range references {
		if err := refs.gone[reference.AssetID+reference.InputAssetID]; err != nil {
			return nil, err
		}
		found = append(found, chat.Attachment{Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload,
			AssetID: reference.AssetID + reference.InputAssetID, URL: "/configured/" + reference.AssetID + reference.InputAssetID})
	}
	return found, nil
}

// #1430: a reference picture deleted before the plan was approved does not stop
// the continuation, nor the item's own next turn: the turn starts with the
// pictures that are left and its message says, in the approver's language, that
// some are gone and what to do. A store that cannot answer still fails it.
func TestAListItemContinuesWithoutItsDeletedReferences1430(t *testing.T) {
	ctx := context.Background()
	shipped, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(shipped.Application())
	if err != nil {
		t.Fatal(err)
	}
	item := workingItemTurnItem()
	item.References = []project.Reference{{TaskID: "task-1", AssetID: "asset-1"}, {InputAssetID: "input-1"}, {InputAssetID: "input-2"}}
	resolver := &missingItemReferences{gone: map[string]error{}}
	repository := newItemTurnRepository()
	service := newItemTurnServiceWith(t, itemTurnRunsWith(item), repository, resolver)
	proposer, _, err := service.StartItemTurn(ctx, itemTurnInput("继续"))
	if err != nil {
		t.Fatal(err)
	}
	store := &continuationPlanStore{production: budget.ProductionBudget{ID: "pb_1", OwnerID: itemTurnOwnerID,
		SessionID: itemTurnSessionID, MessageID: proposer.ID, State: budget.StateActive}}
	store.summary, store.found = budget.SummaryOf(store.production, nil), true
	service.SetProductionPlans(chat.ProductionPlanPolicy{Budget: shipped.Application().Chat.ApprovalPolicy.Budget,
		Offerings: func() []generation.Offering { return nil }, Store: planStoreView{store}})
	service.SetProductionPlanLocalizer(texts.Text)
	continuePlan := func(locale string) (chat.Message, error) {
		message, _, err := service.StartPlanContinuation(ctx, itemTurnOwnerID, itemTurnSessionID, "pb_1", locale)
		return message, err
	}

	resolver.gone["input-2"] = errors.New("database is locked")
	if _, err := continuePlan(""); err == nil {
		t.Fatal("an unreadable store passed for a deleted picture")
	}
	resolver.gone["input-2"] = &generation.Error{Code: generation.ErrNotFound}
	resolver.gone["asset-1"] = chat.ErrAttachmentRejected
	for name, start := range map[string]func() (chat.Message, error){
		"参考图已被删除":      func() (chat.Message, error) { return continuePlan("zh-CN") },
		"were deleted": func() (chat.Message, error) { return continuePlan("en") },
		"有 2 张": func() (chat.Message, error) {
			m, _, err := service.StartItemTurn(ctx, itemTurnInput("继续"))
			return m, err
		},
	} {
		assistant, err := start()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		turn, err := service.GetTurn(ctx, itemTurnOwnerID, itemTurnSessionID, assistant.ID)
		if err != nil {
			t.Fatal(err)
		}
		if turn.Options.AssetListItemID != itemTurnItemID || len(turn.Options.Selection) != 1 ||
			turn.Options.Selection[0].AssetID != "input-1" {
			t.Fatalf("%s: options = %+v; want the item with the picture that is left", name, turn.Options)
		}
		messages := repository.messages[itemTurnSessionID]
		if text := messages[len(messages)-2].Content; !strings.Contains(text, name) || strings.Contains(text, "{count}") {
			t.Fatalf("message = %q; want it to say %q", text, name)
		}
	}
}
