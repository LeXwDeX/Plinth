package sqlite

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

var unreadTerminalStates = []string{"SUCCEEDED", "FAILED", "CANCELED", "EXPIRED"}

// unreadClock is the base of the times in these tests; steps are whole minutes so the
// comparison never depends on the sub-millisecond resolution of julianday.
var unreadClock = time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)

func unreadAt(minutes int) time.Time { return unreadClock.Add(time.Duration(minutes) * time.Minute) }

func createUnreadSession(t *testing.T, r *Repository, id, owner string, minutes int) {
	t.Helper()
	session := chat.Session{ID: id, OwnerID: owner, OwnerName: owner, Title: id, CreatedAt: unreadAt(minutes), UpdatedAt: unreadAt(minutes)}
	if _, err := r.CreateSession(context.Background(), session); err != nil {
		t.Fatal(err)
	}
}

// insertUnreadTask writes a public Task row for the session the way the generation store
// would at that state; the unread read only looks at it.
func insertUnreadTask(t *testing.T, r *Repository, id, owner, session, state string, finishedMinutes int) {
	t.Helper()
	stamp := formatTaskTime(unreadAt(finishedMinutes))
	finished := any(nil)
	if finishedMinutes > 0 && (state == "SUCCEEDED" || state == "FAILED" || state == "CANCELED" || state == "EXPIRED") {
		finished = stamp
	}
	if _, err := r.db.Exec(`INSERT INTO generation_tasks(id,owner_id,session_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at,finished_at)
 VALUES (?,?,?,'image','{}','{}',?,?,1,?,?,?)`, id, owner, session, "hash-"+id, state, stamp, stamp, finished); err != nil {
		t.Fatal(err)
	}
}

func insertUnreadGrant(t *testing.T, r *Repository, id, owner, session, status string, minutes int) {
	t.Helper()
	stamp := formatTime(unreadAt(minutes))
	if _, err := r.db.Exec(`INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,idempotency_key,operation_id,status,source,request_version,created_at,updated_at)
 VALUES (?,?,?,'offering','1','input','hash',?,?,?,'human_browser',1,?,?)`, id, owner, session, "key-"+id, "op-"+id, status, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func unreadCounts(t *testing.T, r *Repository, owner string, ids ...string) map[string]int {
	t.Helper()
	counts, err := r.SessionUnreadCounts(context.Background(), owner, ids, unreadTerminalStates)
	if err != nil {
		t.Fatal(err)
	}
	return counts
}

func unreadService(t *testing.T, r *Repository) *chat.Service {
	t.Helper()
	svc, err := chat.NewService(chat.ServiceConfig{
		Repository: r, ReadState: r, ReadStateTerminalStates: unreadTerminalStates,
		Clock:        func() time.Time { return unreadAt(60) },
		DefaultTitle: "default", UserRole: "user", AssistantRole: "assistant",
		PendingContent: "pending", StreamActive: "active", StreamDone: "done", StreamError: "error",
		TurnQueued: "queued", TurnRunning: "running", TurnWaitingTask: "waiting_task",
		TurnDone: "turn-done", TurnError: "turn-error",
		PlaceholderHealing:   chat.PlaceholderHealingPolicy{StaleAfter: time.Minute, PromptArgument: "prompt", PromptPreviewCharacters: 8, InterruptedMessage: "interrupted", InterruptedPromptTemplate: "{prompt}"},
		EventFields:          chat.EventFieldPolicy{Type: "type", MessageID: "message_id"},
		EventTypes:           chat.EventTypePolicy{MessageCreated: "created"},
		StreamCleanupTTL:     time.Minute,
		SubscriberBufferSize: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestSessionUnreadCountsFollowTerminalTasksAndPendingApprovals(t *testing.T) {
	r := openApprovalRepo(t)
	createUnreadSession(t, r, "s", "owner", 0)
	// Created at minute 0 and never viewed: the creation time is the viewed time, so anything after it is news.
	insertUnreadTask(t, r, "ok", "owner", "s", "SUCCEEDED", 10)
	insertUnreadTask(t, r, "bad", "owner", "s", "FAILED", 11)
	insertUnreadTask(t, r, "stop", "owner", "s", "CANCELED", 12)
	insertUnreadTask(t, r, "late", "owner", "s", "EXPIRED", 13)
	// In progress is not news, however recent.
	insertUnreadTask(t, r, "run", "owner", "s", "RUNNING", 14)
	insertUnreadTask(t, r, "queue", "owner", "s", "QUEUED", 15)
	// A request waiting for the person's decision is news; a decided one is not.
	insertUnreadGrant(t, r, "wait", "owner", "s", "pending", 16)
	insertUnreadGrant(t, r, "done", "owner", "s", "approved", 17)
	if got := unreadCounts(t, r, "owner", "s")["s"]; got != 5 {
		t.Fatalf("unread = %d, want 4 terminal tasks + 1 pending approval", got)
	}
}

// A Task the owner deleted keeps its row and terminal state but is gone for them: it is not news.
func TestSessionUnreadIgnoresDeletedTasks(t *testing.T) {
	r := openApprovalRepo(t)
	createUnreadSession(t, r, "s", "owner", 0)
	insertUnreadTask(t, r, "kept", "owner", "s", "SUCCEEDED", 10)
	insertUnreadTask(t, r, "gone", "owner", "s", "FAILED", 11)
	if _, err := r.db.Exec(`INSERT INTO generation_task_tombstones (task_id, actor_id, deleted_at) VALUES ('gone', 'owner', ?)`,
		formatTime(unreadAt(12))); err != nil {
		t.Fatal(err)
	}
	if got := unreadCounts(t, r, "owner", "s")["s"]; got != 1 {
		t.Fatalf("unread = %d, want only the Task that was not deleted", got)
	}
	total, err := r.UnreadSessionCount(context.Background(), "owner", "", unreadTerminalStates)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("unread sessions = %d, want 1", total)
	}
}

// Access-key and delivery grants have no approval card and are settled by policy: a pending one
// is not a request waiting for the person.
func TestSessionUnreadIgnoresPendingGrantsNoPersonDecides(t *testing.T) {
	r := openApprovalRepo(t)
	createUnreadSession(t, r, "s", "owner", 0)
	insertUnreadGrant(t, r, "wait", "owner", "s", "pending", 10)
	for _, source := range []string{"access_key", "delivery"} {
		insertUnreadGrant(t, r, source, "owner", "s", "pending", 11)
		keyID := ""
		if source == "access_key" {
			keyID = "key"
		}
		if _, err := r.db.Exec(`UPDATE execution_grants SET source = ?, access_key_id = ? WHERE request_id = ?`, source, keyID, source); err != nil {
			t.Fatal(err)
		}
	}
	if got := unreadCounts(t, r, "owner", "s")["s"]; got != 1 {
		t.Fatalf("unread = %d, want only the grant a person decides", got)
	}
}

// The full session list binds every session ID; it is read in batches so a large list stays under
// SQLite's bound-parameter limit and every batch keeps its counts.
func TestSessionUnreadCountsReadsLargeListsInBatches(t *testing.T) {
	for _, size := range []int{0, 1, unreadSessionBatch, unreadSessionBatch + 1, 2*unreadSessionBatch + 3} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			r := openApprovalRepo(t)
			ids := make([]string, 0, size)
			for index := range size {
				ids = append(ids, "s"+strconv.Itoa(index))
			}
			// The first and last ID of every batch carry one unread Task, so a batch that is
			// skipped or cut short changes the result.
			want := map[string]int{}
			for start := 0; start < size; start += unreadSessionBatch {
				for _, index := range []int{start, min(start+unreadSessionBatch, size) - 1} {
					if _, seen := want[ids[index]]; seen {
						continue
					}
					createUnreadSession(t, r, ids[index], "owner", 0)
					insertUnreadTask(t, r, "task-"+ids[index], "owner", ids[index], "SUCCEEDED", 10)
					want[ids[index]] = 1
				}
			}
			got := unreadCounts(t, r, "owner", ids...)
			if len(got) != len(want) {
				t.Fatalf("unread = %v, want %v", got, want)
			}
			for id, count := range want {
				if got[id] != count {
					t.Fatalf("unread = %v, want %v", got, want)
				}
			}
		})
	}
}

func TestSessionUnreadClearsWhenViewedAndOnlyNewerNewsReturns(t *testing.T) {
	ctx := context.Background()
	r := openApprovalRepo(t)
	createUnreadSession(t, r, "s", "owner", 0)
	insertUnreadTask(t, r, "ok", "owner", "s", "SUCCEEDED", 10)
	insertUnreadGrant(t, r, "wait", "owner", "s", "pending", 11)
	if got := unreadCounts(t, r, "owner", "s")["s"]; got != 2 {
		t.Fatalf("before viewing = %d", got)
	}
	found, err := r.MarkSessionViewed(ctx, "owner", "s", unreadAt(20))
	if err != nil || !found {
		t.Fatalf("mark viewed: found=%v err=%v", found, err)
	}
	if got := unreadCounts(t, r, "owner", "s"); len(got) != 0 {
		t.Fatalf("after viewing = %v, want nothing unread", got)
	}
	// Finishing after the person looked is new; a task that ended before it stays read.
	insertUnreadTask(t, r, "later", "owner", "s", "FAILED", 30)
	insertUnreadTask(t, r, "earlier", "owner", "s", "SUCCEEDED", 19)
	if got := unreadCounts(t, r, "owner", "s")["s"]; got != 1 {
		t.Fatalf("after later task = %d, want 1", got)
	}
	// Viewing does not touch the session order or time.
	session, _, err := r.Session(ctx, "owner", "s")
	if err != nil || !session.UpdatedAt.Equal(unreadAt(0)) {
		t.Fatalf("session updated_at = %v err=%v", session.UpdatedAt, err)
	}
}

func TestSessionUnreadIsOwnerScoped(t *testing.T) {
	ctx := context.Background()
	r := openApprovalRepo(t)
	createUnreadSession(t, r, "mine", "owner-a", 0)
	createUnreadSession(t, r, "theirs", "owner-b", 0)
	insertUnreadTask(t, r, "a1", "owner-a", "mine", "SUCCEEDED", 10)
	insertUnreadTask(t, r, "b1", "owner-b", "theirs", "SUCCEEDED", 10)
	// A foreign session id asked by another owner reads nothing and cannot be marked.
	if got := unreadCounts(t, r, "owner-a", "mine", "theirs"); got["mine"] != 1 || len(got) != 1 {
		t.Fatalf("owner-a counts = %v", got)
	}
	if found, err := r.MarkSessionViewed(ctx, "owner-a", "theirs", unreadAt(20)); err != nil || found {
		t.Fatalf("foreign mark: found=%v err=%v", found, err)
	}
	// One owner viewing never changes what the other sees.
	if found, err := r.MarkSessionViewed(ctx, "owner-a", "mine", unreadAt(20)); err != nil || !found {
		t.Fatalf("own mark: found=%v err=%v", found, err)
	}
	if got := unreadCounts(t, r, "owner-b", "theirs")["theirs"]; got != 1 {
		t.Fatalf("owner-b unread = %d after owner-a viewed", got)
	}
	// A Task row that names the session but belongs to another owner is not counted for the session's owner.
	insertUnreadTask(t, r, "stray", "owner-b", "mine", "SUCCEEDED", 40)
	if got := unreadCounts(t, r, "owner-a", "mine"); len(got) != 0 {
		t.Fatalf("foreign task counted: %v", got)
	}
}

func TestUnreadSessionCountIgnoresPagingAndExcludesTheShownSession(t *testing.T) {
	ctx := context.Background()
	r := openApprovalRepo(t)
	for index, id := range []string{"a", "b", "c", "quiet"} {
		createUnreadSession(t, r, id, "owner", index)
	}
	insertUnreadTask(t, r, "ta", "owner", "a", "SUCCEEDED", 10)
	insertUnreadTask(t, r, "tb", "owner", "b", "FAILED", 11)
	insertUnreadTask(t, r, "tc", "owner", "c", "RUNNING", 12)
	count := func(exclude string) int {
		got, err := r.UnreadSessionCount(ctx, "owner", exclude, unreadTerminalStates)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := count(""); got != 2 {
		t.Fatalf("all = %d, want 2 (running is not unread)", got)
	}
	if got := count("a"); got != 1 {
		t.Fatalf("excluding the shown session = %d, want 1", got)
	}
	if other, err := r.UnreadSessionCount(ctx, "stranger", "", unreadTerminalStates); err != nil || other != 0 {
		t.Fatalf("other owner = %d err=%v", other, err)
	}
}

func TestSessionListCarriesUnreadForPagesAndSearchWithOneAggregate(t *testing.T) {
	r := openApprovalRepo(t)
	svc := unreadService(t, r)
	ctx := context.Background()
	for index, id := range []string{"s1", "s2", "s3"} {
		createUnreadSession(t, r, id, "owner", index)
	}
	insertUnreadTask(t, r, "t1", "owner", "s1", "SUCCEEDED", 10)
	insertUnreadTask(t, r, "t3", "owner", "s3", "FAILED", 11)
	insertUnreadTask(t, r, "t3b", "owner", "s3", "CANCELED", 12)

	first, err := svc.ListSessionsPage(ctx, "owner", chat.SessionListQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	// Newest first: s3, s2 on the first page, s1 on the second; the marker follows the session, not the page.
	byID := map[string]int{}
	for _, session := range first.Sessions {
		byID[session.ID] = session.UnreadTasks
	}
	if len(first.Sessions) != 2 || byID["s3"] != 2 || byID["s2"] != 0 {
		t.Fatalf("first page = %v", byID)
	}
	if first.UnreadSessions != 2 {
		t.Fatalf("unread sessions = %d, want 2 across all pages", first.UnreadSessions)
	}
	second, err := svc.ListSessionsPage(ctx, "owner", chat.SessionListQuery{Limit: 2, Cursor: first.NextCursor})
	if err != nil || len(second.Sessions) != 1 || second.Sessions[0].ID != "s1" || second.Sessions[0].UnreadTasks != 1 {
		t.Fatalf("second page = %+v err=%v", second.Sessions, err)
	}
	searched, err := svc.ListSessionsPage(ctx, "owner", chat.SessionListQuery{Search: "s3", Limit: 10})
	if err != nil || len(searched.Sessions) != 1 || searched.Sessions[0].UnreadTasks != 2 {
		t.Fatalf("search = %+v err=%v", searched.Sessions, err)
	}
	// The count of the other sessions leaves the shown one out and is the same on every page and search.
	others, err := svc.ListSessionsPage(ctx, "owner", chat.SessionListQuery{Limit: 1, ExcludeSessionID: "s3"})
	if err != nil || others.UnreadSessions != 1 {
		t.Fatalf("others = %d err=%v", others.UnreadSessions, err)
	}
	// Opening a session through the service clears its marker everywhere.
	if err := svc.MarkSessionViewed(ctx, "owner", "s3"); err != nil {
		t.Fatal(err)
	}
	after, err := svc.ListSessionsPage(ctx, "owner", chat.SessionListQuery{Limit: 10})
	if err != nil || after.UnreadSessions != 1 {
		t.Fatalf("after view = %+v err=%v", after, err)
	}
	for _, session := range after.Sessions {
		if session.ID == "s3" && session.UnreadTasks != 0 {
			t.Fatalf("s3 still unread: %+v", session)
		}
	}
	if err := svc.MarkSessionViewed(ctx, "owner", "missing"); err == nil {
		t.Fatal("marking a missing session viewed succeeded")
	}
}

// Sessions from before the read state existed (no last_viewed_at) must not light up because of their
// old finished tasks: the migration starts every existing session as viewed at upgrade time.
func TestMigration0121KeepsExistingSessionsReadAfterUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	r, err := openTestRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	// Rebuild the state before 0121: the column does not exist, the session and its old Task do.
	for _, statement := range []string{
		`ALTER TABLE go_chat_sessions DROP COLUMN last_viewed_at`,
		`DELETE FROM go_schema_migrations WHERE version = 121`,
		`INSERT INTO go_chat_sessions(id,owner_id,owner_name,title,created_at,updated_at) VALUES ('legacy','owner','owner','legacy','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	} {
		if _, err := r.db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	insertUnreadTask(t, r, "old", "owner", "legacy", "SUCCEEDED", 0)
	if _, err := r.db.Exec(`UPDATE generation_tasks SET finished_at='2026-06-01T00:00:00.000000000Z', updated_at='2026-06-01T00:00:00.000000000Z' WHERE id='old'`); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := openTestRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })
	var viewed string
	if err := upgraded.db.QueryRow(`SELECT last_viewed_at FROM go_chat_sessions WHERE id='legacy'`).Scan(&viewed); err != nil || viewed == "" {
		t.Fatalf("last_viewed_at = %q err=%v", viewed, err)
	}
	if got := unreadCounts(t, upgraded, "owner", "legacy"); len(got) != 0 {
		t.Fatalf("old finished task marked the session unread after upgrade: %v", got)
	}
	// News after the upgrade still counts.
	insertUnreadTask(t, upgraded, "fresh", "owner", "legacy", "FAILED", 0)
	if _, err := upgraded.db.Exec(`UPDATE generation_tasks SET finished_at=?, updated_at=? WHERE id='fresh'`, formatTaskTime(time.Now().Add(time.Hour)), formatTaskTime(time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got := unreadCounts(t, upgraded, "owner", "legacy")["legacy"]; got != 1 {
		t.Fatalf("fresh failure after upgrade = %d, want 1", got)
	}
}

// A session written by code that does not know the column (an old binary, an import) has an empty
// last_viewed_at; reading it falls back to the creation time rather than failing or counting everything.
func TestSessionWithoutViewedTimeFallsBackToCreation(t *testing.T) {
	r := openApprovalRepo(t)
	if _, err := r.db.Exec(`INSERT INTO go_chat_sessions(id,owner_id,owner_name,title,created_at,updated_at) VALUES ('raw','owner','owner','raw',?,?)`, formatTime(unreadAt(0)), formatTime(unreadAt(0))); err != nil {
		t.Fatal(err)
	}
	insertUnreadTask(t, r, "before", "owner", "raw", "SUCCEEDED", 0)
	if _, err := r.db.Exec(`UPDATE generation_tasks SET finished_at=?, updated_at=? WHERE id='before'`, formatTaskTime(unreadAt(-30)), formatTaskTime(unreadAt(-30))); err != nil {
		t.Fatal(err)
	}
	if got := unreadCounts(t, r, "owner", "raw"); len(got) != 0 {
		t.Fatalf("task older than the session counted: %v", got)
	}
	insertUnreadTask(t, r, "after", "owner", "raw", "SUCCEEDED", 5)
	if got := unreadCounts(t, r, "owner", "raw")["raw"]; got != 1 {
		t.Fatalf("task after creation = %d, want 1", got)
	}
}
