package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// #978: PendingGrants lists several pending cards so the consent endpoint can
// pass over the ones nobody can answer. A mismatched row behind the oldest one
// ends the list there instead of failing the whole read (PendingGrant, which
// read only the oldest, never saw it); a mismatched oldest row is still a
// conflict, as before.
func TestPendingGrantsStopsAtAMismatchedRowBehindTheOldest(t *testing.T) {
	repo, service, _ := skillFixture(t)
	ctx := context.Background()
	run, err := service.Create(ctx, skillCreateCommand())
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"front", "side"} {
		op, key, planStep := skillrun.StepIdentity(run.ID, view)
		step := skillrun.StepCommand{OwnerID: "owner-a", RunID: run.ID, StepKey: view, OperationID: op, IdempotencyKey: key}
		prepared := generation.PreparedInput{ID: generation.PreparedInputID("prepared-" + view), OwnerID: "owner-a",
			SessionID: "session-a", Capability: "image-to-image", OfferingID: "offering-i2i", OfferingRevision: "r7",
			InputHash: "input-hash-" + view, Assets: []generation.PreparedInputAsset{{ID: "source-a"}},
			CreatedAt: time.Now().UTC()}
		if err = repo.CreatePreparedInput(ctx, prepared); err != nil {
			t.Fatal(err)
		}
		if _, err = service.AttachPrepared(ctx, skillrun.PreparedCommand{StepCommand: step,
			PreparedInputID: prepared.ID, PreparedInputHash: prepared.InputHash}); err != nil {
			t.Fatalf("prepare %s: %v", view, err)
		}
		_, err = repo.db.Exec(`INSERT INTO execution_grants
			(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,
			prepared_input_hash,idempotency_key,operation_id,plan_step_id,status,source,
			request_version,created_at,updated_at)
			VALUES (?,'owner-a','session-a','offering-i2i','r7',?,?,?,?,?,'pending','human_browser',1,
			'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
			"grant-"+view, string(prepared.ID), prepared.InputHash, key, op, planStep)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = service.AttachGrant(ctx, skillrun.GrantCommand{StepCommand: step, GrantRequestID: "grant-" + view}); err != nil {
			t.Fatalf("grant %s: %v", view, err)
		}
	}
	all, err := service.PendingGrants(ctx, "owner-a", "session-a", 20)
	if err != nil || len(all) != 2 || all[0].StepKey != "front" || all[1].StepKey != "side" {
		t.Fatalf("pending cards = %+v err=%v, want front then side", all, err)
	}

	// The card behind the oldest no longer matches its step: the list ends before it.
	if _, err = repo.db.Exec(`UPDATE execution_grants SET offering_revision='r-other' WHERE request_id='grant-side'`); err != nil {
		t.Fatal(err)
	}
	listed, err := service.PendingGrants(ctx, "owner-a", "session-a", 20)
	if err != nil || len(listed) != 1 || listed[0].GrantRequestID != "grant-front" {
		t.Fatalf("pending cards with a mismatched second row = %+v err=%v, want only the front card", listed, err)
	}

	// The oldest card no longer matching is a conflict, as PendingGrant reads it.
	if _, err = repo.db.Exec(`UPDATE execution_grants SET offering_revision='r-other' WHERE request_id='grant-front'`); err != nil {
		t.Fatal(err)
	}
	if _, err = service.PendingGrants(ctx, "owner-a", "session-a", 20); !errors.Is(err, skillrun.ErrConflict) {
		t.Fatalf("mismatched oldest row: %v, want ErrConflict", err)
	}
	if _, err = service.PendingGrant(ctx, "owner-a", "session-a"); !errors.Is(err, skillrun.ErrConflict) {
		t.Fatalf("PendingGrant on a mismatched oldest row: %v, want ErrConflict", err)
	}
}
