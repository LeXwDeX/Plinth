package chat_test

// #1201: the active-turn registration is keyed by the assistant message ID, so
// a woken turn's new run would lose its registration if it registered before
// the deferred unregister of its previous run. The queued mark rules that out:
// a worker releases it only after Process has returned, and every way back
// into the queue needs it. These tests hold the previous run exactly between
// its consent wait and its unregister, with a second worker free.

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// unwindGate is a worker context that stops the first run to cancel its own
// context with its consent wait registered. Canceling a derived context looks
// up its parent through Value with context's private *int key, on the
// goroutine that cancels; Process cancels before it unregisters the turn.
type unwindGate struct {
	context.Context
	suspended func() bool
	once      sync.Once
	held      chan struct{}
	release   chan struct{}
}

func (gate *unwindGate) Value(key any) any {
	if _, lookup := key.(*int); lookup && gate.suspended() {
		gate.once.Do(func() {
			close(gate.held)
			<-gate.release
		})
	}
	return gate.Context.Value(key)
}

// overlapTool suspends the turn on its first run and reports each later run,
// which then waits until it is interrupted.
type overlapTool struct {
	mu          sync.Mutex
	runs        int
	resumed     chan struct{}
	interrupted chan struct{}
}

func (tool *overlapTool) Execute(ctx context.Context, _ chat.ToolCommand, _ func(chat.ToolObservation) error) (chat.ToolResult, error) {
	tool.mu.Lock()
	tool.runs++
	first := tool.runs == 1
	tool.mu.Unlock()
	if first {
		return chat.ToolResult{Suspend: true}, nil
	}
	tool.resumed <- struct{}{}
	<-ctx.Done()
	tool.interrupted <- struct{}{}
	return chat.ToolResult{}, ctx.Err()
}

func (tool *overlapTool) count() int {
	tool.mu.Lock()
	defer tool.mu.Unlock()
	return tool.runs
}

type overlapRig struct {
	service      *chat.Service
	orchestrator *chat.Orchestrator
	agent        *scriptedSuspendAgent
	tool         *overlapTool
	command      chat.ProcessTurn
	release      func()
}

func receive(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out: %s", what)
	}
}

// newOverlapRig returns with the turn suspended and its first run held before
// it unregisters.
func newOverlapRig(t *testing.T) *overlapRig {
	t.Helper()
	service := newChatService(t, newMemoryChatRepository())
	schema := suspendSchema(t)
	schema.Agent.ConsentWaitTimeoutSeconds = 600
	agent := &scriptedSuspendAgent{initial: agents.Completion{ToolCalls: []agents.ToolCall{{
		ID: "call-consent", Name: "wait_for_approval", Arguments: json.RawMessage(`{}`),
	}}}}
	tool := &overlapTool{resumed: make(chan struct{}, 8), interrupted: make(chan struct{}, 8)}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{Service: service, Schema: schema,
		Model: "configured-model", Agent: agent, Tools: tool})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	gate := &unwindGate{Context: ctx, held: make(chan struct{}), release: make(chan struct{}),
		suspended: func() bool { return orchestrator.PendingConsentWaits() == 1 }}
	release := sync.OnceFunc(func() { close(gate.release) })
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() { orchestrator.RunWorkerForTest(gate) })
	}
	t.Cleanup(func() {
		release()
		cancel()
		workers.Wait()
	})
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	command := chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID,
		AssistantMessageID: startTurnFor(t, service, "owner-a", session.ID, "wait")}
	if err := orchestrator.Schedule(ctx, command); err != nil {
		t.Fatal(err)
	}
	receive(t, gate.held, "the first run never reached its unwinding")
	return &overlapRig{service: service, orchestrator: orchestrator, agent: agent,
		tool: tool, command: command, release: release}
}

// requireNotRequeued checks that the wake gave up on the held run: it put its
// wait back for a retry instead of starting a second run beside the first.
func (rig *overlapRig) requireNotRequeued(t *testing.T) {
	t.Helper()
	if waits, runs := rig.orchestrator.PendingConsentWaits(), rig.tool.count(); waits != 1 || runs != 1 {
		t.Fatalf("the turn was queued again before its previous run returned: waits=%d tool runs=%d", waits, runs)
	}
}

func (rig *overlapRig) requireStopped(t *testing.T) {
	t.Helper()
	waitFor(t, func() bool {
		active, err := rig.service.HasActiveTurn(context.Background(), rig.command.OwnerID, rig.command.SessionID)
		return err == nil && !active
	})
	turn, err := rig.service.GetTurn(context.Background(), rig.command.OwnerID, rig.command.SessionID, rig.command.AssistantMessageID)
	if err != nil || !turn.StopRequested || rig.agent.streamsCount() != 1 {
		t.Fatalf("turn after the stop = %+v, model calls=%d, %v", turn, rig.agent.streamsCount(), err)
	}
}

func TestWokenTurnRegistersAfterItsPreviousRunLeft1201(t *testing.T) {
	rig := newOverlapRig(t)
	if !rig.orchestrator.ResumeConsentWait(rig.command.OwnerID, rig.command.SessionID) {
		t.Fatal("the decision found no wait")
	}
	rig.requireNotRequeued(t)
	rig.release()
	receive(t, rig.tool.resumed, "the woken turn never ran its tool")
	// The new run is registered: a stop interrupts its tool at once.
	if stopped, err := rig.orchestrator.CancelTurn(context.Background(), rig.command.OwnerID, rig.command.SessionID); err != nil || !stopped {
		t.Fatalf("CancelTurn = %v, %v", stopped, err)
	}
	receive(t, rig.tool.interrupted, "the stop did not reach the woken run")
	rig.requireStopped(t)
	if runs := rig.tool.count(); runs != 2 {
		t.Fatalf("tool runs = %d, want the suspended one and the woken one", runs)
	}
}

func TestStopWhilePreviousRunUnwindsRunsNothingMore1201(t *testing.T) {
	rig := newOverlapRig(t)
	if stopped, err := rig.orchestrator.CancelTurn(context.Background(), rig.command.OwnerID, rig.command.SessionID); err != nil || !stopped {
		t.Fatalf("CancelTurn = %v, %v", stopped, err)
	}
	rig.requireNotRequeued(t)
	rig.release()
	rig.requireStopped(t)
	if runs := rig.tool.count(); runs != 1 {
		t.Fatalf("tool runs = %d, a stopped turn ran its tool again", runs)
	}
}
