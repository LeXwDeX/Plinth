package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providerstatus"
)

// providerTaskFixture writes one stored Task with its Attempts and events the
// way the kernel leaves them.
type providerTaskFixture struct {
	// An empty provider is stored as a record without one.
	id, owner, provider, state string
	// failure is the Task's own failure_json.
	failure  string
	finished time.Time
	// attempts, oldest first; the last one is the current Attempt.
	attempts []providerAttemptFixture
	deleted  bool
}

type providerAttemptFixture struct{ state, failure, queue string }

func storeProviderTask(t *testing.T, repo *Repository, now time.Time, task providerTaskFixture) {
	t.Helper()
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := repo.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	stamp := formatTime(now.Add(-24 * time.Hour))
	var finished any
	if !task.finished.IsZero() {
		finished = formatTime(task.finished)
	}
	current := ""
	if len(task.attempts) > 0 {
		current = fmt.Sprintf("att-%s-%d", task.id, len(task.attempts))
	}
	exec(`INSERT INTO generation_tasks(id,owner_id,capability,offering_json,input_json,request_hash,state,current_attempt_id,version,created_at,updated_at,finished_at,failure_json)
		VALUES (?,?,'text-to-image',json_patch('{"id":"offering"}',json_object('provider_id',?)),'{"prompt":"secret"}',?,?,?,1,?,?,?,?)`,
		task.id, task.owner, nullString(task.provider), "h-"+task.id, task.state, nullString(current), stamp, stamp, finished, nullString(task.failure))
	for index, attempt := range task.attempts {
		exec(`INSERT INTO generation_attempts(id,task_id,ordinal,offering_json,state,submission_key,failure_json,last_observation_queue_json,started_at,updated_at)
			VALUES (?,?,?,'{}',?,?,?,?,?,?)`,
			fmt.Sprintf("att-%s-%d", task.id, index+1), task.id, index+1, attempt.state,
			fmt.Sprintf("key-%s-%d", task.id, index+1), nullString(attempt.failure), nullString(attempt.queue), stamp, stamp)
	}
	event := now
	if !task.finished.IsZero() {
		event = task.finished
	}
	exec(`INSERT INTO generation_task_events(task_id,event_type,data_json,created_at) VALUES (?,'task.event','{}',?)`, task.id, formatTime(event))
	if task.deleted {
		exec(`INSERT INTO generation_task_tombstones(task_id,actor_id,deleted_at) VALUES (?,?,?)`, task.id, task.owner, stamp)
	}
}

func openProviderTaskRepository(t *testing.T) *Repository {
	t.Helper()
	repo, err := openTestRepository(filepath.Join(t.TempDir(), "provider.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo
}

// #1263: the four counts of each provider over every owner's Tasks, from the
// states and Attempts the kernel stores.
func TestProviderTaskCountsFollowTheStoredStates1263(t *testing.T) {
	repo := openProviderTaskRepository(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	since := now.Add(-10 * time.Minute)
	recent := now.Add(-time.Minute)
	const limited = `{"class":"rate_limited","rate_limit_queued":true}`
	const failed = `{"class":"transport"}`
	// Older Tasks first: events are appended in time order.
	for _, task := range []providerTaskFixture{
		{id: "old-failed", owner: "a", provider: "meshy", state: "FAILED", finished: since.Add(-time.Millisecond)},
		{id: "edge-failed", owner: "a", provider: "meshy", state: "FAILED", finished: since},
		// A whole second and a fraction of it order wrongly as text ("…00Z" > "…00.5Z").
		{id: "fraction-ok", owner: "b", provider: "meshy", state: "SUCCEEDED", finished: since.Add(500 * time.Millisecond)},
		// Failed twice, then delivered: one success, no failure.
		{id: "retried-ok", owner: "b", provider: "meshy", state: "SUCCEEDED", finished: recent,
			attempts: []providerAttemptFixture{{state: "FAILED", failure: failed}, {state: "FAILED", failure: failed}, {state: "UPSTREAM_SUCCEEDED"}}},
		{id: "canceled", owner: "a", provider: "meshy", state: "CANCELED", finished: recent},
		// The person deleted it afterwards; the provider still failed it.
		{id: "deleted-failed", owner: "a", provider: "tripo", state: "FAILED", finished: recent, deleted: true},

		{id: "waiting", owner: "a", provider: "meshy", state: "QUEUED"},
		{id: "rate-limited", owner: "b", provider: "meshy", state: "QUEUED", attempts: []providerAttemptFixture{{state: "FAILED", failure: limited}}},
		{id: "upstream-queued", owner: "b", provider: "meshy", state: "RUNNING", attempts: []providerAttemptFixture{{state: "RUNNING", queue: `{"ahead":3}`}}},
		{id: "upstream-queued-unknown", owner: "b", provider: "meshy", state: "RUNNING", attempts: []providerAttemptFixture{{state: "RUNNING", queue: `{}`}}},
		{id: "submitting", owner: "a", provider: "meshy", state: "RUNNING", attempts: []providerAttemptFixture{{state: "SUBMITTING"}}},
		{id: "running", owner: "a", provider: "meshy", state: "RUNNING", attempts: []providerAttemptFixture{{state: "RUNNING", queue: "null"}}},
		{id: "materializing", owner: "b", provider: "meshy", state: "MATERIALIZING", attempts: []providerAttemptFixture{{state: "UPSTREAM_SUCCEEDED", queue: `{"ahead":1}`}}},
		// A deleted Task is never run again, whatever state it was left in.
		{id: "deleted-queued", owner: "a", provider: "meshy", state: "QUEUED", deleted: true},
		{id: "deleted-running", owner: "a", provider: "meshy", state: "RUNNING", deleted: true, attempts: []providerAttemptFixture{{state: "RUNNING"}}},
	} {
		storeProviderTask(t, repo, now, task)
	}
	got, err := repo.ProviderTaskCounts(context.Background(), since, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]providerstatus.Counts{
		"meshy": {Queued: 4, Running: 3, Succeeded: 2, Failed: 1},
		"tripo": {Failed: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
}

// #1289: a Task that names no provider is counted under the empty name instead
// of failing the read, and the failures of the classes asked for are counted
// both in Failed and on their own.
func TestProviderTaskCountsKeepAnUnattributedTaskAndUserFailuresApart1289(t *testing.T) {
	repo := openProviderTaskRepository(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	since, recent := now.Add(-10*time.Minute), now.Add(-time.Minute)
	for _, task := range []providerTaskFixture{
		{id: "nameless-failed", owner: "a", state: "FAILED", finished: recent},
		{id: "nameless-waiting", owner: "a", state: "QUEUED"},
		{id: "refused", owner: "a", provider: "meshy", state: "FAILED", finished: recent, failure: `{"class":"content_rejected"}`},
		{id: "invalid", owner: "a", provider: "meshy", state: "FAILED", finished: recent, failure: `{"class":"invalid_input"}`},
		{id: "vendor", owner: "a", provider: "meshy", state: "FAILED", finished: recent, failure: `{"class":"timed_out"}`},
		{id: "no-class", owner: "a", provider: "meshy", state: "FAILED", finished: recent},
	} {
		storeProviderTask(t, repo, now, task)
	}
	for _, tc := range []struct {
		classes []generation.FailureClass
		user    int
	}{
		{nil, 0},
		{[]generation.FailureClass{generation.FailureContentRejected, generation.FailureInvalidInput}, 2},
	} {
		got, err := repo.ProviderTaskCounts(context.Background(), since, tc.classes)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]providerstatus.Counts{"": {Queued: 1, Failed: 1}, "meshy": {Failed: 4, UserFailed: tc.user}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("classes %v: counts = %+v, want %+v", tc.classes, got, want)
		}
	}
}

// A slow commit may append an event that is older than its neighbours; the
// walk back over the events must not stop at it and lose the ones before it.
func TestProviderTaskCountsReadPastALateEvent1263(t *testing.T) {
	repo := openProviderTaskRepository(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	since := now.Add(-10 * time.Minute)
	storeProviderTask(t, repo, now, providerTaskFixture{id: "inside", owner: "a", provider: "meshy", state: "FAILED", finished: since.Add(time.Second)})
	storeProviderTask(t, repo, now, providerTaskFixture{id: "late", owner: "a", provider: "meshy", state: "FAILED", finished: since.Add(-time.Minute)})
	got, err := repo.ProviderTaskCounts(context.Background(), since, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (providerstatus.Counts{Failed: 1}); got["meshy"] != want {
		t.Fatalf("counts = %+v, want %+v", got["meshy"], want)
	}
}

// The read is shared by every open page and the Task table only grows: it must
// find the active Tasks by state and the finished ones by id.
func TestProviderTaskCountsNeverScanTheTaskTable1263(t *testing.T) {
	repo := openProviderTaskRepository(t)
	args, err := providerTaskCountsArgs(time.Now(), []generation.FailureClass{generation.FailureInvalidInput})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.db.Query("EXPLAIN QUERY PLAN "+providerTaskCountsSQL, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(plan, "\n")
	t.Logf("plan:\n%s", text)
	for _, detail := range plan {
		if strings.HasPrefix(detail, "SCAN generation_tasks") || strings.HasPrefix(detail, "SCAN summary") ||
			strings.HasPrefix(detail, "SCAN queue_attempt") {
			t.Fatalf("table scan %q in:\n%s", detail, text)
		}
	}
	for _, want := range []string{
		"SEARCH generation_tasks USING INDEX generation_tasks_ready (state=?)",
		// The events after the last old one, by their primary key; the walk to
		// that event goes back from the newest and stops there.
		"SEARCH recent USING INTEGER PRIMARY KEY (rowid>?)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("plan lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "USE TEMP B-TREE FOR ORDER BY") {
		t.Fatalf("the walk back over the events is a sort:\n%s", text)
	}
}
