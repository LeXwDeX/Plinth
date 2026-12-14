package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

type finishStreamRig struct {
	repository *sqlite.Repository
	now        time.Time
}

func newFinishStreamRig(t *testing.T) *finishStreamRig {
	t.Helper()
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "finish-stream.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	rig := &finishStreamRig{repository: repository, now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)}
	if _, err := repository.CreateSession(context.Background(), chat.Session{
		ID: "session-a", OwnerID: "owner-a", OwnerName: "Owner", Title: "t", CreatedAt: rig.now, UpdatedAt: rig.now,
	}); err != nil {
		t.Fatal(err)
	}
	return rig
}

func (rig *finishStreamRig) start(t *testing.T, id string) {
	t.Helper()
	_, _, err := rig.repository.StartTurn(context.Background(), "owner-a",
		chat.Message{ID: "user-" + id, SessionID: "session-a", Role: "user", Content: "hi", CreatedAt: rig.now},
		chat.Message{ID: id, SessionID: "session-a", Role: "assistant", Content: "pending", CreatedAt: rig.now},
		chat.Event{SessionID: "session-a", Data: map[string]any{"type": "message.created"}, CreatedAt: rig.now},
		chat.Stream{SessionID: "session-a", Status: "active", BusyTurnStates: []string{"queued", "running", "waiting"}},
		chat.Turn{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: id,
			State: "running", CreatedAt: rig.now, UpdatedAt: rig.now})
	if err != nil {
		t.Fatal(err)
	}
}

func (rig *finishStreamRig) finish(id string) chat.TurnFinish {
	return chat.TurnFinish{
		SessionID: "session-a", AssistantMessageID: id,
		TurnState: "done", EndReason: "completed", At: rig.now.Add(time.Second),
		StreamStatus: "done", CleanupAt: rig.now.Add(time.Hour),
		Done: chat.Event{SessionID: "session-a", Data: map[string]any{"type": "done"}, CreatedAt: rig.now.Add(time.Second)},
	}
}

func (rig *finishStreamRig) read(t *testing.T) (chat.Stream, []chat.Event) {
	t.Helper()
	stream, events, owned, found, err := rig.repository.ReadStream(context.Background(), "owner-a", "session-a", 0, rig.now)
	if err != nil || !owned || !found {
		t.Fatalf("ReadStream = %v, %v, %v", owned, found, err)
	}
	return stream, events
}

func (rig *finishStreamRig) turn(t *testing.T, id string) chat.Turn {
	t.Helper()
	turn, err := rig.repository.GetTurn(context.Background(), "owner-a", "session-a", id)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func doneCount(events []chat.Event) int {
	count := 0
	for _, event := range events {
		if event.Data["type"] == "done" {
			count++
		}
	}
	return count
}

// The ending of a turn is one transaction (#1092): the stream's end state, the
// turn's terminal state with its trimmed checkpoint, and the done event, and
// the event comes after the message.created event of the turn.
func TestFinishTurnStreamEndsTurnStreamAndWritesDoneTogether1092(t *testing.T) {
	rig := newFinishStreamRig(t)
	rig.start(t, "turn-1")
	turn := rig.turn(t, "turn-1")
	checkpoint := turn.Checkpoint
	checkpoint.Request = agents.Request{Model: "kept-out"}
	checkpoint.ImageURLs = []string{"https://example.test/a.png"}
	if _, err := rig.repository.CompareAndSwapTurnCheckpoint(context.Background(), "owner-a", "session-a",
		"turn-1", turn.CheckpointVersion, "running", "running", checkpoint, false, rig.now); err != nil {
		t.Fatal(err)
	}

	stored, appended, err := rig.repository.FinishTurnStream(context.Background(), rig.finish("turn-1"))
	if err != nil || !appended {
		t.Fatalf("FinishTurnStream = %v, %v", appended, err)
	}
	if stored.ID == 0 || stored.Data["type"] != "done" {
		t.Fatalf("stored event = %+v", stored)
	}
	got := rig.turn(t, "turn-1")
	if got.State != "done" || got.EndReason != "completed" {
		t.Fatalf("turn = %q, %q", got.State, got.EndReason)
	}
	if got.Checkpoint.Request.Model != "" || len(got.Checkpoint.ImageURLs) != 0 {
		t.Fatalf("the ended turn kept its request: %+v", got.Checkpoint)
	}
	stream, events := rig.read(t)
	if stream.Status != "done" || doneCount(events) != 1 || events[len(events)-1].ID != stored.ID {
		t.Fatalf("stream = %+v, events = %+v", stream, events)
	}
}

// A stream that already belongs to the next turn is not touched: the previous
// turn ends, no done event is written into the next turn's events, and the
// call does not fail.
func TestFinishTurnStreamLeavesTheNextTurnsStreamAlone1092(t *testing.T) {
	rig := newFinishStreamRig(t)
	rig.start(t, "turn-1")
	if err := rig.repository.UpdateTurnState(context.Background(), "turn-1", "done", "", rig.now); err != nil {
		t.Fatal(err)
	}
	rig.start(t, "turn-2")

	_, appended, err := rig.repository.FinishTurnStream(context.Background(), rig.finish("turn-1"))
	if err != nil || appended {
		t.Fatalf("FinishTurnStream = %v, %v, want no event and no error", appended, err)
	}
	if got := rig.turn(t, "turn-1"); got.State != "done" || got.EndReason != "completed" {
		t.Fatalf("turn-1 = %q, %q", got.State, got.EndReason)
	}
	stream, events := rig.read(t)
	if stream.Status != "active" || stream.CleanupAt != nil || doneCount(events) != 0 {
		t.Fatalf("the next turn's stream was changed: %+v, %+v", stream, events)
	}
	if got := rig.turn(t, "turn-2"); got.State != "running" {
		t.Fatalf("turn-2 = %q", got.State)
	}
}

// A repeated ending (the recovered run of a turn whose first ending already
// committed) does not write a second done event.
func TestFinishTurnStreamTwiceWritesOneDone1092(t *testing.T) {
	rig := newFinishStreamRig(t)
	rig.start(t, "turn-1")
	if _, appended, err := rig.repository.FinishTurnStream(context.Background(), rig.finish("turn-1")); err != nil || !appended {
		t.Fatalf("first FinishTurnStream = %v, %v", appended, err)
	}
	if _, appended, err := rig.repository.FinishTurnStream(context.Background(), rig.finish("turn-1")); err != nil || appended {
		t.Fatalf("second FinishTurnStream = %v, %v, want no event", appended, err)
	}
	if _, events := rig.read(t); doneCount(events) != 1 {
		t.Fatalf("done events = %d", doneCount(events))
	}
}

// A turn row that is gone is ErrMessageNotFound and nothing is committed: the
// stream stays as it was, so a retry or the fallback still finds it.
func TestFinishTurnStreamForAMissingTurnChangesNothing1092(t *testing.T) {
	rig := newFinishStreamRig(t)
	rig.start(t, "turn-1")
	finish := rig.finish("turn-1")
	finish.AssistantMessageID = "no-such-turn"
	if _, _, err := rig.repository.FinishTurnStream(context.Background(), finish); !errors.Is(err, chat.ErrMessageNotFound) {
		t.Fatalf("FinishTurnStream = %v, want ErrMessageNotFound", err)
	}
	stream, events := rig.read(t)
	if stream.Status != "active" || stream.CleanupAt != nil || doneCount(events) != 0 {
		t.Fatalf("a failed ending changed the stream: %+v, %+v", stream, events)
	}
}
