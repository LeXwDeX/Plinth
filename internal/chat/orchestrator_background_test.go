package chat_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// backgroundFacts adds to the waiting executor's Tasks what #137 reads: when a
// Task was submitted, whether the Provider queues it, and what stop was asked
// to cancel.
type backgroundFacts struct {
	mu       sync.Mutex
	created  map[string]time.Time
	queued   map[string]bool
	finished map[string]time.Time
	failures map[string]*generation.Failure
	canceled []string
	// readErr fails every Task read; logger receives the orchestrator's log.
	readErr error
	logger  *slog.Logger
	// texts is the Schema localizer the orchestrator writes reasons with.
	texts *catalog.TextLocalizer
}

func newBackgroundFacts() *backgroundFacts {
	return &backgroundFacts{created: map[string]time.Time{}, queued: map[string]bool{}, finished: map[string]time.Time{}, failures: map[string]*generation.Failure{}}
}

func (f *backgroundFacts) cancellations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.canceled...)
}

// backgroundContextAgent answers without tools and keeps every system context it got.
type backgroundContextAgent struct {
	mu      sync.Mutex
	systems []string
}

func (a *backgroundContextAgent) Stream(_ context.Context, request agents.Request, _ func(agents.Delta) error) (agents.Completion, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.systems = append(a.systems, request.Messages[0].Content)
	return agents.Completion{Content: "noted"}, nil
}

func (a *backgroundContextAgent) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "title"}, nil
}

func (a *backgroundContextAgent) lastSystem() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.systems) == 0 {
		return ""
	}
	return a.systems[len(a.systems)-1]
}

func backgroundSchema(t *testing.T) catalog.ChatSchema {
	t.Helper()
	schema := configuredChatSchema(t)
	schema.Agent.WorkerCount, schema.Agent.QueueSize = 4, 16
	if schema.Agent.BackgroundWait == nil || !schema.Agent.BackgroundWait.Allows("refine_image") {
		t.Fatal("the shipped Schema lets refine_image continue in the background")
	}
	return schema
}

func backgroundOrchestrator(t *testing.T, service *chat.Service, schema catalog.ChatSchema, e *waitingExecutor,
	facts *backgroundFacts, agent agents.Adapter) *chat.Orchestrator {
	t.Helper()
	if agent == nil {
		agent = waitingAgent{control: "set_params", generate: "refine_image"}
	}
	return backgroundOrchestratorWith(t, service, schema, e, e.get, func(_ context.Context, ownerID, taskID string) error {
		facts.mu.Lock()
		facts.canceled = append(facts.canceled, taskID)
		facts.mu.Unlock()
		e.set(taskID, generation.TaskCanceled)
		return nil
	}, facts, agent)
}

// backgroundOrchestratorWith builds the orchestrator around any tool executor,
// so a test can play the exact receipts the real executors return.
func backgroundOrchestratorWith(t *testing.T, service *chat.Service, schema catalog.ChatSchema,
	tools chat.ToolExecutor, get func(context.Context, string, string) (generation.Task, error),
	cancel func(context.Context, string, string) error, facts *backgroundFacts, agent agents.Adapter,
) *chat.Orchestrator {
	t.Helper()
	o, err := chat.NewOrchestrator(chat.OrchestratorConfig{Service: service, Schema: schema, Model: "model",
		Agent: agent, Tools: tools, Logger: facts.logger, Texts: facts.texts,
		TaskGet: func(ctx context.Context, ownerID, taskID string) (generation.Task, error) {
			facts.mu.Lock()
			readErr := facts.readErr
			facts.mu.Unlock()
			if readErr != nil {
				return generation.Task{}, readErr
			}
			task, err := get(ctx, ownerID, taskID)
			if err != nil {
				return task, err
			}
			facts.mu.Lock()
			defer facts.mu.Unlock()
			task.CreatedAt = facts.created[taskID]
			if task.CreatedAt.IsZero() {
				task.CreatedAt = time.Now()
			}
			if facts.queued[taskID] {
				task.UpstreamQueue = &generation.UpstreamQueue{}
			}
			if finishedAt, ok := facts.finished[taskID]; ok {
				task.FinishedAt = &finishedAt
			}
			if failure, ok := facts.failures[taskID]; ok {
				task.Failure = failure
			}
			task.Capability = "text-to-image"
			task.Offering.ModelID = "configured-image-model"
			return task, nil
		},
		TaskCanceler: cancel,
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// waitingTurn starts a turn whose paid refine_image call waits on its Task.
func waitingTurn(t *testing.T, service *chat.Service, o *chat.Orchestrator, title string) (chat.ProcessTurn, string) {
	t.Helper()
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", title)
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "draw"})
	if err != nil {
		t.Fatal(err)
	}
	command := chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil || turn.State != service.TurnWaitingTaskState() {
		t.Fatalf("turn did not wait on its Task: %+v %v", turn, err)
	}
	return command, "task-" + session.ID
}

func assistantOf(t *testing.T, service *chat.Service, command chat.ProcessTurn) chat.Message {
	t.Helper()
	messages, err := service.ListMessages(context.Background(), command.OwnerID, command.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.ID == command.AssistantMessageID {
			return message
		}
	}
	t.Fatal("assistant message missing")
	return chat.Message{}
}

// #137: a single generation step queued at the Provider may stop being waited
// for. The turn ends as done with the Schema note, the Task keeps running (no
// cancel), and the next turn tells
// the Agent the Task still runs so it looks the Task up instead of paying for
// the same generation again.
func TestContinueInBackgroundKeepsTheTaskRunningAndTellsTheNextTurn(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	schema := backgroundSchema(t)
	o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "background")

	if available := o.TurnBackgroundAvailable(ctx, "owner-a", command.SessionID); available {
		t.Fatalf("a fresh unqueued Task must not qualify yet: %v", available)
	}
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.mu.Unlock()
	if available := o.TurnBackgroundAvailable(ctx, "owner-b", command.SessionID); available {
		t.Fatalf("another owner must read false: %v", available)
	}
	if available := o.TurnBackgroundAvailable(ctx, "owner-a", command.SessionID); !available {
		t.Fatalf("an upstream-queued Task qualifies: %v", available)
	}
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil || turn.State != service.TurnQueuedState() || !turn.Checkpoint.Background {
		t.Fatalf("background choice not recorded: %+v %v", turn, err)
	}
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); !errors.Is(err, chat.ErrTurnBackgroundUnavailable) {
		t.Fatalf("a second request must be refused: %v", err)
	}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	turn, err = service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil || turn.State != "configured-turn-done" {
		t.Fatalf("turn did not end as done: %+v %v", turn, err)
	}
	if canceled := facts.cancellations(); len(canceled) != 0 {
		t.Fatalf("background continue cancelled %v", canceled)
	}
	executor.mu.Lock()
	state := executor.states[taskID]
	executor.mu.Unlock()
	if state != generation.TaskRunning {
		t.Fatalf("task state = %s", state)
	}
	if _, submissions := executor.counts(command.SessionID); submissions != 1 {
		t.Fatalf("submissions = %d", submissions)
	}
	assistant := assistantOf(t, service, command)
	if !strings.Contains(assistant.Content, schema.Agent.BackgroundWait.TurnContent) {
		t.Fatalf("content = %q", assistant.Content)
	}
	var paid chat.ToolCall
	for _, call := range assistant.ToolCalls {
		if call.TaskID == taskID {
			paid = call
		}
	}
	if !paid.Background {
		t.Fatalf("waited call not marked: %+v", assistant.ToolCalls)
	}
	events, err := service.ListEvents(ctx, command.OwnerID, command.SessionID, 0)
	if err != nil || len(events) == 0 || events[len(events)-1].Data["configured-type"] != "configured-done" {
		t.Fatalf("the stream did not end: %+v %v", events, err)
	}

	// A stop after the turn ended finds nothing to stop.
	if active, err := o.CancelTurn(ctx, "owner-a", command.SessionID); err != nil || active {
		t.Fatalf("stop after the end = %v %v", active, err)
	}

	// The next turn lists the running Task for the Agent.
	agent := &backgroundContextAgent{}
	next := backgroundOrchestrator(t, service, schema, executor, facts, agent)
	second, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: command.SessionID, Content: "is it done?"})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: command.SessionID, AssistantMessageID: second.ID}); err != nil {
		t.Fatal(err)
	}
	system := agent.lastSystem()
	line := strings.NewReplacer("{task_id}", taskID, "{capability}", "text-to-image", "{model}", "configured-image-model",
		"{status}", string(generation.TaskRunning)+schema.Agent.BackgroundWait.UpstreamQueuedStatus).
		Replace(schema.Agent.BackgroundWait.TaskLineTemplate)
	if !strings.Contains(system, line) || !strings.Contains(system, "get_task") {
		t.Fatalf("the Agent was not told about the running Task:\n%s", system)
	}

	// Once the Task ended, the context no longer lists it.
	executor.set(taskID, generation.TaskSucceeded)
	third, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: command.SessionID, Content: "thanks"})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: command.SessionID, AssistantMessageID: third.ID}); err != nil {
		t.Fatal(err)
	}
	if system := agent.lastSystem(); strings.Contains(system, taskID) {
		t.Fatalf("a finished Task is still listed:\n%s", system)
	}
}

// A Task that has run past the Schema threshold qualifies without a queue.
func TestContinueInBackgroundAfterTheThreshold(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	schema := backgroundSchema(t)
	o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "threshold")
	threshold := time.Duration(schema.Agent.BackgroundWait.AfterSeconds) * time.Second
	facts.mu.Lock()
	facts.created[taskID] = time.Now().Add(-threshold + time.Minute)
	facts.mu.Unlock()
	if available := o.TurnBackgroundAvailable(ctx, "owner-a", command.SessionID); available {
		t.Fatalf("before the threshold: %v", available)
	}
	facts.mu.Lock()
	facts.created[taskID] = time.Now().Add(-threshold - time.Second)
	facts.mu.Unlock()
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	if canceled := facts.cancellations(); len(canceled) != 0 {
		t.Fatalf("cancelled %v", canceled)
	}
}

// The server refuses what does not qualify, and the turn keeps waiting with
// the existing stop behaviour: a call the Schema does not name, a submission
// still queued for admission, a stop already requested, or no waiting turn at
// all. A SkillRun call that waits in a batch is covered separately
// (orchestrator_background_skillrun_test.go); a lone create_three_view call
// never waits at all.
func TestContinueInBackgroundRefusesWhatDoesNotQualify(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"no turn", "tool not named", "admission retry", "stopped first", "no policy"} {
		t.Run(mode, func(t *testing.T) {
			service := newChatService(t, newMemoryChatRepository())
			executor := newWaitingExecutor()
			facts := newBackgroundFacts()
			schema := backgroundSchema(t)
			if mode == "tool not named" {
				policy := *schema.Agent.BackgroundWait
				policy.Tools = []string{"create_model_3d"}
				schema.Agent.BackgroundWait = &policy
			}
			if mode == "no policy" {
				schema.Agent.BackgroundWait = nil
			}
			o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
			if mode == "no turn" {
				session, err := service.CreateSession(ctx, "owner-a", "Owner", mode)
				if err != nil {
					t.Fatal(err)
				}
				if err := o.ContinueTurnInBackground(ctx, "owner-a", session.ID); !errors.Is(err, chat.ErrTurnBackgroundUnavailable) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			command, taskID := waitingTurn(t, service, o, mode)
			facts.mu.Lock()
			facts.queued[taskID] = true
			facts.mu.Unlock()
			turn, err := service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "admission retry":
				waiting := turn.Checkpoint.WaitingCalls()
				waiting = append(waiting, chat.WaitingCall{CallID: "queued-call", Deadline: time.Now().Add(time.Hour),
					RetryAt: time.Now().Add(time.Hour), QueuedSince: time.Now()})
				turn.Checkpoint.SetWaiting(waiting)
			}
			if mode == "admission retry" {
				if _, err := service.SaveTurnCheckpoint(ctx, turn, turn.State, turn.Checkpoint, false); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "stopped first" {
				if active, err := o.CancelTurn(ctx, "owner-a", command.SessionID); err != nil || !active {
					t.Fatalf("stop = %v %v", active, err)
				}
			}
			if available := o.TurnBackgroundAvailable(ctx, "owner-a", command.SessionID); available {
				t.Fatalf("available = %v", available)
			}
			if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); !errors.Is(err, chat.ErrTurnBackgroundUnavailable) {
				t.Fatalf("err = %v", err)
			}
			after, err := service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
			if err != nil || after.Checkpoint.Background || after.State != service.TurnWaitingTaskState() {
				t.Fatalf("refusal changed the turn: %+v %v", after, err)
			}
			if mode == "admission retry" {
				return
			}
			// The existing stop still cancels the Task.
			if mode != "stopped first" {
				if active, err := o.CancelTurn(ctx, "owner-a", command.SessionID); err != nil || !active {
					t.Fatalf("stop = %v %v", active, err)
				}
			}
			if err := o.Process(ctx, command); err != nil {
				t.Fatal(err)
			}
			if canceled := facts.cancellations(); len(canceled) != 1 || canceled[0] != taskID {
				t.Fatalf("stop must cancel the Task: %v", canceled)
			}
			if assistant := assistantOf(t, service, command); strings.Contains(assistant.Content,
				backgroundSchema(t).Agent.BackgroundWait.TurnContent) {
				t.Fatalf("a stopped turn says it continues: %q", assistant.Content)
			}
		})
	}
}

// A stop that comes after the background choice ends the turn without
// cancelling: the choice committed first.
func TestStopAfterContinueInBackgroundDoesNotCancel(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	o := backgroundOrchestrator(t, service, backgroundSchema(t), executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "stop later")
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.mu.Unlock()
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	if active, err := o.CancelTurn(ctx, "owner-a", command.SessionID); err != nil || !active {
		t.Fatalf("stop = %v %v", active, err)
	}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil || turn.State != "configured-turn-done" {
		t.Fatalf("turn = %+v %v", turn, err)
	}
	if canceled := facts.cancellations(); len(canceled) != 0 {
		t.Fatalf("a later stop cancelled %v", canceled)
	}
	if !strings.Contains(assistantOf(t, service, command).Content, backgroundSchema(t).Agent.BackgroundWait.TurnContent) {
		t.Fatal("the turn must say the Task continues")
	}
}

// The waiting scanner and a restart both finish a queued background turn the
// same way: nothing is resubmitted and nothing is cancelled.
func TestBackgroundTurnFinishesThroughTheWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	o := backgroundOrchestrator(t, service, backgroundSchema(t), executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "workers")
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.mu.Unlock()
	restarted := backgroundOrchestrator(t, service, backgroundSchema(t), executor, facts, nil)
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- restarted.Run(ctx) }()
	waitFor(t, func() bool {
		turn, err := service.GetTurn(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
		return err == nil && turn.State == "configured-turn-done"
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if canceled := facts.cancellations(); len(canceled) != 0 {
		t.Fatalf("cancelled %v", canceled)
	}
	if _, submissions := executor.counts(command.SessionID); submissions != 1 {
		t.Fatalf("submissions = %d", submissions)
	}
}

// countingLogHandler counts the records of each level.
type countingLogHandler struct {
	mu     sync.Mutex
	levels map[slog.Level]int
}

func (h *countingLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *countingLogHandler) Handle(_ context.Context, record slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.levels[record.Level]++
	return nil
}
func (h *countingLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *countingLogHandler) WithGroup(string) slog.Handler      { return h }
func (h *countingLogHandler) count(level slog.Level) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.levels[level]
}

// The composer polls the availability every few seconds. A Task that cannot
// be read answers false, never an error, and is warned about once per
// interval and session; the repeats go to debug.
func TestBackgroundAvailabilityReadFailureAnswersFalseAndWarnsOnce(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	handler := &countingLogHandler{levels: map[slog.Level]int{}}
	facts.logger = slog.New(handler)
	o := backgroundOrchestrator(t, service, backgroundSchema(t), executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "unreadable")
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.readErr = &generation.Error{Code: generation.ErrUnavailable}
	facts.mu.Unlock()
	warnings := handler.count(slog.LevelWarn)
	for range 5 {
		if o.TurnBackgroundAvailable(ctx, "owner-a", command.SessionID) {
			t.Fatal("an unreadable Task must read as unavailable")
		}
	}
	if got := handler.count(slog.LevelWarn) - warnings; got != 1 {
		t.Fatalf("warnings = %d, want 1", got)
	}
	if handler.count(slog.LevelDebug) < 4 {
		t.Fatalf("repeats must still be logged at debug: %d", handler.count(slog.LevelDebug))
	}
	// The read recovers: the same turn qualifies again.
	facts.mu.Lock()
	facts.readErr = nil
	facts.mu.Unlock()
	if !o.TurnBackgroundAvailable(ctx, "owner-a", command.SessionID) {
		t.Fatal("a readable queued Task qualifies")
	}
	// The explicit request still reports the failure.
	facts.mu.Lock()
	facts.readErr = &generation.Error{Code: generation.ErrUnavailable}
	facts.mu.Unlock()
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err == nil ||
		errors.Is(err, chat.ErrTurnBackgroundUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

// A background Task that fails after the Agent's last reply is listed once, so
// the next turn can tell the person what failed and why; a later turn does not
// repeat it.
func TestBackgroundPromptListsAFailedTaskAfterTheLastReply(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	schema := backgroundSchema(t)
	o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "failure")
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.mu.Unlock()
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	executor.set(taskID, generation.TaskFailed)
	facts.mu.Lock()
	facts.finished[taskID] = time.Now()
	facts.failures[taskID] = &generation.Failure{Class: generation.FailureRejected, SafeDetail: "upstream rejected"}
	facts.mu.Unlock()

	agent := &backgroundContextAgent{}
	next := backgroundOrchestrator(t, service, schema, executor, facts, agent)
	second, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: command.SessionID, Content: "did it work?"})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: command.SessionID, AssistantMessageID: second.ID}); err != nil {
		t.Fatal(err)
	}
	system := agent.lastSystem()
	want := strings.NewReplacer("{task_id}", taskID, "{capability}", "text-to-image", "{model}", "configured-image-model",
		"{status}", string(generation.TaskFailed)+" ("+string(generation.FailureRejected)+"): upstream rejected").
		Replace(schema.Agent.BackgroundWait.TaskLineTemplate)
	if !strings.Contains(system, want) {
		t.Fatalf("the Agent was not told about the failed Task:\n%s", system)
	}
}

// #1029: an import refusal keeps only a diagnostic name in SafeDetail; the
// Agent is told the Schema's reason (with its {detail} filled), never the name.
func TestBackgroundPromptWritesAPlatformNamedReasonFromTheSchema1029(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if facts.texts, err = catalog.NewTextLocalizer(product.Application()); err != nil {
		t.Fatal(err)
	}
	schema := backgroundSchema(t)
	o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "import failure")
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.mu.Unlock()
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	executor.set(taskID, generation.TaskFailed)
	facts.mu.Lock()
	facts.finished[taskID] = time.Now()
	facts.failures[taskID] = &generation.Failure{Class: generation.FailureInvalidInput, SafeDetail: "model_import.format_mismatch",
		Reason: "failure.reason.import_format_mismatch", ReasonArg: "PLY"}
	facts.mu.Unlock()

	agent := &backgroundContextAgent{}
	next := backgroundOrchestrator(t, service, schema, executor, facts, agent)
	second, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: command.SessionID, Content: "did it work?"})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: command.SessionID, AssistantMessageID: second.ID}); err != nil {
		t.Fatal(err)
	}
	system := agent.lastSystem()
	reason := strings.ReplaceAll(product.Application().Content.Messages["failure.reason.import_format_mismatch"], "{detail}", "PLY")
	if reason == "" || !strings.Contains(system, string(generation.FailureInvalidInput)+"): "+reason) {
		t.Fatalf("the Agent was not told the Schema reason %q:\n%s", reason, system)
	}
	if strings.Contains(system, "model_import.format_mismatch") {
		t.Fatalf("the Agent was told the diagnostic name:\n%s", system)
	}
}

// #1169: a Task whose adapter is not registered fails with the Schema reason
// (internal, not retryable). The Agent is told that reason in the session's
// language: no Go-side Chinese sentence in an English session, and never the
// diagnostic name or an adapter key.
func TestBackgroundPromptTellsAnUnregisteredAdapterInTheSessionLanguage1169(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		locale, catalogLocale string
		wantChinese           bool
	}{
		{locale: "", catalogLocale: "zh-CN", wantChinese: true},
		{locale: "en", catalogLocale: "en", wantChinese: false},
	} {
		t.Run("locale="+test.locale, func(t *testing.T) {
			ctx := context.Background()
			service := newChatService(t, newMemoryChatRepository())
			executor := newWaitingExecutor()
			facts := newBackgroundFacts()
			if facts.texts, err = catalog.NewTextLocalizer(product.Application()); err != nil {
				t.Fatal(err)
			}
			schema := backgroundSchema(t)
			o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
			command, taskID := waitingTurn(t, service, o, "adapter missing")
			facts.mu.Lock()
			facts.queued[taskID] = true
			facts.mu.Unlock()
			if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
				t.Fatal(err)
			}
			if err := o.Process(ctx, command); err != nil {
				t.Fatal(err)
			}
			executor.set(taskID, generation.TaskFailed)
			facts.mu.Lock()
			facts.finished[taskID] = time.Now()
			facts.failures[taskID] = &generation.Failure{Class: generation.FailureInternal, SafeDetail: "adapter_unregistered",
				Reason: generation.FailureReasonAdapterUnavailable}
			facts.mu.Unlock()

			agent := &backgroundContextAgent{}
			next := backgroundOrchestrator(t, service, schema, executor, facts, agent)
			second, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: command.SessionID,
				Content: "did it work?", Options: chat.TurnOptions{Locale: test.locale}})
			if err != nil {
				t.Fatal(err)
			}
			if err := next.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: command.SessionID,
				AssistantMessageID: second.ID}); err != nil {
				t.Fatal(err)
			}
			system := agent.lastSystem()
			var reason string
			if test.catalogLocale == "en" {
				reason = product.Application().Localization.Bundles["en"].Messages[generation.FailureReasonAdapterUnavailable]
			} else {
				reason = product.Application().Content.Messages[generation.FailureReasonAdapterUnavailable]
			}
			if reason == "" || !strings.Contains(system, string(generation.FailureInternal)+"): "+reason) {
				t.Fatalf("the Agent was not told the Schema reason %q:\n%s", reason, system)
			}
			if strings.Contains(system, "adapter_unregistered") || strings.Contains(system, "未注册") {
				t.Fatalf("the Agent was told the diagnostic name or the old sentence:\n%s", system)
			}
			if !test.wantChinese {
				line := system[strings.Index(system, string(generation.FailureInternal)+"): "):]
				if end := strings.IndexByte(line, '\n'); end >= 0 {
					line = line[:end]
				}
				for _, r := range line {
					if r >= 0x4e00 && r <= 0x9fff {
						t.Fatalf("an English session got Chinese in the failure line: %q", line)
					}
				}
			}
		})
	}
}

// The time ordering that decides whether a failed Task is news is covered by
// TestBackgroundTaskVisible: this service's test clock is fixed, so every
// message here carries the same time.
