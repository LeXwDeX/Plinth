package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type selfCheckWire1400 struct {
	TaskID          string           `json:"taskId"`
	Status          string           `json:"status"`
	RoundsUsed      int              `json:"roundsUsed"`
	RendersInRound  int              `json:"rendersInRound"`
	CorrectionsUsed int              `json:"correctionsUsed"`
	Checks          []map[string]any `json:"checks"`
	Conclusion      map[string]any   `json:"conclusion"`
}

func seedTask1400(t *testing.T, fixture *fixtureExecutionState, owner, session, id string) {
	t.Helper()
	now := time.Now().UTC()
	offering := generation.Offering{ID: "meshy/image-to-3d", ProviderID: "meshy", ProviderName: "Meshy"}
	if err := fixture.repository.ImportGenerationTasks(context.Background(), []sqlite.GenerationTaskImport{{
		Task: generation.Task{ID: generation.TaskID(id), OwnerID: generation.OwnerID(owner),
			Capability: "image-to-3d", Offering: offering, Input: json.RawMessage(`{}`), RequestHash: "hash",
			State: generation.TaskSucceeded, CreatedAt: now, UpdatedAt: now},
		Attempts: []sqlite.GenerationAttemptImport{{ID: generation.AttemptID(id + "-attempt"), Ordinal: 1, Offering: offering,
			State: generation.AttemptUpstreamSucceeded, SubmissionKey: id + "-submission", StartedAt: now, UpdatedAt: now}},
	}}); err != nil {
		t.Fatal(err)
	}
	database, err := sql.Open("sqlite", fixture.databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	// The import path carries no session; the live path always does.
	if _, err := database.Exec(`UPDATE generation_tasks SET session_id = ? WHERE id = ?`, session, id); err != nil {
		t.Fatal(err)
	}
}

// saveSelfCheck1400 stores one inspect, one render and the given number of
// corrections, with a passed conclusion when summary is set.
func saveSelfCheck1400(t *testing.T, repository *sqlite.Repository, owner, session, task, summary string, corrections int) {
	t.Helper()
	now := time.Now().UTC()
	record := chat.SelfCheckRecord{TaskID: task, CreatedAt: now, UpdatedAt: now,
		CorrectionsUsed: corrections, CorrectionTimes: slices.Repeat([]time.Time{now}, corrections),
		Checks: []chat.SelfCheckCheck{
			{Round: 1, Kind: chat.SelfCheckKindInspect, Tool: "inspect_model", OK: true, At: now},
			{Round: 1, Kind: chat.SelfCheckKindRender, Tool: "render_model_views", Views: []string{"front"}, OK: true, At: now},
		}}
	if summary != "" {
		record.Conclusion = &chat.SelfCheckConclusion{Status: "passed", Summary: summary, At: now}
	}
	if _, conflict, err := repository.SaveSelfCheck(context.Background(), owner, session, record, 0); err != nil || conflict {
		t.Fatalf("save %s/%s: conflict=%v err=%v", session, task, conflict, err)
	}
}

func branch1400(t *testing.T, handler http.Handler, cookie *http.Cookie, sessionID, messageID string) string {
	t.Helper()
	response := grantTestRequest(t, handler, cookie, http.MethodPost, "/api/v1/chat/sessions/"+sessionID+"/branch",
		`{"messageId":"`+messageID+`"}`, "")
	if response.Code != http.StatusCreated {
		t.Fatalf("branch: %d %s", response.Code, response.Body.String())
	}
	return decodeMap(t, response.Body.String())["session"].(map[string]any)["id"].(string)
}

func selfChecks1400(t *testing.T, handler http.Handler, cookie *http.Cookie, sessionID string) map[string]selfCheckWire1400 {
	t.Helper()
	response := grantTestRequest(t, handler, cookie, http.MethodGet, selfChecksPath(sessionID), "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("self-checks of %s: %d %s", sessionID, response.Code, response.Body.String())
	}
	var body struct {
		SelfChecks []selfCheckWire1400 `json:"selfChecks"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	result := map[string]selfCheckWire1400{}
	for _, item := range body.SelfChecks {
		if _, twice := result[item.TaskID]; twice {
			t.Fatalf("task %s listed twice: %s", item.TaskID, response.Body.String())
		}
		result[item.TaskID] = item
	}
	return result
}

// TestBranchSelfChecksShowInheritedConclusions: a branch, and a branch of it,
// state the conclusion an ancestor session wrote for an inherited model, with
// counters of their own, and nothing outside the branch's scope (#1400).
func TestBranchSelfChecksShowInheritedConclusions(t *testing.T) {
	t.Parallel()
	module, handler, cookie, parent := grantTestBrowserWithApplication(t, nil, []string{"user"})
	value, ok := fixtureExecutions.Load(module)
	if !ok {
		t.Fatal("missing fixture repository")
	}
	fixture := value.(*fixtureExecutionState)
	repository := fixture.repository
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Minute)
	if _, err := repository.InsertMessageIfAbsent(ctx, "owner-a", chat.Message{ID: "message-1400", SessionID: parent,
		Role: "user", Content: "make it", CreatedAt: past}, past); err != nil {
		t.Fatal(err)
	}
	for _, task := range []string{"checked", "rechecked", "corrected", "corrected-unseen", "unconcluded"} {
		seedTask1400(t, fixture, "owner-a", parent, task)
	}
	saveSelfCheck1400(t, repository, "owner-a", parent, "checked", "from the parent", 1)
	saveSelfCheck1400(t, repository, "owner-a", parent, "rechecked", "from the parent", 1)
	saveSelfCheck1400(t, repository, "owner-a", parent, "corrected", "from the parent", 1)
	saveSelfCheck1400(t, repository, "owner-a", parent, "corrected-unseen", "from the parent", 1)
	saveSelfCheck1400(t, repository, "owner-a", parent, "unconcluded", "", 1)

	branch := branch1400(t, handler, cookie, parent, "message-1400")
	// Made in the parent after the branch, and in an unrelated session: neither is the branch's.
	seedTask1400(t, fixture, "owner-a", parent, "later")
	saveSelfCheck1400(t, repository, "owner-a", parent, "later", "later", 1)
	if _, err := repository.CreateSession(ctx, chat.Session{ID: "unrelated", OwnerID: "owner-a", OwnerName: "a", Title: "x",
		CreatedAt: past, UpdatedAt: past}); err != nil {
		t.Fatal(err)
	}
	seedTask1400(t, fixture, "owner-a", "unrelated", "unrelated-task")
	saveSelfCheck1400(t, repository, "owner-a", "unrelated", "unrelated-task", "unrelated", 1)
	// The branch looked at one inherited model again without a conclusion.
	saveSelfCheck1400(t, repository, "owner-a", branch, "rechecked", "", 0)
	// It also paid for a correction of another one, which voids the older conclusion.
	saveSelfCheck1400(t, repository, "owner-a", branch, "corrected", "", 1)
	// The same without having looked at the model first; a replay counts once.
	checks := chat.NewSelfCheckService(repository, catalog.ChatSelfCheckSchema{})
	for range 2 {
		if _, found, err := checks.IncrementCorrectionsOnce(ctx, "owner-a", branch, "corrected-unseen", "operation:op-1"); err != nil || !found {
			t.Fatalf("correction of an inherited conclusion: found=%v err=%v", found, err)
		}
	}
	// A model nobody concluded on stays without a record in the branch.
	if _, found, err := checks.IncrementCorrectionsOnce(ctx, "owner-a", branch, "unconcluded", "operation:op-2"); err != nil || found {
		t.Fatalf("correction of an unchecked model: found=%v err=%v", found, err)
	}

	got := selfChecks1400(t, handler, cookie, branch)
	if len(got) != 4 {
		t.Fatalf("branch records = %+v; want checked, rechecked and the two corrected", got)
	}
	inherited := got["checked"]
	if inherited.Status != "passed" || inherited.Conclusion["summary"] != "from the parent" || len(inherited.Checks) != 2 {
		t.Fatalf("inherited = %+v", inherited)
	}
	if inherited.RoundsUsed != 0 || inherited.RendersInRound != 0 || inherited.CorrectionsUsed != 0 {
		t.Fatalf("inherited counters include the parent's: %+v", inherited)
	}
	rechecked := got["rechecked"]
	if rechecked.Status != "passed" || rechecked.RoundsUsed != 1 || rechecked.RendersInRound != 1 ||
		rechecked.CorrectionsUsed != 0 || len(rechecked.Checks) != 4 {
		t.Fatalf("rechecked = %+v; want the parent's conclusion, both evidences and the branch's own counters", rechecked)
	}
	corrected := got["corrected"]
	if corrected.Status != "unchecked" || corrected.Conclusion != nil || corrected.CorrectionsUsed != 1 || len(corrected.Checks) != 2 {
		t.Fatalf("corrected = %+v; want unchecked with the branch's own evidence", corrected)
	}
	if unseen := got["corrected-unseen"]; unseen.Status != "unchecked" || unseen.Conclusion != nil || unseen.CorrectionsUsed != 1 ||
		len(unseen.Checks) != 0 {
		t.Fatalf("corrected without a look = %+v; want unchecked with one correction", unseen)
	}
	if nested := selfChecks1400(t, handler, cookie, branch1400(t, handler, cookie, branch, copiedMessage1400(t, repository, branch))); nested["checked"].Status != "passed" ||
		nested["rechecked"].RoundsUsed != 0 || len(nested) != 2 {
		t.Fatalf("nested branch = %+v; want checked and rechecked, the corrections of its parent void the others", nested)
	}
	// A sibling branch has no part in that correction.
	if sibling := selfChecks1400(t, handler, cookie, branch1400(t, handler, cookie, parent, "message-1400")); sibling["corrected"].Status != "passed" {
		t.Fatalf("sibling branch = %+v; want the parent's conclusion", sibling)
	}
	if own := selfChecks1400(t, handler, cookie, parent); len(own) != 6 || own["checked"].RoundsUsed != 1 ||
		own["unconcluded"].Status != "unchecked" {
		t.Fatalf("parent = %+v", own)
	}
}

func copiedMessage1400(t *testing.T, repository *sqlite.Repository, session string) string {
	t.Helper()
	page, err := repository.ListMessagesPage(context.Background(), "owner-a", session, chat.MessageListQuery{Limit: 1})
	if err != nil || len(page.Messages) != 1 {
		t.Fatalf("messages of %s = %+v err=%v", session, page.Messages, err)
	}
	return page.Messages[0].ID
}

// TestBranchSelfChecksKeepTheOwnerBoundary: neither another person's branch nor
// another person's record of an inherited task is readable (#1400).
func TestBranchSelfChecksKeepTheOwnerBoundary(t *testing.T) {
	t.Parallel()
	module, handler, cookie, parent := grantTestBrowserWithApplication(t, nil, []string{"user"})
	value, ok := fixtureExecutions.Load(module)
	if !ok {
		t.Fatal("missing fixture repository")
	}
	fixture := value.(*fixtureExecutionState)
	repository := fixture.repository
	ctx := context.Background()
	now := time.Now().UTC()
	for _, message := range []struct{ owner, session, id string }{{"owner-a", parent, "message-a"}, {"owner-b", "foreign", "message-b"}} {
		if message.owner == "owner-b" {
			if _, err := repository.CreateSession(ctx, chat.Session{ID: "foreign", OwnerID: "owner-b", OwnerName: "b", Title: "x",
				CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repository.InsertMessageIfAbsent(ctx, message.owner, chat.Message{ID: message.id, SessionID: message.session,
			Role: "user", Content: "x", CreatedAt: now}, now); err != nil {
			t.Fatal(err)
		}
	}
	seedTask1400(t, fixture, "owner-a", parent, "task-a")
	seedTask1400(t, fixture, "owner-b", "foreign", "task-b")
	saveSelfCheck1400(t, repository, "owner-b", "foreign", "task-b", "secret", 1)
	// A record another person holds about owner-a's task must not become its state.
	saveSelfCheck1400(t, repository, "owner-b", "foreign", "task-a", "secret", 1)
	branch := branch1400(t, handler, cookie, parent, "message-a")
	if got := selfChecks1400(t, handler, cookie, branch); len(got) != 0 {
		t.Fatalf("branch reads another person's records: %+v", got)
	}

	foreignBranch, err := repository.BranchSession(ctx, chat.BranchRequest{OwnerID: "owner-b", SessionID: "foreign",
		MessageID: "message-b", NewSessionID: "foreign-branch", TitleTemplate: "{title}", CanvasProjectIDPrefix: "canvas", At: now,
		ActiveStates: []string{"queued", "running", "waiting_task"},
		NewID:        func(prefix string) string { return prefix + "-foreign-1400" }})
	if err != nil {
		t.Fatal(err)
	}
	response := grantTestRequest(t, handler, cookie, http.MethodGet, selfChecksPath(foreignBranch.ID), "", "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("foreign branch: %d %s", response.Code, response.Body.String())
	}
}
