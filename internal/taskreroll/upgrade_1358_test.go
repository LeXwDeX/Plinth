package taskreroll

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// #1358: a reroll prepared before a release and not yet submitted is prepared
// again under a new key; the replaced request can never run.
func TestARerollPreparedBeforeAnUpgradeIsPreparedAgain1358(t *testing.T) {
	ctx := context.Background()
	for _, status := range []executiongrant.Status{executiongrant.Pending, executiongrant.Approved} {
		t.Run(string(status), func(t *testing.T) {
			kernel, grants, call := upgradeFixture(t)
			first, err := call(ctx)
			if err != nil || first.Waiting == nil {
				t.Fatalf("first = %+v, %v", first, err)
			}
			old := grants.byKey[first.Waiting.IdempotencyKey]
			old.Status = status
			grants.byKey[old.IdempotencyKey] = old
			kernel.upgrade()
			second, err := call(ctx)
			if err != nil || second.Waiting == nil || second.Waiting.IdempotencyKey == first.Waiting.IdempotencyKey ||
				second.Waiting.PreparedInputID == first.Waiting.PreparedInputID {
				t.Fatalf("second = %+v, %v", second, err)
			}
			if again, err := call(ctx); err != nil || *again.Waiting != *second.Waiting {
				t.Fatalf("again = %+v, %v", again, err)
			}
			if grants.byKey[old.IdempotencyKey].Status != executiongrant.Denied {
				t.Fatal("the old request can still run")
			}
			grants.autoApprove = true
			for range 2 {
				if done, err := call(ctx); err != nil || done.TaskID == "" {
					t.Fatalf("done = %+v, %v", done, err)
				}
			}
			if len(kernel.byKey) != 1 || len(kernel.submits) != 1 {
				t.Fatalf("tasks = %d, submits = %d", len(kernel.byKey), len(kernel.submits))
			}
		})
	}
}

// An approval that a submission holds may become a Task: nothing replaces it.
func TestARerollBeingSubmittedIsNotReplaced1358(t *testing.T) {
	kernel, grants, call := upgradeFixture(t)
	first, err := call(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	held := grants.byKey[first.Waiting.IdempotencyKey]
	held.Status = executiongrant.Claimed
	grants.byKey[held.IdempotencyKey] = held
	kernel.upgrade()
	if _, err := call(context.Background()); !errors.Is(err, ErrInProgress) || len(grants.byKey) != 1 {
		t.Fatalf("err = %v, grants = %d", err, len(grants.byKey))
	}
}

// What the person declined stays declined after the release.
func TestADeclinedRerollStaysDeclinedAfterAnUpgrade1358(t *testing.T) {
	kernel, grants, call := upgradeFixture(t)
	first, err := call(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	declined := grants.byKey[first.Waiting.IdempotencyKey]
	declined.Status, declined.DecidedBy = executiongrant.Denied, "owner-a"
	grants.byKey[declined.IdempotencyKey] = declined
	kernel.upgrade()
	if _, err := call(context.Background()); !errors.Is(err, ErrDeclined) {
		t.Fatalf("err = %v", err)
	}
}

func upgradeFixture(t *testing.T) (*fakeKernel, *fakeGrants, func(context.Context) (Result, error)) {
	kernel, grants := newKernel(succeeded("t1", "owner-a")), newGrants(false)
	svc := service(t, kernel, grants, frozenInput("frozen-t1", `{"prompt":"a fox","model_seed":7}`))
	return kernel, grants, func(ctx context.Context) (Result, error) { return svc.Reroll(ctx, human("owner-a"), "t1", "click-1") }
}
