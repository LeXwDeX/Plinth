package generationtool_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #832: every card that waits for the person's answer ends the reply, not only
// ask_choice. A call that opened a card sets ChoiceOpened while the stored card
// is still pending; a replayed call gets back whatever state its stored card
// has now, and an answered or replaced card does not set it.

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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
