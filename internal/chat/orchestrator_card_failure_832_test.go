package chat_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #832 item 4: failure first, the fallback must not swallow it. A reply that
// ends at an open card, whose follow-up round wrote nothing, says which step
// of the card's round failed; every other result keeps the silent card.

// failureExecutor832 answers by the kind in the call's prompt, on top of the
// kinds cardExecutor827 knows.
type failureExecutor832 struct{ cardExecutor827 }

func (executor failureExecutor832) Execute(
	ctx context.Context, command chat.ToolCommand, observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	var arguments struct {
		Prompt     string `json:"prompt"`
		OfferingID string `json:"offering_id"`
	}
	if err := json.Unmarshal(command.Call.Arguments, &arguments); err != nil {
		return chat.ToolResult{}, err
	}
	kind := arguments.Prompt
	if kind == "" {
		// A tool whose declared arguments need an offering_id carries the kind there.
		kind = arguments.OfferingID
	}
	switch kind {
	case "marked":
		// A tool that marks its failure and sets no Error (Failed alone).
		return chat.ToolResult{AgentContent: `{"success":false}`, NoSubmission: true, Failed: true}, nil
	case "failed":
		// What generationtool's failureWithReport returns.
		return chat.ToolResult{Error: "upstream refused", AgentContent: `{"success":false,"error":"upstream refused"}`,
			NoSubmission: true, Failed: true}, nil
	case "denied":
		// The person refused the approval: plain text, no Error, no failure.
		return chat.ToolResult{AgentContent: "用户拒绝了这一步的批准。", NoSubmission: true}, nil
	case "question":
		// A question for the person carried in Error (confirmSource).
		return chat.ToolResult{Error: "要改用另一个模型吗？", AgentContent: `{"source_confirmation_required":true}`,
			NoSubmission: true, NotFailure: true}, nil
	case "cardfalse":
		// A card opened by a tool is a success:false result without Error.
		return chat.ToolResult{AgentContent: `{"success":false,"choice_required":true}`, NoSubmission: true, ChoiceOpened: true}, nil
	}
	if arguments.Prompt == "" {
		command.Call.Arguments = []byte(`{"prompt":"` + kind + `"}`)
	}
	return executor.cardExecutor827.Execute(ctx, command, observe)
}

func runFailureReply832(t *testing.T, rounds []cardRound827) (stored string, asked int, turn chat.Turn) {
	t.Helper()
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	agent := &cardAgent827{rounds: rounds, toolName: schema.Tools[0].Name}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: agent, Tools: failureExecutor832{},
		Capabilities: capabilities1294(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "draw"})
	if err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Process(ctx, chat.ProcessTurn{
		OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID,
	}); err != nil {
		t.Fatal(err)
	}
	orchestrator.WaitForTitles()
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished, err := service.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	return messages[1].Content, agent.asked(), finished
}

// failureNotice832 is the Schema's notice for the tool the script calls.
func failureNotice832(t *testing.T) string {
	t.Helper()
	schema := configuredChatSchema(t)
	notice := schema.Presentation.Messages.CardFailureNotice
	if !strings.Contains(notice, "{step}") {
		t.Fatalf("the Schema's notice %q has no {step}", notice)
	}
	return strings.ReplaceAll(notice, "{step}", publicStep1294(t, schema.Tools[0].PendingCapability))
}

func wantNoticeAfterCard832(t *testing.T, stored string, turn chat.Turn) {
	t.Helper()
	notice := failureNotice832(t)
	if !strings.HasPrefix(stored, findings827+"\n\n"+notice) {
		t.Fatalf("reply = %q, want the text before the card, then the notice %q", stored, notice)
	}
	if strings.Contains(stored, "{") {
		t.Fatalf("reply = %q carries an unfilled placeholder", stored)
	}
	messages := configuredChatSchema(t).Presentation.Messages
	for _, note := range []string{messages.AgentEmptyResponse, messages.NoResult} {
		if note != "" && strings.Contains(stored, note) {
			t.Fatalf("reply = %q carries %q beside a card that stands", stored, note)
		}
	}
	// The card stands and the person can go on: the turn is done, not failed.
	wantTurnEnd(t, turn, "configured-turn-done", configuredEndReasons.Completed)
}

func wantSilentCard832(t *testing.T, stored string, turn chat.Turn) {
	t.Helper()
	wantCardStands827(t, stored, turn, findings827)
	if strings.Contains(stored, failureNotice832(t)) || strings.Contains(stored, "没有做成") {
		t.Fatalf("reply = %q says a step failed, want the silent card", stored)
	}
}

// The card's round has another tool that failed with an Error text (the form of
// most tools), and the follow-up round writes nothing: the reply names the
// failed step.
func TestFailedToolNextToTheCardIsToldWhenTheFollowUpIsSilent_832(t *testing.T) {
	stored, asked, turn := runFailureReply832(t, []cardRound827{
		{text: findings827, calls: []string{"card", "fail"}},
		{},
	})
	if asked != 2 {
		t.Fatalf("asked %d times, want the card's round and its follow-up", asked)
	}
	wantNoticeAfterCard832(t, stored, turn)
}

// The failure may come before the card in the round, and may be marked with
// Failed alone or with Failed and an Error (generationtool's failures).
func TestFailedMarkIsEnoughAndOrderDoesNotMatter_832(t *testing.T) {
	for name, calls := range map[string][]string{
		"marked only":      {"card", "marked"},
		"failed result":    {"failed", "card"},
		"failed and error": {"card", "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			stored, _, turn := runFailureReply832(t, []cardRound827{
				{text: findings827, calls: calls},
				{},
			})
			wantNoticeAfterCard832(t, stored, turn)
		})
	}
}

// A follow-up that does write something is the model's own account: no notice.
func TestNoticeIsNotAddedWhenTheFollowUpWrites_832(t *testing.T) {
	stored, _, _ := runFailureReply832(t, []cardRound827{
		{text: findings827, calls: []string{"card", "fail"}},
		{text: "另一步没有成功，请先在卡上选。"},
	})
	if want := findings827 + "\n\n另一步没有成功，请先在卡上选。"; stored != want {
		t.Fatalf("reply = %q, want %q", stored, want)
	}
}

// The person's own refusal of an approval is plain text, not a failure; a
// card that is itself success:false, and a question put to the person, are
// not failures either (#700: no notice, nothing to interrupt).
func TestNoNoticeForARefusedApprovalAnOpenedCardOrAQuestion_832(t *testing.T) {
	for name, calls := range map[string][]string{
		"approval refused by the person": {"card", "denied"},
		"card with success false":        {"cardfalse", "read"},
		"question for the person":        {"card", "question"},
		"ordinary success":               {"card", "read"},
	} {
		t.Run(name, func(t *testing.T) {
			stored, asked, turn := runFailureReply832(t, []cardRound827{
				{text: findings827, calls: calls},
				{},
			})
			if asked != 2 {
				t.Fatalf("asked %d times, want the card's round and its follow-up", asked)
			}
			wantSilentCard832(t, stored, turn)
		})
	}
}

// A failure of an earlier round, done again in the next round, is not told:
// the record is the round's, not the turn's. Nor is the same tool failing in
// a round whose follow-up wrote text.
func TestFailureOfAnEarlierRoundIsNotTold_832(t *testing.T) {
	stored, asked, turn := runFailureReply832(t, []cardRound827{
		{text: findings827, calls: []string{"fail"}},
		{calls: []string{"card", "read"}},
		{},
	})
	if asked != 3 {
		t.Fatalf("asked %d times, want three rounds", asked)
	}
	wantSilentCard832(t, stored, turn)
}

// The same tool failing and then succeeding in the round after: the success
// round starts the record again.
func TestSameToolSucceedingLaterIsNotTold_832(t *testing.T) {
	stored, _, turn := runFailureReply832(t, []cardRound827{
		{text: findings827, calls: []string{"fail"}},
		{calls: []string{"read", "card"}},
		{},
	})
	wantSilentCard832(t, stored, turn)
}

// No card, no notice: a failed tool and a silent follow-up is still the empty
// reply of #638, and says so.
func TestFailureWithoutACardKeepsTheEmptyReplyNote_832(t *testing.T) {
	stored, _, _ := runFailureReply832(t, []cardRound827{
		{text: findings827, calls: []string{"fail"}},
		{},
	})
	messages := configuredChatSchema(t).Presentation.Messages
	if !strings.Contains(stored, messages.AgentEmptyResponse) {
		t.Fatalf("reply = %q, want the empty-response note", stored)
	}
	if strings.Contains(stored, failureNotice832(t)) {
		t.Fatalf("reply = %q carries the card notice without a card", stored)
	}
}

// A tool that fails as a Go error still fails the turn, as before: the card
// does not stand and no notice stands in for the turn's own failure note.
func TestToolErrorPathIsUnchanged_832(t *testing.T) {
	stored, _, turn := runFailureReply832(t, []cardRound827{
		{text: findings827, calls: []string{"card", "broken"}},
		{},
	})
	if turn.State == "configured-turn-done" && turn.EndReason == configuredEndReasons.Completed {
		t.Fatalf("turn ended as %q/%q, a failed tool call fails the turn", turn.State, turn.EndReason)
	}
	if strings.Contains(stored, failureNotice832(t)) {
		t.Fatalf("reply = %q carries the card notice on the failed path", stored)
	}
}

// The failed steps of a round are recorded once per tool, in order, and the
// next round's checkpoint starts without them.
func TestFailedStepsAreRecordedPerRoundAndOncePerTool_832(t *testing.T) {
	rounds := []cardRound827{
		{text: findings827, calls: []string{"fail", "failed", "card"}},
		{},
	}
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	agent := &cardAgent827{rounds: rounds, toolName: schema.Tools[0].Name}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: agent, Tools: failureExecutor832{},
		Capabilities: capabilities1294(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "draw"})
	if err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID}); err != nil {
		t.Fatal(err)
	}
	orchestrator.WaitForTitles()
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Two failed calls of one tool name it once.
	if got := strings.Count(messages[1].Content, publicStep1294(t, schema.Tools[0].PendingCapability)); got != 1 {
		t.Fatalf("reply = %q names the step %d times, want once", messages[1].Content, got)
	}
}

// --- a turn that suspended after the round and woke up ---

// failureWakeAgent plays: round one writes the findings and calls a card, a
// failing tool and a paid tool that waits for its Task; after the wake the
// follow-up writes nothing.
type failureWakeAgent struct {
	control, generate string
	requests          int
}

func (agent *failureWakeAgent) Stream(_ context.Context, _ agents.Request, emit func(agents.Delta) error) (agents.Completion, error) {
	agent.requests++
	if agent.requests > 1 {
		return agents.Completion{}, nil
	}
	if err := emit(agents.Delta{Content: findings827}); err != nil {
		return agents.Completion{}, err
	}
	return agents.Completion{Content: findings827, ToolCalls: []agents.ToolCall{
		{ID: "card", Name: agent.control, Arguments: []byte(`{"offering_id":"card","params":{}}`)},
		{ID: "fail", Name: agent.control, Arguments: []byte(`{"offering_id":"fail","params":{}}`)},
		{ID: "paid", Name: agent.generate, Arguments: []byte(`{"prompt":"paint"}`)},
	}}, nil
}

func (*failureWakeAgent) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "标题"}, nil
}

type failureWakeExecutor struct {
	*waitingExecutor
	generate string
}

func (executor failureWakeExecutor) Execute(
	ctx context.Context, command chat.ToolCommand, observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	if command.Call.Name == executor.generate {
		return executor.waitingExecutor.Execute(ctx, command, observe)
	}
	return failureExecutor832{}.Execute(ctx, command, observe)
}

// The failure of the card's round survives a wait: the turn suspends on a Task
// of the same round, wakes, and its silent follow-up still names the step.
func TestFailedStepSurvivesSuspensionAndWake_832(t *testing.T) {
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	service := newChatServiceWith(t, repository, nil)
	service.SetChoices(repository, 20)
	schema := configuredChatSchema(t)
	waiting := newWaitingExecutor()
	agent := &failureWakeAgent{control: "set_params", generate: "refine_image"}
	build := func() *chat.Orchestrator {
		orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
			Service: service, Schema: schema, Model: "model", Agent: agent,
			Tools: failureWakeExecutor{waitingExecutor: waiting, generate: "refine_image"}, TaskGet: waiting.get,
			Texts: texts1294(t),
		})
		if err != nil {
			t.Fatal(err)
		}
		return orchestrator
	}
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "draw"})
	if err != nil {
		t.Fatal(err)
	}
	// The card the first run opened, as the card's tool stores it.
	createCard832(t, repository, session.ID, assistant.ID, "card", "ask_choice",
		func(choice *chat.Choice) { choice.Kind, choice.Capability = "next_step", "next_step" })
	command := chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID}
	if err := build().Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if turn.State != service.TurnWaitingTaskState() {
		t.Fatalf("turn state = %q, want it waiting for the Task", turn.State)
	}
	if got := turn.Checkpoint.FailedSteps; len(got) != 1 || got[0] != "set_params" {
		t.Fatalf("stored failed steps = %v, want [set_params]", got)
	}
	// A new process wakes it: the recorder of the first run is gone, the stored
	// checkpoint and the stored card are what is left.
	woken := build()
	waiting.set("task-"+session.ID, generation.TaskSucceeded)
	if err := woken.ScanWaitingTasks(ctx); err != nil {
		t.Fatal(err)
	}
	if err := woken.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	woken.WaitForTitles()
	messages, err := service.ListMessages(ctx, "owner-a", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored := messages[1].Content
	notice := strings.ReplaceAll(schema.Presentation.Messages.CardFailureNotice, "{step}",
		unnamedStep1294(t))
	if !strings.Contains(stored, notice) {
		t.Fatalf("reply = %q, want the notice %q after the wake", stored, notice)
	}
	if strings.Contains(stored, schema.Presentation.Messages.AgentEmptyResponse) {
		t.Fatalf("reply = %q, a card that waits is no empty reply", stored)
	}
	finished, err := service.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantTurnEnd(t, finished, "configured-turn-done", configuredEndReasons.Completed)
}

// --- a registered card the round's tools answered no longer stands ---

// settlingExecutor832 answers the session's pending card the way a tool that
// runs the step the card offered does (settleChoice), for the "settle" kind.
type settlingExecutor832 struct {
	failureExecutor832
	store chat.ChoiceStore
}

func (executor settlingExecutor832) Execute(
	ctx context.Context, command chat.ToolCommand, observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	if strings.Contains(string(command.Call.Arguments), `"settle"`) {
		choices, err := executor.store.ListChoices(ctx, command.OwnerID, command.SessionID, 20)
		if err != nil {
			return chat.ToolResult{}, err
		}
		for _, choice := range choices {
			if choice.State != chat.ChoicePending {
				continue
			}
			if _, err := executor.store.AnswerChoice(ctx, command.OwnerID, command.SessionID, choice.ID, chat.ChoiceRecord{
				OptionID: "keep", Source: chat.ChoiceAnsweredByAgent, AnsweredAt: time.Now().UTC(),
			}); err != nil {
				return chat.ToolResult{}, err
			}
		}
		return chat.ToolResult{AgentContent: `{"ok":true}`}, nil
	}
	return executor.failureExecutor832.Execute(ctx, command, observe)
}

// A woken turn registers the card waiting under its reply; when a tool of the
// next round answers that card and the follow-up writes nothing, nothing
// stands any more: the empty reply is told as before (#832), instead of being
// swallowed by a registration that was never taken back.
func TestCardAnsweredByTheRoundsToolsNoLongerStandsForAnEmptyReply_832(t *testing.T) {
	for name, test := range map[string]struct {
		calls    []string
		answered bool
	}{
		"answered by a tool of the round": {[]string{"settle"}, true},
		"still waiting":                   {[]string{"read"}, false},
		// A call registered without a stored card of its own (the second call
		// sharing the reply's model card) does not keep the answered card standing.
		"answered beside a call that shares it": {[]string{"card", "settle"}, true},
	} {
		answered := test.answered
		t.Run(name, func(t *testing.T) {
			repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repository.Close() })
			service := newChatServiceWith(t, repository, nil)
			service.SetChoices(repository, 20)
			schema := configuredChatSchema(t)
			agent := &cardAgent827{rounds: []cardRound827{
				{text: findings827, calls: test.calls},
				{},
			}, toolName: schema.Tools[0].Name}
			orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
				Service: service, Schema: schema, Model: "configured-model", Agent: agent,
				Tools: settlingExecutor832{store: repository},
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			session, err := service.CreateSession(ctx, "owner-a", "Owner", "chat")
			if err != nil {
				t.Fatal(err)
			}
			assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "draw"})
			if err != nil {
				t.Fatal(err)
			}
			createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "process_model",
				func(choice *chat.Choice) { choice.Capability, choice.StepIndex = "rigging", 0 })
			if err := orchestrator.Process(ctx, chat.ProcessTurn{
				OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID,
			}); err != nil {
				t.Fatal(err)
			}
			orchestrator.WaitForTitles()
			messages, err := service.ListMessages(ctx, "owner-a", session.ID)
			if err != nil {
				t.Fatal(err)
			}
			told := strings.Contains(messages[1].Content, schema.Presentation.Messages.AgentEmptyResponse)
			if told != answered {
				t.Fatalf("reply = %q; empty-response note shown = %v, want %v", messages[1].Content, told, answered)
			}
		})
	}
}
