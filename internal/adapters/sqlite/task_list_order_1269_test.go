package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// lastInserted shares the instant of "e" and "f" but reads before them as an ID,
// so only insertion order puts it first.
const lastInserted = "0"

var newestTasksFirst = append([]string{lastInserted}, newestFirst...)

func seedTaskList1269(t *testing.T, r *Repository) {
	t.Helper()
	for _, id := range append(slices.Clone(orderInsertion), lastInserted) {
		seedReadProjectionTask(t, r, id, `{}`)
		created := orderTime(id)
		if id == lastInserted {
			created = orderTime("f")
		}
		// "a" is active, every other Task is finished.
		state := "SUCCEEDED"
		if id == "a" {
			state = "RUNNING"
		}
		if _, err := r.db.Exec(`UPDATE generation_tasks SET created_at = ?, state = ? WHERE id = ?`, created, state, id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskListFollowsTimeWithinOneSecond1269(t *testing.T) {
	r, err := openTestRepository(filepath.Join(t.TempDir(), "order.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	seedTaskList1269(t, r)
	ctx := context.Background()
	for _, scope := range []generation.TaskListScope{generation.OwnTasks("owner"), generation.AllTasks()} {
		page, err := r.List(ctx, scope, generation.ListQuery{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if got := idsOf(page.Tasks, "ID"); !slices.Equal(got, newestTasksFirst) {
			t.Errorf("list order = %v, want %v", got, newestTasksFirst)
		}
		page, err = r.List(ctx, scope, generation.ListQuery{Limit: 10, ActiveFirst: true})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := idsOf(page.Tasks, "ID"), []string{"a", lastInserted, "f", "e", "b", "c", "d"}; !slices.Equal(got, want) {
			t.Errorf("active first order = %v, want %v", got, want)
		}
		for limit := 1; limit <= len(newestTasksFirst); limit++ {
			got, cursor := []string{}, ""
			for range newestTasksFirst {
				page, err := r.List(ctx, scope, generation.ListQuery{Limit: limit, Cursor: cursor})
				if err != nil {
					t.Fatal(err)
				}
				if page.Total != len(newestTasksFirst) {
					t.Fatalf("total = %d", page.Total)
				}
				got = append(got, idsOf(page.Tasks, "ID")...)
				if cursor = page.NextCursor; cursor == "" {
					break
				}
			}
			if cursor != "" || !slices.Equal(got, newestTasksFirst) {
				t.Errorf("cursor pages of %d = %v, want %v", limit, got, newestTasksFirst)
			}
		}
	}
}

// A Task deleted between two pages still marks the place of the cursor.
func TestTaskListCursorSurvivesDeletedTask1269(t *testing.T) {
	r, err := openTestRepository(filepath.Join(t.TempDir(), "deleted.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	seedTaskList1269(t, r)
	ctx, scope := context.Background(), generation.OwnTasks("owner")
	page, err := r.List(ctx, scope, generation.ListQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(`INSERT INTO generation_task_tombstones(task_id,actor_id,deleted_at) VALUES (?,'owner','2026-12-01T09:00:00Z')`, page.Tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	page, err = r.List(ctx, scope, generation.ListQuery{Limit: 10, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(page.Tasks, "ID"); !slices.Equal(got, newestTasksFirst[1:]) {
		t.Errorf("page after a deleted Task = %v, want %v", got, newestTasksFirst[1:])
	}
}

// Offline retention removes the Task row itself. A cursor handed out before must
// not drop the Tasks that share its instant.
func TestTaskListCursorSurvivesRemovedTask1269(t *testing.T) {
	r, err := openTestRepository(filepath.Join(t.TempDir(), "removed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	seedTaskList1269(t, r)
	ctx, scope := context.Background(), generation.OwnTasks("owner")
	page, err := r.List(ctx, scope, generation.ListQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(`DELETE FROM generation_tasks WHERE id = ?`, page.Tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	page, err = r.List(ctx, scope, generation.ListQuery{Limit: 10, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(page.Tasks, "ID"); !slices.Equal(got, newestTasksFirst[1:]) {
		t.Errorf("page after a removed Task = %v, want %v", got, newestTasksFirst[1:])
	}
}

// Run explicitly with PLINTH_TASK_LIST_PROFILE=1 to repeat the measurement
// quoted in time_order.go: 5,000 Tasks of one owner among 50,000.
func TestTaskListSortCost1269(t *testing.T) {
	if os.Getenv("PLINTH_TASK_LIST_PROFILE") == "" {
		t.Skip("latency evidence, set PLINTH_TASK_LIST_PROFILE=1")
	}
	r, err := openTestRepository(filepath.Join(t.TempDir(), "cost.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 49999)
		INSERT INTO generation_tasks(id,owner_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at)
		SELECT printf('task-%05d', i), printf('owner-%d', i % 10), 'text-to-image', '{"id":"offering"}', '{}', 'hash', 'SUCCEEDED', 1,
			strftime('%Y-%m-%dT%H:%M:%S', 1790000000 + i, 'unixepoch') || '.5Z', '2026-12-01T00:00:00Z' FROM n`); err != nil {
		t.Fatal(err)
	}
	active := taskListActiveGroup + `, `
	for _, scope := range []struct{ name, where string }{{"one owner, 5000 rows", "owner_id = 'owner-3'"}, {"all owners, 50000 rows", "1 = 1"}} {
		for _, order := range []struct{ name, by string }{
			{"text order, active first", active + `created_at DESC, id DESC`}, {"time order, active first", taskListActiveOrder},
			{"text order", `created_at DESC, id DESC`}, {"time order", taskListOrder},
		} {
			durations := make([]time.Duration, 41)
			for index := range durations {
				start := time.Now()
				if _, err := r.listTaskIDs(context.Background(), r.db, []string{scope.where, taskNotDeleted1269}, nil, order.by, 21, 0); err != nil {
					t.Fatal(err)
				}
				durations[index] = time.Since(start)
			}
			sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
			t.Logf("%s; %s: median %s, max %s", scope.name, order.name, durations[20], durations[40])
		}
	}
}

const taskNotDeleted1269 = `NOT EXISTS (SELECT 1 FROM generation_task_tombstones WHERE task_id = generation_tasks.id)`
