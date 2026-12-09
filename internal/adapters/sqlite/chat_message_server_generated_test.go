package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #962: the marker of a user-role message the service wrote itself is stored
// with the message, read back by both message reads and kept by a branch copy;
// a message written before the column existed is the person's.
func TestChatMessageServerGeneratedIsStoredReadAndBranched(t *testing.T) {
	ctx := context.Background()
	r := openApprovalRepo(t)
	createApprovalSession(t, r, "parent", "owner", chat.Session{Title: "Original"})
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	// A message from before 0119: the INSERT names no server_generated column.
	if _, err := r.db.Exec(`INSERT INTO go_chat_messages(id,session_id,role,content,image_urls,tool_calls,attachments,multiview,created_at) VALUES ('legacy','parent','user','old','[]','[]','[]','','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.StartTurn(ctx, "owner",
		chat.Message{ID: "item-user", SessionID: "parent", Role: "user", Content: "continue", CreatedAt: now, ServerGenerated: true},
		chat.Message{ID: "item-assistant", SessionID: "parent", Role: "assistant", Content: "pending", CreatedAt: now},
		chat.Event{SessionID: "parent", Data: map[string]any{"type": "message_created"}, CreatedAt: now},
		chat.Stream{SessionID: "parent", Status: "active"},
		chat.Turn{AssistantMessageID: "item-assistant", SessionID: "parent", OwnerID: "owner", State: "running", CreatedAt: now, UpdatedAt: now},
	); err != nil {
		t.Fatal(err)
	}
	marks := func(messages []chat.Message) map[string]bool {
		result := map[string]bool{}
		for _, message := range messages {
			result[message.ID] = message.ServerGenerated
		}
		return result
	}
	messages, err := r.ListMessages(ctx, "owner", "parent")
	if err != nil {
		t.Fatal(err)
	}
	if got := marks(messages); len(got) != 3 || got["legacy"] || !got["item-user"] || got["item-assistant"] {
		t.Fatalf("ListMessages marks = %v", got)
	}
	page, err := r.ListMessagesPage(ctx, "owner", "parent", chat.MessageListQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := marks(page.Messages); len(got) != 3 || got["legacy"] || !got["item-user"] || got["item-assistant"] {
		t.Fatalf("ListMessagesPage marks = %v", got)
	}

	// A branch cannot start while a turn of the session runs.
	if err := r.UpdateTurnState(ctx, "item-assistant", "done", "", now); err != nil {
		t.Fatal(err)
	}
	copied := 0
	branch, err := r.BranchSession(ctx, chat.BranchRequest{OwnerID: "owner", SessionID: "parent", MessageID: "item-assistant",
		NewSessionID: "branch", TitleTemplate: "{title}", At: now,
		NewID:        func(string) string { copied++; return "copy-" + string(rune('0'+copied)) },
		ActiveStates: []string{"running", "queued", "waiting_task"}})
	if err != nil {
		t.Fatal(err)
	}
	copies, err := r.ListMessages(ctx, "owner", branch.ID)
	if err != nil {
		t.Fatal(err)
	}
	flagged := 0
	for _, message := range copies {
		if message.ServerGenerated {
			flagged++
			if message.Content != "continue" {
				t.Fatalf("branch copy flagged the wrong message: %+v", message)
			}
		}
	}
	if len(copies) != 3 || flagged != 1 {
		t.Fatalf("branch copies = %+v, flagged = %d", copies, flagged)
	}
}
