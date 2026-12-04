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

type choiceOpenedContextKey struct{}

// choiceOpenedCalls are the IDs of the calls that opened a card during this
// run of the turn. It lives in the turn's context only: a turn resumed after a
// restart, or woken after it suspended for a task or an approval, starts
// empty, which only means the follow-up round runs as before.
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
	if !ok || opened == nil || callID == "" {
		return
	}
	opened.mu.Lock()
	opened.ids[callID] = struct{}{}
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

// any reports whether a call of this run opened a card.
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
