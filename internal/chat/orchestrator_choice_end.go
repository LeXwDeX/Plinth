package chat

import (
	"context"
	"strings"
	"sync"

	"github.com/LeXwDeX/Plinth/internal/agents"
)

// #827: an open choice card is the last word of a reply. Without this rule the
// round that follows the card's tool result had the model write the reply
// again - the same findings in new words, then the card's options as a list -
// and the public message joined both rounds, so the person read the text
// twice. A round whose only call opened a card ends the reply when the reply
// already has visible text; the card carries the question and the options.
// Since #832 every card that waits for the person's answer follows this rule:
// ask_choice, the model confirmation card, the processing choice card and the
// source-provider explanation card.

type choiceOpenedContextKey struct{}

// choiceOpenedCalls are the IDs of the calls that opened a card during this
// run of the turn. It lives in the turn's context only: a turn resumed after a
// restart, or woken after it suspended for a task or an approval, starts
// empty and is filled from the store (noteWaitingCards, #832).
type choiceOpenedCalls struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

func withChoiceOpenedCalls(ctx context.Context) (context.Context, *choiceOpenedCalls) {
	opened := &choiceOpenedCalls{ids: map[string]struct{}{}}
	return context.WithValue(ctx, choiceOpenedContextKey{}, opened), opened
}

// noteChoiceOpened records that a call opened a card, for the turn that owns
// the context. A context without the recorder (a tool run outside a turn)
// records nothing.
func noteChoiceOpened(ctx context.Context, callID string) {
	opened, ok := ctx.Value(choiceOpenedContextKey{}).(*choiceOpenedCalls)
	if !ok || opened == nil {
		return
	}
	opened.add(callID)
}

func (opened *choiceOpenedCalls) add(callID string) {
	if callID == "" {
		return
	}
	opened.mu.Lock()
	opened.ids[callID] = struct{}{}
	opened.mu.Unlock()
}

// noteWaitingCards registers, at the start of a run, the card that
// still waits for the person under this reply (#832). A turn woken after it
// suspended for a task or an approval, or resumed after a restart, starts a
// new run whose recorder is empty, so a card the reply opened before the wait
// was forgotten and its silent follow-up round showed as an empty reply. Every
// pending card under the reply counts - ask_choice, model confirmation,
// processing choice and source-provider explanation cards alike, the same
// cards that set ChoiceOpened. A store that cannot be read leaves the recorder
// empty, as before.
func (orchestrator *Orchestrator) noteWaitingCards(ctx context.Context, command ProcessTurn, opened *choiceOpenedCalls) {
	choices, err := orchestrator.service.ListChoices(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return
	}
	for _, choice := range choices {
		if choice.State == ChoicePending && choice.AssistantMessageID == command.AssistantMessageID {
			opened.add(choice.CallID)
		}
	}
}

// forgetAnsweredCards drops, after a round of tools, the registered cards that
// were answered meanwhile (#832): a tool of the round may run the step a card
// offered and settle it, and a reply whose only card was answered no longer
// ends at a card. A card replaced by a newer one stays registered while the
// newer card waits. Some registrations name no stored card of their own (a
// second call that shares the reply's open model card, an older card replaced
// by a newer one): once the reply has answered cards and none still waits,
// they are dropped too, so an answered card cannot keep standing through them.
// A store that cannot be read changes nothing.
func (orchestrator *Orchestrator) forgetAnsweredCards(ctx context.Context, command ProcessTurn, opened *choiceOpenedCalls) {
	if !opened.any() {
		return
	}
	choices, err := orchestrator.service.ListChoices(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return
	}
	pending := false
	var answered []string
	for _, choice := range choices {
		if choice.AssistantMessageID != command.AssistantMessageID {
			continue
		}
		switch choice.State {
		case ChoicePending:
			pending = true
		case ChoiceAnswered:
			answered = append(answered, choice.CallID)
		}
	}
	if !pending && len(answered) > 0 {
		opened.clear()
		return
	}
	for _, callID := range answered {
		opened.forget(callID)
	}
}

func (opened *choiceOpenedCalls) forget(callID string) {
	opened.mu.Lock()
	delete(opened.ids, callID)
	opened.mu.Unlock()
}

func (opened *choiceOpenedCalls) clear() {
	opened.mu.Lock()
	clear(opened.ids)
	opened.mu.Unlock()
}

// onlyOpened reports whether every call of the round opened a card (and the
// round has a call at all).
func (opened *choiceOpenedCalls) onlyOpened(calls []agents.ToolCall) bool {
	if opened == nil || len(calls) == 0 {
		return false
	}
	opened.mu.Lock()
	defer opened.mu.Unlock()
	for _, call := range calls {
		if _, ok := opened.ids[call.ID]; !ok {
			return false
		}
	}
	return true
}

// any reports whether a call of this run opened a card, or a card opened
// before the run still waited under the reply when it started (#832).
func (opened *choiceOpenedCalls) any() bool {
	if opened == nil {
		return false
	}
	opened.mu.Lock()
	defer opened.mu.Unlock()
	return len(opened.ids) > 0
}

// endsAtCard reports whether the reply ends at the card its last round opened:
// the round's calls all opened one, and the reply already says something. A
// reply with no visible text still gets its follow-up round, so the person is
// not left with a bare card.
func (opened *choiceOpenedCalls) endsAtCard(calls []agents.ToolCall, replyText string) bool {
	return strings.TrimSpace(replyText) != "" && opened.onlyOpened(calls)
}

// failedStep reports whether a tool result says its step did not get done
// (#832): the tool marked it Failed, or it carries an Error text (the
// historical form of most tools). A result that only opened a card, one the
// tool marked NotFailure (a question for the person), and the person's own
// refusal of an approval (plain text, no Error) are not failures.
func failedStep(result ToolResult) bool {
	if result.ChoiceOpened {
		return false
	}
	return result.Failed || (result.Error != "" && !result.NotFailure)
}
