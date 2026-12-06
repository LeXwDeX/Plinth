package agents_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
)

// #832: a round sent after a choice card opened may write nothing (the card is
// the reply's last word), so an empty answer to it is not sent again: the
// resend would bill the whole context a second time and could make the model
// write the text before the card once more. The same empty answer to a request
// with no open card is still sent again (#638).
func TestAnEmptyAnswerAfterAnOpenCardIsNotSentAgain_832(t *testing.T) {
	empty := answer{deltas: []agents.Delta{{Thinking: true}}, completion: agents.Completion{ReasoningContent: "r"}}
	var waits []time.Duration
	policy := agents.RetryPolicy{
		MaxAttempts: 3, InitialBackoff: 100 * time.Millisecond, MaxBackoff: time.Second, MaxRetryAfter: time.Second,
		EmptyRetries: 1,
		Wait: func(ctx context.Context, wait time.Duration) error {
			waits = append(waits, wait)
			return ctx.Err()
		},
	}
	sink := func(agents.Delta) error { return nil }

	card := hello("go")
	card.CardOpened = true
	opened := &answersInTurn{answers: []answer{empty}}
	completion, err := agents.NewRetrying(opened, policy).Stream(context.Background(), card, sink)
	if err != nil || !completion.Empty() || opened.calls != 1 || len(waits) != 0 {
		t.Fatalf("open card: %d calls, waits %v, %#v %v; want one request and no backoff", opened.calls, waits, completion, err)
	}

	plain := &answersInTurn{answers: []answer{empty}}
	if _, err := agents.NewRetrying(plain, policy).Stream(context.Background(), hello("go"), sink); err != nil || plain.calls != 2 {
		t.Fatalf("no card: %d calls, %v; want the empty retry kept", plain.calls, err)
	}
}
