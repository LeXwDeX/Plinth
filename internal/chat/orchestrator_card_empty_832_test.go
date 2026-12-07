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

// The state of the card a reply opened before its run started (the state a
// woken turn finds): none, still waiting, answered, or replaced by a card
// without a Kind (a processing card, which does not count).
const (
	noCard832 = iota
	pendingCard832
	answeredCard832
	supersededCard832
)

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
	if card != noCard832 {
		opened, err := repository.CreateChoice(ctx, chat.Choice{
			OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID, CallID: "call-before-the-wait",
			ToolName: "ask_choice", Kind: "next_step", Capability: "next_step", StepIndex: -1, State: chat.ChoicePending,
			Options: []chat.ChoiceOption{{ID: "keep", Label: "保留", Arguments: json.RawMessage(`{}`)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		switch card {
		case answeredCard832:
			if _, err := repository.AnswerChoice(ctx, "owner-a", session.ID, opened.ID, chat.ChoiceRecord{
				OptionID: "keep", Source: chat.ChoiceAnsweredOnCard, AnsweredAt: time.Now().UTC(),
			}); err != nil {
				t.Fatal(err)
			}
		case supersededCard832:
			// A card of a processing step (no Kind) replaces it; neither counts.
			if _, err := repository.CreateChoice(ctx, chat.Choice{
				OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: assistant.ID, CallID: "call-processing",
				ToolName: "process_model", Capability: "rigging", StepIndex: 0, State: chat.ChoicePending,
				Options: []chat.ChoiceOption{{ID: "keep", Label: "保留", Arguments: json.RawMessage(`{}`)}},
			}); err != nil {
				t.Fatal(err)
			}
		}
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
// empty reply and its request says the card is open.
func TestWokenTurnCountsTheCardWaitingUnderItsReply_832(t *testing.T) {
	stored, flags, turn := runCardTurn832(t, []cardRound827{
		{text: findings827, calls: []string{"read"}},
		{},
	}, pendingCard832)
	if len(flags) != 2 || !flags[1] {
		t.Fatalf("CardOpened of the requests = %v, want the follow-up with it", flags)
	}
	wantCardStands827(t, stored, turn, findings827)
}

// Without a waiting card the same silent follow-up is still an empty reply:
// no card at all, a card already answered, or one a card without a Kind (a
// processing card) replaced.
func TestWokenTurnWithoutAWaitingCardStillReportsAnEmptyReply_832(t *testing.T) {
	empty := configuredChatSchema(t).Presentation.Messages.AgentEmptyResponse
	for name, card := range map[string]int{"none": noCard832, "answered": answeredCard832, "superseded": supersededCard832} {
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
