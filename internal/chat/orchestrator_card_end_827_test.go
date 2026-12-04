package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #827: one reply wrote its findings twice. The model wrote them, opened a
// choice card, and the round after the card's receipt wrote them again in new
// words and listed the card's options; the public message joins every round's
// text, so the person read it twice. An open card is the last word of a reply:
// a round whose only call opened a card ends the reply when it already has
// text. Everything else keeps its follow-up round.

type cardRound827 struct {
	text  string
	calls []string // call kinds: "card" opens a card, "fail" is refused, any other is a plain tool
}

// cardAgent827 plays the rounds in order and counts how often it was asked.
type cardAgent827 struct {
	mu       sync.Mutex
	rounds   []cardRound827
	index    int
	toolName string
}

func (agent *cardAgent827) Stream(_ context.Context, _ agents.Request, emit func(agents.Delta) error) (agents.Completion, error) {
	agent.mu.Lock()
	if agent.index >= len(agent.rounds) {
		agent.mu.Unlock()
		return agents.Completion{}, errors.New("card agent: no scripted round left")
	}
	round := agent.rounds[agent.index]
	agent.index++
	agent.mu.Unlock()
	if round.text != "" {
		if err := emit(agents.Delta{Content: round.text}); err != nil {
			return agents.Completion{}, err
		}
	}
	completion := agents.Completion{Content: round.text}
	for index, kind := range round.calls {
		completion.ToolCalls = append(completion.ToolCalls, agents.ToolCall{
			ID:   fmt.Sprintf("gateway-%d-%d", agent.index, index),
			Name: agent.toolName, Arguments: []byte(`{"prompt":"` + kind + `"}`),
		})
	}
	return completion, nil
}

func (agent *cardAgent827) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "标题"}, nil
}

func (agent *cardAgent827) asked() int {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	return agent.index
}

// cardExecutor827 answers by the kind the script put in the call's prompt: a
// card-opening call, a refused one, or an ordinary read-only tool.
type cardExecutor827 struct{}

func (cardExecutor827) Execute(
	_ context.Context, command chat.ToolCommand, _ func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	var arguments struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(command.Call.Arguments, &arguments); err != nil {
		return chat.ToolResult{}, err
	}
	switch arguments.Prompt {
	case "card":
		return chat.ToolResult{AgentContent: `{"choice_required":true}`, NoSubmission: true, ChoiceOpened: true}, nil
	case "fail":
		return chat.ToolResult{Error: "choice card not opened", NoSubmission: true}, nil
	case "broken":
		return chat.ToolResult{NoSubmission: true}, errors.New("card executor: tool broke")
	}
	return chat.ToolResult{AgentContent: `{"ok":true}`}, nil
}

func runCardReply827(t *testing.T, rounds []cardRound827) (stored string, asked int, turn chat.Turn) {
	t.Helper()
	service := newChatService(t, newMemoryChatRepository())
	schema := configuredChatSchema(t)
	agent := &cardAgent827{rounds: rounds, toolName: schema.Tools[0].Name}
	orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: service, Schema: schema, Model: "configured-model", Agent: agent, Tools: cardExecutor827{},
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

const findings827 = "这一步没能提交，原因如实说明：模型文件超过了重拓扑的上限。我在下面卡片里给了几个方向，你选一个我就接着走。"

func TestReplyEndsAtTheCardItOpened_827(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"card"}},
		{text: "这一步没有提交，原因如实说明：模型文件超过了重拓扑的上限。我已经开了一张方向卡：1. 重做 2. 降档"},
	})
	if asked != 1 {
		t.Fatalf("the Agent was asked %d times; the card ends the reply after the first round", asked)
	}
	if stored != findings827 {
		t.Fatalf("reply = %q, want only the text before the card %q", stored, findings827)
	}
	if turn.State != "configured-turn-done" {
		t.Fatalf("turn state = %q, want it done", turn.State)
	}
}

func TestReplyWithoutTextBeforeTheCardStillGetsItsFollowUp_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{calls: []string{"card"}},
		{text: "我开了一张卡，请在卡上选一个。"},
	})
	if asked != 2 || stored != "我开了一张卡，请在卡上选一个。" {
		t.Fatalf("asked %d times, reply %q; a bare card keeps its follow-up round", asked, stored)
	}
}

func TestReplyWithOtherCallsNextToTheCardKeepsItsFollowUp_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"card", "read"}},
		{text: "另外读到的结果是 ok。"},
	})
	if asked != 2 || stored != findings827+"\n\n另外读到的结果是 ok。" {
		t.Fatalf("asked %d times, reply %q; the other call's result still needs its follow-up round", asked, stored)
	}
}

func TestRefusedCardDoesNotEndTheReply_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"fail"}},
		{text: "卡没有打开，请直接回答。"},
	})
	if asked != 2 || stored != findings827+"\n\n卡没有打开，请直接回答。" {
		t.Fatalf("asked %d times, reply %q; a card that did not open leaves the model to react", asked, stored)
	}
}

func TestPlainToolRoundKeepsItsFollowUp_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{text: "我先看一下。", calls: []string{"read"}},
		{text: "看完了：一切正常。"},
	})
	if asked != 2 || stored != "我先看一下。\n\n看完了：一切正常。" {
		t.Fatalf("asked %d times, reply %q; only a card ends a reply early", asked, stored)
	}
}

// The ending also holds after rounds of other tools: the reply's text so far
// is what counts, not the round's own.
func TestCardAfterAnEarlierRoundEndsTheReply_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{text: "先看一下。", calls: []string{"read"}},
		{calls: []string{"card"}},
		{text: fmt.Sprintf("不该出现：%s", findings827)},
	})
	if asked != 2 || stored != "先看一下。" {
		t.Fatalf("asked %d times, reply %q; the card of a later round ends the reply too", asked, stored)
	}
}

// A card the turn opened is the reply's content: the follow-up round that the
// bare card (or the card next to another call) still gets writes nothing, as
// the prompt asks, and that is neither an empty reply nor a missing result.
func wantCardStands827(t *testing.T, stored string, turn chat.Turn, want string) {
	t.Helper()
	messages := configuredChatSchema(t).Presentation.Messages
	if stored != want {
		t.Fatalf("reply = %q, want the text written before the card %q and nothing else", stored, want)
	}
	for _, note := range []string{messages.AgentEmptyResponse, messages.NoResult} {
		if note != "" && strings.Contains(stored, note) {
			t.Fatalf("reply = %q carries the note %q beside a card that stands", stored, note)
		}
	}
	wantTurnEnd(t, turn, "configured-turn-done", configuredEndReasons.Completed)
}

func TestSilentFollowUpAfterABareCardIsNotAnEmptyReply_827(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{calls: []string{"card"}},
		{},
	})
	if asked != 2 {
		t.Fatalf("asked %d times; a bare card keeps its follow-up round", asked)
	}
	wantCardStands827(t, stored, turn, "")
}

func TestSilentFollowUpAfterTheCardNextToAnotherCallIsNotAnEmptyReply_827(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"card", "read"}},
		{},
	})
	if asked != 2 {
		t.Fatalf("asked %d times; the other call's result still needs its follow-up round", asked)
	}
	wantCardStands827(t, stored, turn, findings827)
}

// The card of an earlier round counts for the later rounds of the turn too.
func TestSilentRoundAfterAnEarlierCardIsNotAnEmptyReply_827(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"card", "read"}},
		{calls: []string{"read"}},
		{},
	})
	if asked != 3 {
		t.Fatalf("asked %d times", asked)
	}
	wantCardStands827(t, stored, turn, findings827)
}

// Without an opened card a silent follow-up is still an empty reply: the
// fallback covers the card only.
func TestSilentFollowUpWithoutACardStillReportsAnEmptyReply_827(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{text: "我先看一下。", calls: []string{"read"}},
		{},
	})
	empty := configuredChatSchema(t).Presentation.Messages.AgentEmptyResponse
	if asked != 2 || !strings.HasPrefix(stored, "我先看一下。") || !strings.Contains(stored, empty) {
		t.Fatalf("asked %d times, reply %q; want the empty-response note", asked, stored)
	}
	wantTurnEnd(t, turn, "configured-turn-done", configuredEndReasons.EmptyResponse)
}

// A card that was refused is no card: the silent follow-up that follows is
// still an empty reply.
func TestSilentFollowUpAfterARefusedCardStillReportsAnEmptyReply_827(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"fail"}},
		{},
	})
	empty := configuredChatSchema(t).Presentation.Messages.AgentEmptyResponse
	if asked != 2 || !strings.HasPrefix(stored, findings827) || !strings.Contains(stored, empty) {
		t.Fatalf("asked %d times, reply %q; want the empty-response note", asked, stored)
	}
	wantTurnEnd(t, turn, "configured-turn-done", configuredEndReasons.EmptyResponse)
}

// A card that opened does not hide a failure of the turn: a call next to it
// that broke keeps the silent follow-up an empty reply.
func TestSilentFollowUpAfterTheCardNextToABrokenCallStillReportsAnEmptyReply_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"card", "broken"}},
		{},
	})
	empty := configuredChatSchema(t).Presentation.Messages.AgentEmptyResponse
	if asked != 2 || !strings.HasPrefix(stored, findings827) || !strings.Contains(stored, empty) {
		t.Fatalf("asked %d times, reply %q; want the empty-response note", asked, stored)
	}
}

// Nor does it hide a follow-up request that broke: a bare card whose follow-up
// failed still says the reply has no result.
func TestBrokenFollowUpAfterABareCardStillSaysNoResult_827(t *testing.T) {
	stored, asked, _ := runCardReply827(t, []cardRound827{
		{calls: []string{"card"}},
	})
	noResult := configuredChatSchema(t).Presentation.Messages.NoResult
	if asked != 1 || noResult == "" || !strings.Contains(stored, noResult) {
		t.Fatalf("asked %d times, reply %q; want the no-result note %q", asked, stored, noResult)
	}
}

// Only a card that was really opened marks its result: a refused or invalid
// call stores nothing and leaves the reply to its follow-up round.
func TestAskChoiceMarksOnlyAnOpenedCard_827(t *testing.T) {
	service, ctx := openOneStepService(t)
	arguments := chat.AskChoiceArguments{Kind: "next_step", Options: []chat.ChoiceOptionInput{
		{ID: "keep", Label: "保留 GPT Image"}, {ID: "switch", Label: "改用 Nano Banana 2"},
	}}
	opened, err := service.AskChoice(ctx, oneStepCommand("turn-1"), oneStepNextStepKind(), arguments)
	if err != nil || opened.Error != "" || !opened.ChoiceOpened {
		t.Fatalf("opened card = %+v %v; want ChoiceOpened", opened, err)
	}
	second := oneStepCommand("turn-1")
	second.Call = agents.ToolCall{ID: "call-turn-1-again", Name: "ask_choice"}
	refused, _ := service.AskChoice(ctx, second, oneStepNextStepKind(), arguments)
	if refused.ChoiceOpened {
		t.Fatalf("a refused second card is marked opened: %+v", refused)
	}
	invalid, _ := service.AskChoice(ctx, oneStepCommand("turn-2"), oneStepNextStepKind(), chat.AskChoiceArguments{Kind: "next_step"})
	if invalid.ChoiceOpened {
		t.Fatalf("a card with no options is marked opened: %+v", invalid)
	}
	// A later reply's card supersedes the first; the first call replayed gets
	// its stored card back, which no longer waits for the person.
	later, err := service.AskChoice(ctx, oneStepCommand("turn-2"), oneStepNextStepKind(), arguments)
	if err != nil || !later.ChoiceOpened {
		t.Fatalf("later card = %+v %v; want ChoiceOpened", later, err)
	}
	replayed, err := service.AskChoice(ctx, oneStepCommand("turn-1"), oneStepNextStepKind(), arguments)
	if err != nil || replayed.ChoiceOpened {
		t.Fatalf("a replayed call whose card was superseded is marked opened: %+v %v", replayed, err)
	}
}
