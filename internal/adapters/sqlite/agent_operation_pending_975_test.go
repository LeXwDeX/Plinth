package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

// endTurn finishes the operation's turn so the session can start the next one.
func endTurn(t *testing.T, r *sqlite.Repository, op generationtool.Operation) {
	t.Helper()
	if err := r.FinishTurn(context.Background(), op.AssistantMessageID, "done", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := r.FinishStream(context.Background(), op.SessionID, op.AssistantMessageID, "done", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// #975: PendingAgentOperation answers the session's latest operation that still
// has a live grant. An operation whose grant is denied (refused by the person,
// cancelled by Stop, or expired) is skipped so it cannot shadow the grant
// behind it; a pending or approved latest operation is still the answer, and a
// bound latest operation still hides the older ones.
func TestPendingAgentOperationSkipsOperationsWhoseGrantIsDenied(t *testing.T) {
	ctx := context.Background()
	human := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	cases := []struct {
		name string
		// deny puts the newer operation's grant into a denied state.
		deny func(t *testing.T, ctx context.Context, r *sqlite.Repository, op generationtool.Operation, grant executiongrant.Grant)
	}{
		{"refused", func(t *testing.T, ctx context.Context, r *sqlite.Repository, op generationtool.Operation, grant executiongrant.Grant) {
			if _, err := (executiongrant.Service{Grants: r, Prepared: r}).Decide(ctx, human, grant.RequestID, executiongrant.Deny); err != nil {
				t.Fatal(err)
			}
		}},
		{"cancelled by stop", func(t *testing.T, ctx context.Context, r *sqlite.Repository, op generationtool.Operation, grant executiongrant.Grant) {
			if _, active, err := r.RequestTurnStop(ctx, "owner-a", op.SessionID, []string{"running"}, time.Now().UTC()); err != nil || !active {
				t.Fatalf("stop: active=%v err=%v", active, err)
			}
			if cancelled, err := r.CancelStoppedAgentOperation(ctx, op); err != nil || !cancelled {
				t.Fatalf("cancel: %v %v", cancelled, err)
			}
		}},
		{"expired", func(t *testing.T, ctx context.Context, r *sqlite.Repository, op generationtool.Operation, grant executiongrant.Grant) {
			if expired, err := r.ExpireExecutionGrant(ctx, "owner-a", grant.RequestID); err != nil || expired.Status != executiongrant.Denied {
				t.Fatalf("expire: %+v %v", expired, err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := sqlitetest.Open(filepath.Join(t.TempDir(), "pending.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			older, olderGrant := detachFixture(t, r, "session-a", "call-older")
			endTurn(t, r, older)
			newer, newerGrant := detachFixture(t, r, "session-a", "call-newer")
			foreign, _ := detachFixture(t, r, "session-b", "call-other-session")

			// Both live: the newest operation answers.
			if got, err := r.PendingAgentOperation(ctx, "owner-a", "session-a"); err != nil || got.OperationID != newer.OperationID {
				t.Fatalf("both pending: %+v %v, want the newer operation", got, err)
			}
			tc.deny(t, ctx, r, newer, newerGrant)
			got, err := r.PendingAgentOperation(ctx, "owner-a", "session-a")
			if err != nil || got.OperationID != older.OperationID || got.GrantRequestID != olderGrant.RequestID {
				t.Fatalf("after the newer grant was denied: %+v %v, want the older pending operation", got, err)
			}
			// The skip stays inside the session: another session keeps its own answer.
			if other, err := r.PendingAgentOperation(ctx, "owner-a", "session-b"); err != nil || other.OperationID != foreign.OperationID {
				t.Fatalf("other session: %+v %v, want its own operation", other, err)
			}
			// Nothing live left: not found, not a stale denied operation.
			if _, err := (executiongrant.Service{Grants: r, Prepared: r}).Decide(ctx, human, olderGrant.RequestID, executiongrant.Deny); err != nil {
				t.Fatal(err)
			}
			if got, err := r.PendingAgentOperation(ctx, "owner-a", "session-a"); err == nil ||
				(!errors.Is(err, generationtool.ErrOperationNotFound) && !errors.Is(err, sql.ErrNoRows)) {
				t.Fatalf("all denied: %+v %v, want no operation", got, err)
			}
		})
	}
}

// An approved (not yet bound) latest operation is unchanged: it is still the
// answer, so the caller keeps its existing handling of a decided grant.
func TestPendingAgentOperationKeepsAnApprovedLatestOperation(t *testing.T) {
	ctx := context.Background()
	r, err := sqlitetest.Open(filepath.Join(t.TempDir(), "approved.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	older, _ := detachFixture(t, r, "session-a", "call-older")
	endTurn(t, r, older)
	newer, newerGrant := detachFixture(t, r, "session-a", "call-newer")
	human := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	if _, err := (executiongrant.Service{Grants: r, Prepared: r}).Decide(ctx, human, newerGrant.RequestID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	if got, err := r.PendingAgentOperation(ctx, "owner-a", "session-a"); err != nil || got.OperationID != newer.OperationID {
		t.Fatalf("approved latest: %+v %v, want it unchanged", got, err)
	}
}
