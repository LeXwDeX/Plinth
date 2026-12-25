package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

var unfinished1401 = []generation.TaskState{generation.TaskQueued, generation.TaskRunning, generation.TaskMaterializing}

// One owner with a long history and one Task at work: the filtered list holds
// that Task alone on its first page, and never another owner's.
func TestUnfinishedTaskListSkipsTheHistory1401(t *testing.T) {
	r, err := openTestRepository(filepath.Join(t.TempDir(), "unfinished.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 801)
		INSERT INTO generation_tasks(id,owner_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at)
		SELECT printf('task-%03d', i), printf('owner-%d', i % 2), 'text-to-image', '{"id":"offering"}', '{}', 'hash',
			CASE WHEN i < 2 THEN 'RUNNING' WHEN i % 6 < 2 THEN 'FAILED' WHEN i % 6 < 4 THEN 'CANCELED' ELSE 'SUCCEEDED' END, 1,
			strftime('%Y-%m-%dT%H:%M:%S', 1790000000 + i, 'unixepoch') || 'Z', '2026-12-01T00:00:00Z' FROM n`); err != nil {
		t.Fatal(err)
	}
	page, err := r.List(context.Background(), generation.OwnTasks("owner-0"), generation.ListQuery{States: unfinished1401, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Tasks) != 1 || page.Tasks[0].ID != "task-000" || page.Total != 1 || page.NextCursor != "" {
		t.Fatalf("unfinished page: tasks=%d total=%d cursor=%q", len(page.Tasks), page.Total, page.NextCursor)
	}

	// The state index of the scheduler narrows the rows to the few at work; by
	// owner, SQLite would read the state of every Task the owner ever ran. With a
	// capability or a session the owner must stay in the index, or every owner's
	// Tasks are read.
	for _, tc := range []struct {
		query     generation.ListQuery
		condition string
		args      []any
		want      string
	}{
		{generation.ListQuery{States: unfinished1401}, "", []any{"owner-0"},
			"SEARCH generation_tasks USING INDEX generation_tasks_ready (state=?)"},
		{generation.ListQuery{States: unfinished1401, Capability: generation.TextToImage}, " AND capability = ?", []any{"owner-0", "text-to-image"},
			"SEARCH generation_tasks USING INDEX generation_tasks_owner_capability_active_created (owner_id=? AND capability=?)"},
		{generation.ListQuery{States: unfinished1401, SessionID: "session"}, " AND session_id = ?", []any{"owner-0", "session"},
			"SEARCH generation_tasks USING INDEX generation_tasks_owner_session_created (owner_id=? AND session_id=?)"},
	} {
		if plan := unfinishedPlan1401(t, r, taskListOwnerClause(tc.query)+tc.condition, tc.args); !strings.Contains(plan, tc.want) {
			t.Errorf("capability %q, session %q: unexpected plan: %s", tc.query.Capability, tc.query.SessionID, plan)
		}
	}
}

func unfinishedPlan1401(t *testing.T, r *Repository, condition string, args []any) string {
	t.Helper()
	rows, err := r.db.Query("EXPLAIN QUERY PLAN SELECT id FROM generation_tasks WHERE NOT EXISTS (SELECT 1 FROM generation_task_tombstones tombstone WHERE tombstone.task_id = generation_tasks.id) AND "+condition+" AND state IN (?,?,?) ORDER BY "+taskListOrder+" LIMIT 51 OFFSET 0", append(args, "QUEUED", "RUNNING", "MATERIALIZING")...)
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
	return strings.Join(plan, "; ")
}
