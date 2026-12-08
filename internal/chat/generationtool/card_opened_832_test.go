package generationtool_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #832: every card that waits for the person's answer ends the reply, not only
// ask_choice. A call that opened a card sets ChoiceOpened while the stored card
// is still pending; a replayed call gets back whatever state its stored card
// has now, and an answered or replaced card does not set it.

// answeredCardStore is modelCardStore whose CreateChoice hands back the card
// in the state a replay finds it in.
type answeredCardStore struct {
	modelCardStore
	state chat.ChoiceState
}

func (store *answeredCardStore) CreateChoice(ctx context.Context, choice chat.Choice) (chat.Choice, error) {
	stored, err := store.modelCardStore.CreateChoice(ctx, choice)
	stored.State = store.state
	return stored, err
}

func TestModelCardOpenedSetsChoiceOpenedWhilePending_832(t *testing.T) {
	h := newWorkspaceModelHarness(t)
	tool := h.tool(t, "create_concept_sketch")
	store := &modelCardStore{}
	executor := h.executor(t, store)
	// The first call creates the card, the next calls of the reply reuse it:
	// each of them is a call that opened (or shows) the card the reply ends at.
	for _, callID := range []string{"call-1", "call-2"} {
		result, err := executor.Execute(context.Background(),
			h.command(tool, generation.TextToImage, "nano-banana-2", conceptArtBrief(), callID), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !result.ChoiceOpened {
			t.Fatalf("%s: a pending model card must set ChoiceOpened: %+v", callID, result)
		}
	}
	if len(store.created) != 1 {
		t.Fatalf("opened %d cards, want the one shared card", len(store.created))
	}
}

func TestReplayedModelCardAlreadyAnsweredDoesNotSetChoiceOpened_832(t *testing.T) {
	for _, state := range []chat.ChoiceState{chat.ChoiceAnswered, chat.ChoiceSuperseded} {
		t.Run(string(state), func(t *testing.T) {
			h := newWorkspaceModelHarness(t)
			tool := h.tool(t, "create_concept_sketch")
			executor := h.executor(t, &answeredCardStore{state: state})
			result, err := executor.Execute(context.Background(),
				h.command(tool, generation.TextToImage, "nano-banana-2", conceptArtBrief(), "call-1"), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !result.NoSubmission || result.ChoiceOpened {
				t.Fatalf("a %s card must not end the reply: %+v", state, result)
			}
		})
	}
}

// answerCard answers the only card of the session as the person would, on the
// card, so a replay of the call finds it closed.
func (h *processingHarness) answerOnlyCard(cards []chat.Choice, repo interface {
	AnswerChoice(context.Context, string, string, string, chat.ChoiceRecord) (chat.Choice, error)
}) {
	h.t.Helper()
	if len(cards) != 1 || len(cards[0].Options) == 0 {
		h.t.Fatalf("cards = %+v, want one card with options", cards)
	}
	if _, err := repo.AnswerChoice(context.Background(), "owner-a", "session-a", cards[0].ID, chat.ChoiceRecord{
		OptionID: cards[0].Options[0].ID, Source: chat.ChoiceAnsweredOnCard, AnsweredAt: time.Now().UTC(),
	}); err != nil {
		h.t.Fatal(err)
	}
}

func TestProcessingChoiceCardSetsChoiceOpenedWhilePending_832(t *testing.T) {
	h, repo := choiceHarness(t, "auto")
	call := `{"step":"mesh-segmentation","source_task_id":"rodin-1"}`
	result := h.runCall("call-card", "process_model", call)
	if h.content(result)["choice_required"] != true || !result.ChoiceOpened {
		t.Fatalf("an open processing choice card must set ChoiceOpened: %+v", result)
	}
	// The same call replayed after the person answered the card gets the
	// stored, answered card back: nothing waits, so the reply does not end.
	h.answerOnlyCard(h.cards(repo), repo)
	replay := h.runCall("call-card", "process_model", call)
	if replay.ChoiceOpened {
		t.Fatalf("a replayed call whose card was answered must not set ChoiceOpened: %+v", replay)
	}
}

func TestSourceProviderExplanationCardSetsChoiceOpenedWhilePending_832(t *testing.T) {
	h, repo := sourceProviderHarness(t, "auto")
	call := `{"step":"rigging","source_task_id":"tripo-p2","use_default_offering":true}`
	result := h.runCall("call-card", "process_model", call)
	if h.content(result)["source_provider_unavailable"] != true || !result.ChoiceOpened {
		t.Fatalf("an open source-provider explanation card must set ChoiceOpened: %+v", result)
	}
	h.answerOnlyCard(h.cards(repo), repo)
	replay := h.runCall("call-card", "process_model", call)
	if replay.ChoiceOpened {
		t.Fatalf("a replayed call whose card was answered must not set ChoiceOpened: %+v", replay)
	}
}

// Two processing cards of one reply replace each other: each call set
// ChoiceOpened when it created its card, so the round still ends at the card
// (the orchestrator test pins that). Only a replay of the first call (a turn
// resumed after a restart) finds its card superseded and does not set it.
func TestTwoProcessingCardsOfOneReplySupersedeEachOther_832(t *testing.T) {
	h, _ := choiceHarness(t, "auto")
	call := `{"step":"mesh-segmentation","source_task_id":"rodin-1"}`
	first := h.runCall("call-1", "process_model", call)
	second := h.runCall("call-2", "process_model", call)
	if !first.ChoiceOpened || !second.ChoiceOpened {
		t.Fatalf("each call opened its card: first=%v second=%v", first.ChoiceOpened, second.ChoiceOpened)
	}
	if replay := h.runCall("call-1", "process_model", call); replay.ChoiceOpened {
		t.Fatalf("the first card was replaced by the second; its replay must not set ChoiceOpened: %+v", replay)
	}
}

// The reply may end at the model card with no sentence before it, so the card
// carries its own question (Schema text): the workspace model and the
// recommended model by name, no placeholder left, and the same on a replay.
func TestModelCardCarriesItsOwnQuestion_832(t *testing.T) {
	h := newWorkspaceModelHarness(t)
	tool := h.tool(t, "create_concept_sketch")
	store := &modelCardStore{}
	executor := h.executor(t, store)
	for _, callID := range []string{"call-1", "call-2"} {
		if _, err := executor.Execute(context.Background(),
			h.command(tool, generation.TextToImage, "nano-banana-2", conceptArtBrief(), callID), nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.created) != 1 {
		t.Fatalf("opened %d cards, want the one shared card", len(store.created))
	}
	card := store.created[0]
	recommended := card.Options[0].ModelName
	if card.Question == "" || strings.ContainsAny(card.Question, "{}") {
		t.Fatalf("question = %q, want text with every placeholder filled", card.Question)
	}
	if !strings.Contains(card.Question, recommended) || !strings.Contains(card.Question, "Nano Banana 2") {
		t.Fatalf("question = %q, want the workspace model and the recommended %q named", card.Question, recommended)
	}
	if strings.Contains(card.Question, "ask_choice") || strings.Contains(card.Question, "offering") {
		t.Fatalf("question = %q leaks internal wording", card.Question)
	}
}

// #832: without a card store the workspace conflict is the plain refusal that
// asks the person which model to keep (service_confirmation_required). It is a
// question, not a failed step, so a reply that ends at another card does not
// say the step failed.
func TestWorkspaceConflictRefusalIsAQuestionNotAFailure_832(t *testing.T) {
	h := newWorkspaceModelHarness(t)
	tool := h.tool(t, "create_concept_sketch")
	executor := h.executor(t, nil)
	result, err := executor.Execute(context.Background(),
		h.command(tool, generation.TextToImage, "nano-banana-2", conceptArtBrief(), "call-1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.NoSubmission || result.ChoiceOpened || result.Error == "" || !strings.Contains(result.AgentContent, "service_confirmation_required") {
		t.Fatalf("result = %+v, want the plain confirmation refusal", result)
	}
	if !result.NotFailure || result.Failed {
		t.Fatalf("the question about the model counts as a failure: %+v", result)
	}
}
