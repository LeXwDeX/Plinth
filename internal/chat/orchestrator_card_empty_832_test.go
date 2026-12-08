package chat_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #832: what #827 left of the card that ends a reply.
//
//  1. The follow-up request after an open card says so (Request.CardOpened), so
//     the retry layer does not send the card's silent follow-up again.
//  2. A turn woken after it suspended for a task or an approval, or resumed
//     after a restart, starts a new run with nothing remembered of the card it
//     opened before; the card waiting under the reply counts as opened.

// cardRequestAgent plays cardAgent827's rounds and records, per request, the
// CardOpened flag the orchestrator put on it.
type cardRequestAgent struct {
	*cardAgent827
	mu     sync.Mutex
	opened []bool
}

func (agent *cardRequestAgent) Stream(ctx context.Context, request agents.Request, emit func(agents.Delta) error) (agents.Completion, error) {
	agent.mu.Lock()
	agent.opened = append(agent.opened, request.CardOpened)
	agent.mu.Unlock()
	return agent.cardAgent827.Stream(ctx, request, emit)
}

func (agent *cardRequestAgent) flags() []bool {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	return append([]bool(nil), agent.opened...)
}

// The card a reply opened before its run started (what a woken turn finds):
// none; an ask_choice card, a model confirmation card, a processing choice
// card or a source-provider explanation card still waiting (#832: all of them
// count); or a card that no longer waits - answered, or replaced by a card
// that was answered in turn.
const (
	noCard832 = iota
	pendingCard832
	pendingModelCard832
	pendingProcessingCard832
	pendingSourceProviderCard832
	answeredCard832
	answeredProcessingCard832
	supersededCard832
	otherReplyCard832
)

// createCard832 stores a card under the reply, in the shape the tool that
// opens it gives it: ask_choice has a Kind; the model card, the processing
// card and the explanation card have none.
func createCard832(t *testing.T, repository chat.ChoiceStore, session, reply, callID, tool string, mutate func(*chat.Choice)) chat.Choice {
	t.Helper()
	choice := chat.Choice{
		OwnerID: "owner-a", SessionID: session, AssistantMessageID: reply, CallID: callID,
		ToolName: tool, StepIndex: -1, State: chat.ChoicePending,
		Options: []chat.ChoiceOption{{ID: "keep", Label: "保留", Arguments: json.RawMessage(`{}`)}},
	}
	mutate(&choice)
	stored, err := repository.CreateChoice(context.Background(), choice)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func answerCard832(t *testing.T, repository chat.ChoiceStore, session string, card chat.Choice) {
	t.Helper()
	if _, err := repository.AnswerChoice(context.Background(), "owner-a", session, card.ID, chat.ChoiceRecord{
		OptionID: "keep", Source: chat.ChoiceAnsweredOnCard, AnsweredAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

// runCardTurn832 processes one reply on a sqlite service whose store holds a
// card in the given state under the reply, and returns the stored reply text,
// the flags of the requests and the finished turn.
func runCardTurn832(t *testing.T, rounds []cardRound827, card int) (string, []bool, chat.Turn) {
	t.Helper()
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	service := newChatServiceWith(t, repository, nil)
	service.SetChoices(repository, 20)
	schema := configuredChatSchema(t)
	agent := &cardRequestAgent{cardAgent827: &cardAgent827{rounds: rounds, toolName: schema.Tools[0].Name}}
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
	askChoice := func(choice *chat.Choice) { choice.Kind, choice.Capability = "next_step", "next_step" }
	modelCard := func(choice *chat.Choice) { choice.Capability, choice.DefaultOptionID = "text-to-image", "keep" }
	processingCard := func(choice *chat.Choice) { choice.Capability, choice.StepIndex = "rigging", 0 }
	sourceProviderCard := func(choice *chat.Choice) {
		choice.Capability, choice.StepIndex, choice.Question = "rigging", 0, "这个模型没有同供应商的服务。"
	}
	switch card {
	case pendingCard832:
		createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "ask_choice", askChoice)
	case pendingModelCard832:
		createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "refine_image", modelCard)
	case pendingProcessingCard832:
		createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "process_model", processingCard)
	case pendingSourceProviderCard832:
		createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "process_model", sourceProviderCard)
	case answeredCard832:
		answerCard832(t, repository, session.ID,
			createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "ask_choice", askChoice))
	case answeredProcessingCard832:
		answerCard832(t, repository, session.ID,
			createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "process_model", processingCard))
	case otherReplyCard832:
		// A card still waits, but under another reply of the session: it is not
		// this reply's content.
		createCard832(t, repository, session.ID, "another-reply", "call-before-the-wait", "process_model", processingCard)
	case supersededCard832:
		// A processing card replaces the ask_choice card, and the person
		// answered it: nothing waits any more.
		createCard832(t, repository, session.ID, assistant.ID, "call-before-the-wait", "ask_choice", askChoice)
		answerCard832(t, repository, session.ID,
			createCard832(t, repository, session.ID, assistant.ID, "call-processing", "process_model", processingCard))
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
	return messages[1].Content, agent.flags(), finished
}

func TestRequestAfterAnOpenCardSaysSo_832(t *testing.T) {
	stored, flags, turn := runCardTurn832(t, []cardRound827{
		{text: findings827, calls: []string{"card", "read"}},
		{},
	}, noCard832)
	if len(flags) != 2 || flags[0] || !flags[1] {
		t.Fatalf("CardOpened of the requests = %v, want the first without and the follow-up with it", flags)
	}
	wantCardStands827(t, stored, turn, findings827)
}

func TestRequestWithoutAnOpenCardDoesNotSayItOpened_832(t *testing.T) {
	_, flags, _ := runCardTurn832(t, []cardRound827{
		{text: "我先看一下。", calls: []string{"read"}},
		{text: "看完了。"},
	}, noCard832)
	if len(flags) != 2 || flags[0] || flags[1] {
		t.Fatalf("CardOpened of the requests = %v, want none", flags)
	}
}

// A refused card is no card, so its follow-up may still be sent again.
func TestRequestAfterARefusedCardDoesNotSayItOpened_832(t *testing.T) {
	_, flags, _ := runCardTurn832(t, []cardRound827{
		{text: findings827, calls: []string{"fail"}},
		{text: "卡没有打开。"},
	}, noCard832)
	if len(flags) != 2 || flags[1] {
		t.Fatalf("CardOpened of the requests = %v, want the follow-up without it", flags)
	}
}

// The turn woke after the wait: this run opened no card, but one the person
// has yet to answer waits under the reply, so the silent follow-up is no
// empty reply and its request says the card is open. Every kind of card that
// waits for an answer counts (#832): ask_choice, the model confirmation card,
// the processing choice card and the source-provider explanation card.
func TestWokenTurnCountsTheCardWaitingUnderItsReply_832(t *testing.T) {
	for name, card := range map[string]int{
		"ask_choice": pendingCard832, "model": pendingModelCard832,
		"processing": pendingProcessingCard832, "source_provider": pendingSourceProviderCard832,
	} {
		t.Run(name, func(t *testing.T) {
			stored, flags, turn := runCardTurn832(t, []cardRound827{
				{text: findings827, calls: []string{"read"}},
				{},
			}, card)
			if len(flags) != 2 || !flags[1] {
				t.Fatalf("CardOpened of the requests = %v, want the follow-up with it", flags)
			}
			wantCardStands827(t, stored, turn, findings827)
			if strings.Contains(stored, configuredChatSchema(t).Presentation.Messages.AgentEmptyResponse) {
				t.Fatalf("reply = %q, a card that waits is no empty reply", stored)
			}
		})
	}
}

// Without a waiting card the same silent follow-up is still an empty reply:
// no card at all, a card already answered (of any kind), one replaced by a
// card that was answered in turn, or a pending card under another reply.
func TestWokenTurnWithoutAWaitingCardStillReportsAnEmptyReply_832(t *testing.T) {
	empty := configuredChatSchema(t).Presentation.Messages.AgentEmptyResponse
	for name, card := range map[string]int{
		"none": noCard832, "answered": answeredCard832, "answered_processing": answeredProcessingCard832,
		"superseded": supersededCard832, "pending_under_another_reply": otherReplyCard832,
	} {
		t.Run(name, func(t *testing.T) {
			stored, flags, _ := runCardTurn832(t, []cardRound827{
				{text: findings827, calls: []string{"read"}},
				{},
			}, card)
			if !strings.Contains(stored, empty) {
				t.Fatalf("reply = %q, want the empty-response note", stored)
			}
			if len(flags) != 2 || flags[1] {
				t.Fatalf("CardOpened of the requests = %v, want the follow-up without it", flags)
			}
		})
	}
}

// Two processing cards of one round replace each other, yet each call opened
// its card when it ran: every call of the round opened one, so the reply ends
// at the card and no follow-up request is sent.
func TestTwoCardsOfOneRoundStillEndTheReplyAtTheCard_832(t *testing.T) {
	stored, asked, turn := runCardReply827(t, []cardRound827{
		{text: findings827, calls: []string{"card", "card"}},
		{text: "不该出现：第二轮重写。"},
	})
	if asked != 1 || stored != findings827 {
		t.Fatalf("asked %d times, reply %q; the round's cards end the reply", asked, stored)
	}
	if turn.State != "configured-turn-done" {
		t.Fatalf("turn state = %q, want it done", turn.State)
	}
}
