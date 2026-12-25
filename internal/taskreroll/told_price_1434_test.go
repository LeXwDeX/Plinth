package taskreroll

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// A request an older release left never told its price. When this release
// replaces it, the price is compared with that of the original task: the reroll
// waits once at a changed price, and the wait that told it is not repeated by a
// later release at the same price (#1434).
func TestARerollLeftByAnOlderReleaseWaitsOnceAtItsPrice1434(t *testing.T) {
	for name, tc := range map[string]struct {
		status executiongrant.Status
		now    string
		waits  bool
	}{
		"pending, changed":     {executiongrant.Pending, "30", true},
		"approved, changed":    {executiongrant.Approved, "30", true},
		"pending, as the task": {executiongrant.Pending, "20", false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			kernel, grants, call := upgradeFixture(t)
			original := kernel.tasks["t1"]
			original.NativeQuote = native("20").Quote
			kernel.tasks["t1"] = original
			kernel.price = native(tc.now)
			first, err := call(ctx)
			if err != nil || first.Waiting == nil {
				t.Fatalf("first = %+v, %v", first, err)
			}
			for id, prepared := range kernel.prepared {
				prepared.RetryOf, prepared.PriceTold = "", false
				kernel.prepared[id] = prepared
			}
			old := grants.byKey[first.Waiting.IdempotencyKey]
			old.Status = tc.status
			grants.byKey[old.IdempotencyKey] = old

			kernel.upgrade()
			grants.autoApprove = true
			got, err := call(ctx)
			if err != nil || (got.Waiting != nil) != tc.waits || (len(kernel.submits) == 0) != tc.waits {
				t.Fatalf("got = %+v, %v, submits = %d", got, err, len(kernel.submits))
			}
			if !tc.waits {
				return
			}
			if !got.Waiting.PriceChanged || got.Waiting.Price.Quote.TotalAmount != tc.now {
				t.Fatalf("waiting = %+v", got.Waiting)
			}
			kernel.upgrade()
			if done, err := call(ctx); err != nil || done.TaskID == "" || len(kernel.submits) != 1 {
				t.Fatalf("done = %+v, %v, submits = %d", done, err, len(kernel.submits))
			}
		})
	}
}

// deletedKernel1434 answers for every key as the kernel does for one that a
// deleted Task holds.
type deletedKernel1434 struct{ *fakeKernel }

func (deletedKernel1434) LookupByIdempotency(context.Context, generation.OwnerID, string) (generation.Task, error) {
	return generation.Task{}, &generation.Error{Code: generation.ErrConflict, Operation: "lookup_idempotency"}
}

// The page keeps the key of an unanswered request across reloads, so it has to
// learn that the request is over once its Task was deleted (#1434).
func TestARerollWhoseTaskWasDeletedIsOver1434(t *testing.T) {
	kernel, grants := newKernel(succeeded("done", "owner-a")), newGrants(true)
	svc := service(t, kernel, grants, frozenInput("frozen-done", `{"prompt":"a fox"}`))
	svc.config.Kernel = deletedKernel1434{kernel}
	if _, err := svc.Reroll(context.Background(), human("owner-a"), "done", "client-1"); !errors.Is(err, ErrTaskDeleted) {
		t.Fatalf("reroll = %v, want ErrTaskDeleted", err)
	}
	if len(kernel.submits) != 0 {
		t.Fatalf("submitted %d times", len(kernel.submits))
	}
}
