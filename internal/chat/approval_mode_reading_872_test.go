package chat_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/agentscope"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #872: the blocks of one system prompt that depend on the approval mode (the
// approval block, the candidates block) share one reading of the mode, and the
// candidates block follows the current mode alone, whether or not the session
// already holds a plan.

const (
	candidatesBlockHead = "候选：只有用户明确要求制作计划时才用"
	systemPromptMarker  = "Plinth 是多模型创作平台"
)

// togglingRepository flips the stored approval mode between budget and auto
// after every session read once armed, which is a person switching the mode
// again and again while the prompt is being assembled.
type togglingRepository struct {
	*memoryChatRepository
	mu    sync.Mutex
	armed bool
}

func (repository *togglingRepository) arm() {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	repository.armed = true
}

func (repository *togglingRepository) Session(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (chat.Session, bool, error) {
	session, found, err := repository.memoryChatRepository.Session(ctx, ownerID, sessionID)
	repository.mu.Lock()
	armed := repository.armed
	repository.mu.Unlock()
	if armed && found && err == nil {
		next := approvalpolicy.ModeBudget
		if session.ApprovalMode == approvalpolicy.ModeBudget {
			next = approvalpolicy.ModeAuto
		}
		_, _, _ = repository.memoryChatRepository.SetSessionApprovalMode(ctx, ownerID, sessionID, next)
	}
	return session, found, err
}

// hookAgent records like scriptedAgent and runs a hook right after each
// streamed request has been handed to the model.
type hookAgent struct {
	*scriptedAgent
	afterRequest func(count int)
}

func (agent *hookAgent) Stream(
	ctx context.Context,
	request agents.Request,
	emit func(agents.Delta) error,
) (agents.Completion, error) {
	completion, err := agent.scriptedAgent.Stream(ctx, request, emit)
	if agent.afterRequest != nil {
		agent.scriptedAgent.mu.Lock()
		count := len(agent.scriptedAgent.requests)
		agent.scriptedAgent.mu.Unlock()
		agent.afterRequest(count)
	}
	return completion, err
}

type readingRig struct {
	repository   *togglingRepository
	service      *chat.Service
	orchestrator *chat.Orchestrator
	agent        *hookAgent
	sessionID    string
}

func activePlanSummary() *budget.Summary {
	tripo := budget.Amount{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 200000000}
	return &budget.Summary{
		ID: "pb_872", State: budget.StateActive,
		Units: []budget.UnitBudget{budget.NewUnitBudget(tripo, 120000000, 30000000)},
		Plan: budget.Plan{Title: "骑士", Steps: []budget.PlanStep{
			{Capability: "text-to-3d", Purpose: "主体模型", Estimate: budget.Amount{
				Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 80000000}},
		}},
	}
}

func newReadingRig(t *testing.T, mode string, plan *budget.Summary, responses ...agents.Completion) *readingRig {
	t.Helper()
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	shipped := taskCatalog.Application().Chat
	schema := configuredChatSchema(t)
	schema.Agent.SystemPrompt = shipped.Agent.SystemPrompt
	schema.AgentScope = shipped.AgentScope
	schema.ApprovalPolicy = shipped.ApprovalPolicy
	schema.Candidates = shipped.Candidates
	schema.Tools = shipped.Tools
	rig := &readingRig{repository: &togglingRepository{memoryChatRepository: newMemoryChatRepository()}}
	rig.service = newChatServiceWith(t, rig.repository, func(config *chat.ServiceConfig) {
		config.AgentScope = agentscope.FromSchema(schema.AgentScope)
		config.ApprovalPolicy = approvalpolicy.New(shipped.ApprovalPolicy.DefaultMode,
			shipped.ApprovalPolicy.Modes, []string{"text-to-3d"},
			[]string{"text-to-3d", "text-to-image"})
	})
	if plan != nil {
		rig.service.SetProductionPlans(chat.ProductionPlanPolicy{
			Budget:    schema.ApprovalPolicy.Budget,
			Offerings: func() []generation.Offering { return nil },
			Store:     promptBudgetStore{summary: *plan, found: true},
		})
	}
	rig.agent = &hookAgent{scriptedAgent: &scriptedAgent{
		responses: responses,
		// The first-turn title is a Complete call; it must not eat a reply.
		completions: []agents.Completion{{Content: "t"}, {Content: "t"}, {Content: "t"}},
	}}
	rig.orchestrator, err = chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: rig.service, Schema: schema, Model: "m", Agent: rig.agent, Tools: &scopeToolExecutor{},
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := rig.service.CreateSession(context.Background(), "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	rig.sessionID = session.ID
	rig.setMode(t, mode)
	return rig
}

func (rig *readingRig) setMode(t *testing.T, mode string) {
	t.Helper()
	if _, found, err := rig.repository.memoryChatRepository.SetSessionApprovalMode(
		context.Background(), "owner-a", rig.sessionID, mode); err != nil || !found {
		t.Fatalf("set mode %q: found=%v err=%v", mode, found, err)
	}
}

// turn runs one turn of the session. armToggle arms the toggling repository
// after the turn is stored, so the flips land while the turn is processed.
func (rig *readingRig) turn(t *testing.T, armToggle bool) {
	t.Helper()
	ctx := context.Background()
	options := chat.TurnOptions{CreativeDomain: "image"}
	assistant, err := rig.service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: rig.sessionID,
		Content: "hello", Options: options})
	if err != nil {
		t.Fatal(err)
	}
	if armToggle {
		rig.repository.arm()
	}
	if err := rig.orchestrator.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: rig.sessionID,
		AssistantMessageID: assistant.ID, Options: options}); err != nil {
		t.Fatal(err)
	}
}

// systems is the system prompt of every model request of the session, in
// order; the title request carries another system prompt and is left out.
func (rig *readingRig) systems() []string {
	rig.agent.scriptedAgent.mu.Lock()
	defer rig.agent.scriptedAgent.mu.Unlock()
	var systems []string
	for _, request := range rig.agent.scriptedAgent.requests {
		if len(request.Messages) > 0 && strings.Contains(request.Messages[0].Content, systemPromptMarker) {
			systems = append(systems, request.Messages[0].Content)
		}
	}
	return systems
}

// One request, one reading: whichever way the mode flips while the prompt is
// assembled, the approval block and the candidates block of that request
// describe the same mode. Before #872 each block read the mode itself, so the
// two always disagreed here.
func TestApprovalBlocksOfOneRequestShareOneModeReading872(t *testing.T) {
	for _, start := range []string{approvalpolicy.ModeBudget, approvalpolicy.ModeAuto} {
		t.Run("starts in "+start, func(t *testing.T) {
			rig := newReadingRig(t, start, nil, agents.Completion{Content: "ok"})
			rig.turn(t, true)
			systems := rig.systems()
			if len(systems) != 1 {
				t.Fatalf("model requests = %d, want 1", len(systems))
			}
			system := systems[0]
			approve := strings.Contains(system, budgetModeLabel)
			auto := strings.Contains(system, autoModeLabel)
			if approve == auto {
				t.Fatalf("the approval block must state exactly one mode (approve=%v auto=%v): %q", approve, auto, system)
			}
			if got := strings.Contains(system, candidatesBlockHead); got != approve {
				t.Errorf("candidates block present=%v while the approval block says approve=%v", got, approve)
			}
		})
	}
}

// A switch in the middle of a turn: the request already sent keeps one
// consistent set of blocks (the follow-up round after a tool result reuses the
// system prompt of its turn), and the next turn's request reads the new mode,
// which drops the candidates block and, with it, the stored plan's facts.
func TestMidTurnApprovalSwitchTakesEffectAtTheNextRequest872(t *testing.T) {
	rig := newReadingRig(t, approvalpolicy.ModeBudget, activePlanSummary(),
		agents.Completion{ToolCalls: []agents.ToolCall{{ID: "call-1", Name: "get_task", Arguments: []byte(`{"task_id":"task-1"}`)}}},
		agents.Completion{Content: "done"},
		agents.Completion{Content: "next"},
	)
	switched := false
	rig.agent.afterRequest = func(int) {
		if !switched {
			switched = true
			rig.setMode(t, approvalpolicy.ModeAuto)
		}
	}
	rig.turn(t, false)
	rig.agent.afterRequest = nil
	rig.turn(t, false)
	systems := rig.systems()
	if len(systems) != 3 {
		t.Fatalf("model requests = %d, want 3 (a tool round, its follow-up, the next turn)", len(systems))
	}
	for index, system := range systems[:2] {
		for _, want := range []string{budgetModeLabel, candidatesBlockHead, budgetBlockHead} {
			if !strings.Contains(system, want) {
				t.Errorf("request %d lacks %q although it was assembled in approve mode", index, want)
			}
		}
		if strings.Contains(system, autoModeLabel) {
			t.Errorf("request %d mixes the switched mode into an approve prompt", index)
		}
	}
	next := systems[2]
	if !strings.Contains(next, autoModeLabel) {
		t.Errorf("the request after the switch does not state the auto mode: %q", next)
	}
	for _, unwanted := range []string{candidatesBlockHead, budgetBlockHead, budgetModeLabel} {
		if strings.Contains(next, unwanted) {
			t.Errorf("the request after the switch still carries %q", unwanted)
		}
	}
}

// A session that already holds an active plan: the candidates block depends on
// the current approval mode alone. In approve mode it stands next to the
// plan's own block; in any other mode it is gone together with the plan's
// facts (the plan is read only in approve mode); switching back restores both.
func TestCandidatesBlockFollowsTheModeWhenAPlanAlreadyExists872(t *testing.T) {
	steps := []struct {
		mode        string
		wantBlock   bool
		wantPlanFor string
	}{
		{approvalpolicy.ModeBudget, true, "计划：骑士"},
		{approvalpolicy.ModeAuto, false, ""},
		{approvalpolicy.ModeManual, false, ""},
		{approvalpolicy.ModeBudget, true, "计划：骑士"},
	}
	responses := make([]agents.Completion, len(steps))
	for index := range responses {
		responses[index] = agents.Completion{Content: "ok"}
	}
	rig := newReadingRig(t, steps[0].mode, activePlanSummary(), responses...)
	for index, step := range steps {
		if index > 0 {
			rig.setMode(t, step.mode)
		}
		rig.turn(t, false)
		system := rig.systems()[index]
		if got := strings.Contains(system, candidatesBlockHead); got != step.wantBlock {
			t.Errorf("step %d (%s): candidates block present=%v, want %v", index, step.mode, got, step.wantBlock)
		}
		if got := strings.Contains(system, budgetBlockHead); got != step.wantBlock {
			t.Errorf("step %d (%s): plan block present=%v, want %v", index, step.mode, got, step.wantBlock)
		}
		if step.wantPlanFor != "" && !strings.Contains(system, step.wantPlanFor) {
			t.Errorf("step %d (%s): the stored plan is not stated: %q", index, step.mode, system)
		}
		if step.wantBlock && !strings.Contains(system, "不要为了候选主动提议计划") {
			t.Errorf("step %d (%s): the candidates block no longer says plans are only for explicit requests", index, step.mode)
		}
	}
}
