package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// #1422: the asset-list runner tells an approved step that is not over, a
// refused card and an expired one apart, per session and per turn.
func TestAssetListApprovalReads1422(t *testing.T) {
	ctx := context.Background()
	r, err := sqlitetest.Open(filepath.Join(t.TempDir(), "approvals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	grants := executiongrant.Service{Grants: r, Prepared: r}
	human := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	running := func(session string) bool {
		t.Helper()
		value, err := r.ApprovedStepRunning(ctx, "owner-a", session)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}

	approved, grant := detachFixture(t, r, "session-approved", "approved")
	if _, _, err := r.DetachAgentOperation(ctx, approved); err != nil {
		t.Fatal(err)
	}
	if running("session-approved") {
		t.Fatal("a waiting card counts as a running step")
	}
	if refusal, found, err := r.RefusedApproval(ctx, "owner-a", "session-approved", "turn-approved"); err != nil || !found ||
		!refusal.Undecided || !refusal.Expired {
		t.Fatalf("waiting card = %+v, %v, %v; want undecided", refusal, found, err)
	}
	if _, err := grants.Decide(ctx, human, grant.RequestID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	if !running("session-approved") || running("session-other") {
		t.Fatal("want the approved step running in its own session only")
	}
	if _, found, err := r.RefusedApproval(ctx, "owner-a", "session-approved", "turn-approved"); err != nil || found {
		t.Fatalf("approved card read as refused: %v, %v", found, err)
	}
	if err := r.SettleAgentOperation(ctx, approved); err != nil {
		t.Fatal(err)
	}
	if running("session-approved") {
		t.Fatal("a settled step still counts as running")
	}

	for name, end := range map[string]func(requestID string) error{
		"denied": func(id string) error {
			_, err := grants.Decide(ctx, human, id, executiongrant.Deny)
			return err
		},
		"expired": func(id string) error {
			_, err := r.ExpireExecutionGrant(ctx, "owner-a", id)
			return err
		},
	} {
		before := time.Now().Add(-time.Second)
		op, grant := detachFixture(t, r, "session-"+name, name)
		if _, _, err := r.DetachAgentOperation(ctx, op); err != nil {
			t.Fatal(err)
		}
		if err := end(grant.RequestID); err != nil {
			t.Fatal(err)
		}
		refusal, found, err := r.RefusedApproval(ctx, "owner-a", "session-"+name, "turn-"+name)
		if err != nil || !found || refusal.Undecided || refusal.Expired != (name == "expired") || refusal.At.Before(before) {
			t.Fatalf("%s card = %+v, %v, %v", name, refusal, found, err)
		}
		if _, found, err := r.RefusedApproval(ctx, "owner-a", "session-"+name, "turn-other"); err != nil || found {
			t.Fatalf("%s card of another turn found: %v, %v", name, found, err)
		}
		if running("session-" + name) {
			t.Fatalf("%s card counts as a running step", name)
		}
	}
}
