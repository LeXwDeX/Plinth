package taskretry

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1358: a retry prepared before a release and not yet submitted is prepared
// again under a new key; the replaced request can never run.
func TestARetryPreparedBeforeAnUpgradeIsPreparedAgain1358(t *testing.T) {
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
func TestARetryBeingSubmittedIsNotReplaced1358(t *testing.T) {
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
func TestADeclinedRetryStaysDeclinedAfterAnUpgrade1358(t *testing.T) {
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
	kernel, grants := newKernel(failed("t1", "owner-a")), newGrants(false)
	svc := service(t, kernel, grants, nil)
	return kernel, grants, func(ctx context.Context) (Result, error) { return svc.Retry(ctx, human("owner-a"), "t1") }
}

// The key of a replaced request is still a retry of its source: it may not be
// submitted while the result comes for free (#1356).
func TestAReplacedRetryKeyIsStillHeldByAFreeFetch1358(t *testing.T) {
	kernel, grants, call := upgradeFixture(t)
	if _, err := call(context.Background()); err != nil {
		t.Fatal(err)
	}
	kernel.upgrade()
	replaced, err := call(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	refetch := failed("fetch", "owner-a")
	refetch.State, refetch.Failure = generation.TaskRunning, nil
	kernel.tasks["fetch"] = refetch
	kernel.refetches = map[generation.TaskID]generation.TaskID{"fetch": "t1"}
	svc := service(t, kernel, grants, nil)
	if err := svc.CheckSubmit(context.Background(), "owner-a", "session-1", replaced.Waiting.IdempotencyKey); !errors.Is(err, ErrRefetching) {
		t.Fatalf("submit = %v", err)
	}
}

func native(amount string) generation.StepPrice {
	return generation.StepPrice{Quote: &schema.NativeQuote{Version: 1, Unit: "meshy.credit", UnitLabel: "credits", BaseAmount: amount, ExtraAmount: "0", TotalAmount: amount}}
}

func renamed(price generation.StepPrice) generation.StepPrice {
	price.Quote.UnitLabel = "renamed credits"
	return price
}

func credits(amount int) generation.StepPrice { return generation.StepPrice{Credits: amount} }

func at(revision string, price generation.StepPrice) generation.StepPrice {
	price.Revision = revision
	return price
}

// In a session that approves by itself, a retry at a price other than the one
// the person last knew waits once and names it; an unchanged price does not wait.
func TestARetryAtANewPriceWaitsOnce1358(t *testing.T) {
	for name, tc := range map[string]struct {
		before, now generation.StepPrice
		waits       bool
	}{
		"native, changed":                       {native("20"), native("30"), true},
		"native, unchanged":                     {native("20"), native("20"), false},
		"native, only renamed":                  {native("20"), renamed(native("20")), false},
		"credits, changed":                      {credits(5), credits(9), true},
		"credits, cheaper":                      {credits(9), credits(5), true},
		"credits, unchanged":                    {credits(5), credits(5), false},
		"credits, then native":                  {credits(5), native("5"), true},
		"no old price, the same revision":       {at("rev-1", generation.StepPrice{}), at("rev-1", native("20")), false},
		"no old price, another revision":        {at("rev-1", generation.StepPrice{}), at("rev-2", native("20")), true},
		"no price before or now, a new release": {at("rev-1", generation.StepPrice{}), at("rev-2", generation.StepPrice{}), false},
	} {
		t.Run(name, func(t *testing.T) {
			kernel, grants, call := upgradeFixture(t)
			original := kernel.tasks["t1"]
			original.NativeQuote, original.Offering.Revision = tc.before.Quote, tc.before.Revision
			original.Offering.EstimatedCredits, original.Offering.CreditsMetered = tc.before.Credits, tc.before.Credits > 0
			kernel.tasks["t1"] = original
			kernel.price, grants.autoApprove = tc.now, true
			for range 2 { // asked again, as after the page was loaded again: still not paid
				got, err := call(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if !tc.waits {
					if got.TaskID == "" {
						t.Fatalf("got = %+v", got)
					}
					continue
				}
				if got.Waiting == nil || !got.Waiting.PriceChanged || got.Waiting.Price.Credits != tc.now.Credits ||
					!schema.SameNativeQuote(got.Waiting.Price.Quote, tc.now.Quote) || len(kernel.submits) != 0 {
					t.Fatalf("got = %+v (%+v), submits = %d", got, got.Waiting, len(kernel.submits))
				}
			}
			if tc.waits {
				// The person's click at that price approves this very request.
				for key, grant := range grants.byKey {
					grant.Status, grant.DecidedBy = executiongrant.Approved, "owner-a"
					grants.byKey[key] = grant
				}
			}
			if done, err := call(context.Background()); err != nil || done.TaskID == "" || len(kernel.byKey) != 1 || len(kernel.submits) != 1 {
				t.Fatalf("done = %+v, %v, submits = %d", done, err, len(kernel.submits))
			}
		})
	}
}

// The price of a replaced request is the one the person last knew, not that of
// the original task.
func TestAReplacedRetryIsComparedWithTheRequestItReplaced1358(t *testing.T) {
	for name, tc := range map[string]struct {
		now   string
		waits bool
	}{"as the request": {"30", false}, "as the task": {"20", true}} {
		t.Run(name, func(t *testing.T) {
			kernel, grants, call := upgradeFixture(t)
			original := kernel.tasks["t1"]
			original.NativeQuote = native("20").Quote
			kernel.tasks["t1"] = original
			kernel.price = native("30")
			if first, err := call(context.Background()); err != nil || first.Waiting == nil || !first.Waiting.PriceChanged {
				t.Fatalf("first = %+v, %v", first, err)
			}
			kernel.upgrade()
			kernel.price, grants.autoApprove = native(tc.now), true
			got, err := call(context.Background())
			if err != nil || (got.Waiting != nil) != tc.waits || (len(kernel.byKey) == 0) != tc.waits {
				t.Fatalf("got = %+v, %v", got, err)
			}
		})
	}
}
