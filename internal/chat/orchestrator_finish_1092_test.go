package chat_test

// #1092: the done event of a turn is written only by the transaction that ends
// the turn and its stream. A client that reads done therefore finds the turn
// ended: a send, a card answer, a compaction, a branch or a deletion made at
// that moment is not refused as a turn still active. These tests run on a
// real SQLite repository (the 409 comes from its rules) and on the memory
// repository, with fake agents and tools only.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// countDoneEvents counts the done events the stream of the session holds,
// replayed from the first event as a reconnecting client reads them.
func countDoneEvents(t *testing.T, service *chat.Service, schema catalog.ChatSchema, command chat.ProcessTurn) int {
	t.Helper()
	subscription, err := service.Subscribe(context.Background(), command.OwnerID, command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	count := 0
	for _, event := range subscription.Replay {
		if isDoneEvent(schema, event) {
			count++
		}
	}
	return count
}

func isDoneEvent(schema catalog.ChatSchema, event chat.Event) bool {
	return event.Data[schema.Stream.EventFields.Type] == schema.Stream.EventTypes.Done
}

// finishFaultRepository wraps the SQLite repository with the faults of the
// ending: the ending transaction failing, every ending write failing (the
// process died before any of them), and the old two separate writes being
// slow, which is the window the single transaction closes.
type finishFaultRepository struct {
	*sqlite.Repository

	mu sync.Mutex
	// finishFailures is how often FinishTurnStream still fails.
	finishFailures int
	finishCalls    int
	// dead fails every write that ends a turn or a stream.
	dead bool
	// separateDelay slows FinishStream and FinishTurn, the writes of the old
	// order that came after done.
	separateDelay time.Duration
	// beforeFinish runs before the n-th FinishTurnStream (1-based).
	beforeFinish func(call int)
	// afterStream runs once, after the first separate FinishStream succeeded.
	afterStream func()
	// afterReply runs once, after the first stored reply containing replyText.
	replyText  string
	afterReply func()
	// stopReadFails fails every read of the turn's stop request.
	stopReadFails bool
	// turnRowGone makes FinishTurnStream answer as the real transaction does
	// for a missing turn row: ErrMessageNotFound, nothing committed.
	turnRowGone bool
}

var errInjectedEnding = errors.New("injected ending failure")

func (r *finishFaultRepository) TurnStopRequested(ctx context.Context, ownerID, sessionID, assistantMessageID string) (bool, error) {
	r.mu.Lock()
	fail := r.stopReadFails
	r.mu.Unlock()
	if fail {
		return false, errInjectedEnding
	}
	return r.Repository.TurnStopRequested(ctx, ownerID, sessionID, assistantMessageID)
}

func (r *finishFaultRepository) FinishTurnStream(ctx context.Context, finish chat.TurnFinish) (chat.Event, bool, error) {
	r.mu.Lock()
	r.finishCalls++
	call := r.finishCalls
	hook := r.beforeFinish
	r.mu.Unlock()
	if hook != nil {
		hook(call)
	}
	r.mu.Lock()
	fail := r.dead || r.finishFailures > 0
	if r.finishFailures > 0 {
		r.finishFailures--
	}
	gone := r.turnRowGone
	r.mu.Unlock()
	if fail {
		return chat.Event{}, false, errInjectedEnding
	}
	if gone {
		return chat.Event{}, false, chat.ErrMessageNotFound
	}
	return r.Repository.FinishTurnStream(ctx, finish)
}

func (r *finishFaultRepository) FinishStream(ctx context.Context, sessionID, assistantMessageID, status string, cleanupAt time.Time) error {
	r.mu.Lock()
	dead, delay := r.dead, r.separateDelay
	r.mu.Unlock()
	if dead {
		return errInjectedEnding
	}
	time.Sleep(delay)
	if err := r.Repository.FinishStream(ctx, sessionID, assistantMessageID, status, cleanupAt); err != nil {
		return err
	}
	r.mu.Lock()
	hook := r.afterStream
	r.afterStream = nil
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
	return nil
}

func (r *finishFaultRepository) FinishTurn(ctx context.Context, assistantMessageID, state, endReason string, at time.Time) error {
	r.mu.Lock()
	dead, delay := r.dead, r.separateDelay
	r.mu.Unlock()
	if dead {
		return errInjectedEnding
	}
	time.Sleep(delay)
	return r.Repository.FinishTurn(ctx, assistantMessageID, state, endReason, at)
}

func (r *finishFaultRepository) UpdateMessage(ctx context.Context, ownerID string, message chat.Message, updatedAt time.Time) (bool, error) {
	stored, err := r.Repository.UpdateMessage(ctx, ownerID, message, updatedAt)
	r.mu.Lock()
	hook := r.afterReply
	if hook != nil && err == nil && r.replyText != "" && strings.Contains(message.Content, r.replyText) {
		r.afterReply = nil
	} else {
		hook = nil
	}
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
	return stored, err
}

func (r *finishFaultRepository) setDead(dead bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dead = dead
}

func (r *finishFaultRepository) finishAttempts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.finishCalls
}

// finishAgent answers each Stream call with the next scripted content and
// counts the calls; Complete (the title) answers a fixed title.
type finishAgent struct {
	mu      sync.Mutex
	replies []string
	streams int
}

func (a *finishAgent) Stream(_ context.Context, _ agents.Request, emit func(agents.Delta) error) (agents.Completion, error) {
	a.mu.Lock()
	reply := "reply"
	if a.streams < len(a.replies) {
		reply = a.replies[a.streams]
	}
	a.streams++
	a.mu.Unlock()
	if err := emit(agents.Delta{Content: reply}); err != nil {
		return agents.Completion{}, err
	}
	return agents.Completion{Content: reply}, nil
}

func (a *finishAgent) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "title"}, nil
}

func (a *finishAgent) streamCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.streams
}

type finishRig struct {
	repository   *finishFaultRepository
	service      *chat.Service
	schema       catalog.ChatSchema
	orchestrator *chat.Orchestrator
	agent        *finishAgent
	command      chat.ProcessTurn
}

func newFinishRig(t *testing.T, replies ...string) *finishRig {
	t.Helper()
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "finish.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	rig := &finishRig{repository: &finishFaultRepository{Repository: repository}, agent: &finishAgent{replies: replies}}
	rig.schema = configuredChatSchema(t)
	rig.schema.Presentation.Messages.TurnStopped = "configured stopped"
	rig.service = newChatServiceWith(t, rig.repository, func(config *chat.ServiceConfig) {
		config.BranchTitleTemplate = "{title} branch"
	})
	rig.orchestrator = endReasonOrchestrator(t, rig.service, rig.schema, rig.agent, noToolExecutor{}, nil)
	rig.command = startedEndReasonTurn(t, rig.service)
	return rig
}

func (rig *finishRig) turn(t *testing.T) chat.Turn {
	t.Helper()
	return storedEndReasonTurn(t, rig.service, rig.command)
}

func (rig *finishRig) active(t *testing.T) bool {
	t.Helper()
	active, err := rig.service.HasActiveTurn(context.Background(), rig.command.OwnerID, rig.command.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	return active
}

func (rig *finishRig) done(t *testing.T) int {
	t.Helper()
	return countDoneEvents(t, rig.service, rig.schema, rig.command)
}

// Whatever a client does the moment it reads done must find the session free:
// send, branch, delete the reply, and the active-turn check that a compaction,
// a card answer and a plan continuation all start with. The old two separate
// writes after done are slowed down, so a build that writes done before the
// turn row is refused here every time.
func TestClientReadingDoneFindsTheTurnEnded1092(t *testing.T) {
	rig := newFinishRig(t, "all done")
	rig.repository.separateDelay = 300 * time.Millisecond
	ctx := context.Background()
	subscription, err := rig.service.Subscribe(ctx, rig.command.OwnerID, rig.command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	type outcome struct {
		active     bool
		activeErr  error
		branchErr  error
		deleteErr  error
		sendErr    error
		doneEvents int
	}
	results := make(chan outcome, 1)
	go func() {
		for event := range subscription.Events {
			if !isDoneEvent(rig.schema, event) {
				continue
			}
			var got outcome
			got.active, got.activeErr = rig.service.HasActiveTurn(ctx, rig.command.OwnerID, rig.command.SessionID)
			_, got.branchErr = rig.service.BranchSession(ctx, rig.command.OwnerID, rig.command.SessionID, rig.command.AssistantMessageID)
			got.deleteErr = rig.service.DeleteMessage(ctx, rig.command.OwnerID, rig.command.SessionID, rig.command.AssistantMessageID)
			_, got.sendErr = rig.service.StartTurn(ctx, chat.StartTurn{
				OwnerID: rig.command.OwnerID, SessionID: rig.command.SessionID, Content: "next"})
			results <- got
			return
		}
	}()
	if err := rig.orchestrator.Process(ctx, rig.command); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-results:
		if got.activeErr != nil || got.active {
			t.Errorf("HasActiveTurn on done = %v, %v; compaction, card answer and plan continuation would be refused", got.active, got.activeErr)
		}
		if got.branchErr != nil {
			t.Errorf("BranchSession on done = %v", got.branchErr)
		}
		if got.deleteErr != nil {
			t.Errorf("DeleteMessage on done = %v", got.deleteErr)
		}
		if got.sendErr != nil {
			t.Errorf("StartTurn on done = %v", got.sendErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the subscriber never received the done event")
	}
}

// One ending writes done once, whatever the ending: a normal reply, a failure,
// a stop, a panic, a full queue and a background choice.
func TestEveryEndingWritesOneDone1092(t *testing.T) {
	ctx := context.Background()
	t.Run("completed", func(t *testing.T) {
		rig := newFinishRig(t, "all done")
		if err := rig.orchestrator.Process(ctx, rig.command); err != nil {
			t.Fatal(err)
		}
		if got := rig.done(t); got != 1 {
			t.Fatalf("done events = %d", got)
		}
		wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
	})
	t.Run("failed", func(t *testing.T) {
		service := newChatService(t, newMemoryChatRepository())
		schema := configuredChatSchema(t)
		command, err := processOnce(t, service, schema, failingAgent{err: errors.New("upstream refused")}, noToolExecutor{})
		if err != nil {
			t.Fatal(err)
		}
		if got := countDoneEvents(t, service, schema, command); got != 1 {
			t.Fatalf("done events = %d", got)
		}
		wantTurnEnd(t, storedEndReasonTurn(t, service, command), "configured-turn-error", configuredEndReasons.Error)
	})
	t.Run("stopped before the model ran", func(t *testing.T) {
		rig := newFinishRig(t, "never")
		if _, active, err := rig.service.RequestTurnStop(ctx, rig.command.OwnerID, rig.command.SessionID); err != nil || !active {
			t.Fatalf("request stop = %v, %v", active, err)
		}
		if err := rig.orchestrator.Process(ctx, rig.command); err != nil {
			t.Fatal(err)
		}
		if got := rig.done(t); got != 1 {
			t.Fatalf("done events = %d", got)
		}
		wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Stopped)
		if rig.agent.streamCount() != 0 {
			t.Fatalf("a stopped turn called the model %d times", rig.agent.streamCount())
		}
	})
	t.Run("panic", func(t *testing.T) {
		service := newChatService(t, newMemoryChatRepository())
		schema := configuredChatSchema(t)
		agent := &scriptedAgent{responses: []agents.Completion{{ToolCalls: []agents.ToolCall{
			budgetCall("call-1", schema.Tools[0].Name, "paint")}}}}
		command, err := processOnce(t, service, schema, agent, panickingToolExecutor{})
		if err == nil {
			t.Fatal("the recovered panic was not reported")
		}
		if got := countDoneEvents(t, service, schema, command); got != 1 {
			t.Fatalf("done events = %d", got)
		}
		wantTurnEnd(t, storedEndReasonTurn(t, service, command), "configured-turn-error", configuredEndReasons.Error)
	})
	t.Run("queue full", func(t *testing.T) {
		service := newChatService(t, newMemoryChatRepository())
		schema := configuredChatSchema(t)
		schema.Agent.WorkerCount, schema.Agent.QueueSize = 1, 1
		orchestrator := endReasonOrchestrator(t, service, schema, &scriptedAgent{}, noToolExecutor{}, nil)
		first, second := startedEndReasonTurn(t, service), startedEndReasonTurn(t, service)
		if err := orchestrator.Schedule(ctx, first); err != nil {
			t.Fatal(err)
		}
		if err := orchestrator.Schedule(ctx, second); !errors.Is(err, chat.ErrOrchestratorQueueFull) {
			t.Fatalf("second schedule = %v", err)
		}
		if got := countDoneEvents(t, service, schema, second); got != 1 {
			t.Fatalf("rejected turn: done events = %d", got)
		}
		if got := countDoneEvents(t, service, schema, first); got != 0 {
			t.Fatalf("queued turn: done events = %d, want 0", got)
		}
	})
	t.Run("background", func(t *testing.T) {
		service := newChatService(t, newMemoryChatRepository())
		schema := backgroundSchema(t)
		executor := newWaitingExecutor()
		facts := newBackgroundFacts()
		o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
		command, taskID := waitingTurn(t, service, o, "one done")
		// Parked on its Task the turn is active and has not said done.
		if got := countDoneEvents(t, service, schema, command); got != 0 {
			t.Fatalf("a turn waiting on its Task has %d done events", got)
		}
		if active, err := service.HasActiveTurn(ctx, command.OwnerID, command.SessionID); err != nil || !active {
			t.Fatalf("HasActiveTurn while waiting = %v, %v", active, err)
		}
		facts.mu.Lock()
		facts.queued[taskID] = true
		facts.mu.Unlock()
		if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
			t.Fatal(err)
		}
		if err := o.Process(ctx, command); err != nil {
			t.Fatal(err)
		}
		if got := countDoneEvents(t, service, schema, command); got != 1 {
			t.Fatalf("done events = %d", got)
		}
		wantTurnEnd(t, storedEndReasonTurn(t, service, command), "configured-turn-done", configuredEndReasons.Background)
		if active, err := service.HasActiveTurn(ctx, command.OwnerID, command.SessionID); err != nil || active {
			t.Fatalf("HasActiveTurn after the background ending = %v, %v", active, err)
		}
	})
}

// A stop that arrives after the reply was stored neither rewrites the reply
// nor writes a second done: the turn ends as it completed.
func TestStopAfterTheReplyWasStoredEndsOnceUnchanged1092(t *testing.T) {
	rig := newFinishRig(t, "late answer")
	ctx := context.Background()
	rig.repository.replyText = "late answer"
	rig.repository.afterReply = func() {
		if _, active, err := rig.service.RequestTurnStop(ctx, rig.command.OwnerID, rig.command.SessionID); err != nil || !active {
			t.Errorf("request stop = %v, %v", active, err)
		}
	}
	if err := rig.orchestrator.Process(ctx, rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events = %d, want exactly 1", got)
	}
	reply := storedReply(t, rig.service, rig.command)
	if !strings.Contains(reply.Content, "late answer") || strings.Contains(reply.Content, "configured stopped") {
		t.Fatalf("the reply was rewritten: %q", reply.Content)
	}
	wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
	if rig.active(t) {
		t.Fatal("the turn is still active")
	}
}

// Once the reply is stored the ending does not read the stop request: a read
// that fails then cannot leave the turn running and its stream without done
// (#1092 review).
func TestStopReadFailureAfterTheReplyStillEndsTheTurn1092(t *testing.T) {
	rig := newFinishRig(t, "final answer")
	rig.repository.replyText = "final answer"
	rig.repository.afterReply = func() {
		rig.repository.mu.Lock()
		rig.repository.stopReadFails = true
		rig.repository.mu.Unlock()
	}
	if err := rig.orchestrator.Process(context.Background(), rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events = %d, want exactly 1", got)
	}
	wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
	if rig.active(t) {
		t.Fatal("the turn is still active")
	}
}

// The ending transaction finds no turn row and commits nothing: the turn's own
// stream still ends with its one done event (#665, #1092 release review).
func TestEndingWithoutTurnRowStillEndsTheStream1092(t *testing.T) {
	rig := newFinishRig(t, "all done")
	rig.repository.turnRowGone = true
	// The row itself is still stored, so Process does not see the turn as
	// abandoned (#384) and reports the ending's error instead of dropping it;
	// with the row really gone that error is dropped and the stream still ends.
	if err := rig.orchestrator.Process(context.Background(), rig.command); !errors.Is(err, chat.ErrMessageNotFound) {
		t.Fatalf("Process = %v, want ErrMessageNotFound reported", err)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events = %d, want exactly 1", got)
	}
	subscription, err := rig.service.Subscribe(context.Background(), rig.command.OwnerID, rig.command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if subscription.Status != "configured-done" {
		t.Fatalf("stream status = %q, want it finished", subscription.Status)
	}
}

// The ending is one transaction: a failure before its commit leaves no done
// and a turn that is still running, and the run that recovers the turn ends it
// with exactly one done.
func TestCrashBeforeTheEndingCommitLeavesNoDoneAndRecoveryWritesOne1092(t *testing.T) {
	rig := newFinishRig(t, "first run", "second run")
	ctx := context.Background()
	rig.repository.setDead(true)
	if err := rig.orchestrator.Process(ctx, rig.command); err == nil {
		t.Fatal("Process reported no error although nothing of its ending was written")
	}
	if got := rig.done(t); got != 0 {
		t.Fatalf("done events before the commit = %d", got)
	}
	if turn := rig.turn(t); turn.State != rig.service.TurnRunningState() {
		t.Fatalf("turn state = %q, want it still running for its recovery", turn.State)
	}
	if !rig.active(t) {
		t.Fatal("the session is free although the turn did not end")
	}

	// A restart: the recovery lists the turn and a new Process ends it.
	rig.repository.setDead(false)
	turns, err := rig.service.RecoverTurns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 || turns[0].AssistantMessageID != rig.command.AssistantMessageID {
		t.Fatalf("recovered turns = %+v", turns)
	}
	if err := rig.orchestrator.Process(ctx, rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events after the recovery = %d, want exactly 1", got)
	}
	wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
	// Recorded for the report, not asserted: whether the recovered run asks the
	// model again depends on the checkpoint the first run left.
	t.Logf("model calls across the crash and its recovery: %d", rig.agent.streamCount())
}

// After the commit the turn is over: a restart does not run it again, and a
// client that missed the live event reads done from the stored events.
func TestCrashAfterTheEndingCommitDoesNotRerunTheTurn1092(t *testing.T) {
	rig := newFinishRig(t, "first run", "second run")
	ctx := context.Background()
	if err := rig.orchestrator.Process(ctx, rig.command); err != nil {
		t.Fatal(err)
	}
	// A restart sees only the stored state: a new service over the same rows.
	restarted := newChatServiceWith(t, rig.repository, nil)
	turns, err := restarted.RecoverTurns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range turns {
		if turn.AssistantMessageID == rig.command.AssistantMessageID {
			t.Fatalf("the ended turn was recovered: %+v", turn)
		}
	}
	if calls := rig.agent.streamCount(); calls != 1 {
		t.Fatalf("model calls = %d, want 1", calls)
	}
	subscription, err := restarted.Subscribe(ctx, rig.command.OwnerID, rig.command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	done := 0
	for _, event := range subscription.Replay {
		if isDoneEvent(rig.schema, event) {
			done++
		}
	}
	if done != 1 || subscription.Status != "configured-done" {
		t.Fatalf("replay from the first event: done events = %d, status = %q", done, subscription.Status)
	}
}

// A transaction that keeps failing is tried again and then replaced by the
// separate writes of before: the stream still ends with its done event and the
// turn ends too. Between those writes the old window is open again, which the
// slowed FinishTurn shows.
func TestFailedEndingTransactionFallsBackAndStillEndsTheStream1092(t *testing.T) {
	rig := newFinishRig(t, "all done")
	rig.repository.finishFailures = 3
	if err := rig.orchestrator.Process(context.Background(), rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.repository.finishAttempts(); got != 3 {
		t.Fatalf("transaction attempts = %d, want 3 before the fallback", got)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events = %d, want exactly 1 from the fallback", got)
	}
	wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
	if rig.active(t) {
		t.Fatal("the turn is still active")
	}
}

// A transaction that fails once is retried within the same ending.
func TestFailedEndingTransactionIsRetried1092(t *testing.T) {
	rig := newFinishRig(t, "all done")
	rig.repository.finishFailures = 1
	if err := rig.orchestrator.Process(context.Background(), rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.repository.finishAttempts(); got != 2 {
		t.Fatalf("transaction attempts = %d, want 2", got)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events = %d", got)
	}
}

// The fallback ends the stream but its turn write fails too: the turn stays
// running and is reclaimed. Its second run ends it without a second done.
func TestFallbackLeavesTheTurnForItsReclaimWithoutASecondDone1092(t *testing.T) {
	rig := newFinishRig(t, "first run", "second run")
	ctx := context.Background()
	rig.repository.finishFailures = 3
	rig.repository.separateDelay = 0
	// FinishTurn (the fallback's turn write) fails, FinishStream works.
	failTurn := &turnWriteFailure{finishFaultRepository: rig.repository}
	service := newChatServiceWith(t, failTurn, nil)
	orchestrator := endReasonOrchestrator(t, service, rig.schema, rig.agent, noToolExecutor{}, nil)
	failTurn.fail.Store(true)
	if err := orchestrator.Process(ctx, rig.command); err == nil {
		t.Fatal("Process reported no error although the turn write failed")
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events after the fallback = %d, want 1 (the stream ended)", got)
	}
	if turn := rig.turn(t); turn.State != service.TurnRunningState() {
		t.Fatalf("turn state = %q, want it left running for the reclaim", turn.State)
	}
	failTurn.fail.Store(false)
	if err := orchestrator.Process(ctx, rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events after the reclaimed run = %d, want still 1", got)
	}
	wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
}

// Both runs of a reclaimed turn fall back: the second finds the stream the
// first fallback finished and writes no second done (#1092 review).
func TestRepeatedFallbackWritesNoSecondDone1092(t *testing.T) {
	rig := newFinishRig(t, "first run", "second run")
	ctx := context.Background()
	rig.repository.finishFailures = 2 * 3
	failTurn := &turnWriteFailure{finishFaultRepository: rig.repository}
	service := newChatServiceWith(t, failTurn, nil)
	orchestrator := endReasonOrchestrator(t, service, rig.schema, rig.agent, noToolExecutor{}, nil)
	failTurn.fail.Store(true)
	if err := orchestrator.Process(ctx, rig.command); err == nil {
		t.Fatal("Process reported no error although the turn write failed")
	}
	failTurn.fail.Store(false)
	if err := orchestrator.Process(ctx, rig.command); err != nil {
		t.Fatal(err)
	}
	if got := rig.repository.finishAttempts(); got != 2*3 {
		t.Fatalf("transaction attempts = %d, want both runs to fall back", got)
	}
	if got := rig.done(t); got != 1 {
		t.Fatalf("done events = %d, want 1", got)
	}
	wantTurnEnd(t, rig.turn(t), "configured-turn-done", configuredEndReasons.Completed)
}

// A person sends the next message the moment the fallback finished the
// stream: the next turn waits for the stream lock, so the ended turn's done
// comes before the next turn's first event and never after it (#1092 review).
func TestFallbackDoneComesBeforeTheNextTurnStarts1092(t *testing.T) {
	rig := newFinishRig(t, "all done")
	ctx := context.Background()
	rig.repository.finishFailures = 3
	var (
		started sync.WaitGroup
		next    chat.Message
		nextErr error
	)
	rig.repository.afterStream = func() {
		started.Add(1)
		go func() {
			defer started.Done()
			next, nextErr = rig.service.StartTurn(ctx, chat.StartTurn{
				OwnerID: rig.command.OwnerID, SessionID: rig.command.SessionID, Content: "next"})
		}()
		// Give the next turn the chance to start between the two writes.
		time.Sleep(200 * time.Millisecond)
	}
	_ = rig.orchestrator.Process(ctx, rig.command)
	started.Wait()
	if nextErr != nil && !errors.Is(nextErr, chat.ErrTurnActive) {
		t.Fatalf("StartTurn of the next turn: %v", nextErr)
	}
	subscription, err := rig.service.Subscribe(ctx, rig.command.OwnerID, rig.command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	// StartTurn drops the ended turn's events: once the next turn started,
	// any done left in the stream was written into the next turn's events.
	done := 0
	for _, event := range subscription.Replay {
		if isDoneEvent(rig.schema, event) {
			done++
		}
	}
	if nextErr == nil {
		if subscription.Status != "configured-active" {
			t.Fatalf("the next turn %s has its stream closed: status = %q", next.ID, subscription.Status)
		}
		if done != 0 {
			t.Fatalf("done events in the next turn's stream = %d, want 0", done)
		}
		return
	}
	if done != 1 {
		t.Fatalf("done events = %d, want 1", done)
	}
}

// turnWriteFailure fails the turn write of the fallback path.
type turnWriteFailure struct {
	*finishFaultRepository
	fail atomic.Bool
}

func (r *turnWriteFailure) FinishTurn(ctx context.Context, assistantMessageID, state, endReason string, at time.Time) error {
	if r.fail.Load() {
		return errInjectedEnding
	}
	return r.finishFaultRepository.FinishTurn(ctx, assistantMessageID, state, endReason, at)
}

// The stream row already belongs to the next turn when the ending of the
// previous one has to fall back: the fallback does not close the next turn's
// stream and writes no done into its events.
func TestFallbackDoesNotCloseTheNextTurnsStream1092(t *testing.T) {
	rig := newFinishRig(t, "all done")
	ctx := context.Background()
	rig.repository.finishFailures = 3
	var next chat.Message
	rig.repository.beforeFinish = func(call int) {
		if call != 1 {
			return
		}
		now := time.Now().UTC()
		// The turn is ended by another path (a reclaim, say) and a person
		// starts the next turn before this ending's retries.
		if err := rig.repository.Repository.FinishTurn(ctx, rig.command.AssistantMessageID,
			"configured-turn-done", configuredEndReasons.Completed, now); err != nil {
			t.Errorf("FinishTurn: %v", err)
			return
		}
		busy := []string{"configured-turn-queued", "configured-turn-running", "configured-turn-waiting-task"}
		next = chat.Message{ID: "next-reply", SessionID: rig.command.SessionID, Role: "assistant", Content: "pending", CreatedAt: now}
		if _, _, err := rig.repository.Repository.StartTurn(ctx, rig.command.OwnerID,
			chat.Message{ID: "next-user", SessionID: rig.command.SessionID, Role: "user", Content: "next", CreatedAt: now},
			next,
			chat.Event{SessionID: rig.command.SessionID, Data: map[string]any{rig.schema.Stream.EventFields.Type: "configured-message-created"}, CreatedAt: now},
			chat.Stream{SessionID: rig.command.SessionID, Status: "configured-active", BusyTurnStates: busy},
			chat.Turn{OwnerID: rig.command.OwnerID, SessionID: rig.command.SessionID, AssistantMessageID: next.ID,
				State: "configured-turn-queued", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Errorf("StartTurn of the next turn: %v", err)
		}
	}
	_ = rig.orchestrator.Process(ctx, rig.command)
	subscription, err := rig.service.Subscribe(ctx, rig.command.OwnerID, rig.command.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()
	if subscription.Status != "configured-active" {
		t.Fatalf("the next turn's stream was closed: status = %q", subscription.Status)
	}
	for _, event := range subscription.Replay {
		if isDoneEvent(rig.schema, event) {
			t.Fatal("a done event was written into the next turn's events")
		}
	}
	next2, err := rig.service.GetTurn(ctx, rig.command.OwnerID, rig.command.SessionID, next.ID)
	if err != nil || next2.State != "configured-turn-queued" {
		t.Fatalf("the next turn = %+v, %v", next2, err)
	}
}
