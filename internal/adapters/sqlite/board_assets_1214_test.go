package sqlite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/lineage"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1214 on stored rows: the board fact frozen on the prepared input is read
// back through the grant that admitted the Task, for a running Task too and
// after the database is opened again. A payload written before the field
// existed answers nothing, and another owner reads nothing.
func TestBoardAssetsSurviveARestartAndStayWithTheirOwner1214(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.db")
	repo, err := openTestRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	created := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	stamp := formatTime(created)
	if _, err = repo.db.ExecContext(ctx, `INSERT INTO go_chat_sessions(id,owner_id,owner_name,title,created_at,updated_at) VALUES (?,?,?,?,?,?)`,
		"session-a", "owner-a", "n", "t", stamp, stamp); err != nil {
		t.Fatal(err)
	}
	offering, _ := json.Marshal(generation.Offering{ID: "model", Parameters: []schema.Parameter{
		{Name: "image", Type: "asset", Semantic: schema.SemanticReferenceImage}}})
	if err := repo.CreateInputAsset(ctx, generation.InputAsset{ID: "layer-1", OwnerID: "owner-a", StorageKey: "layer-1.png",
		OriginalFilename: "layer.png", AssetType: "image", MediaType: "image/png", Size: 9, SHA256: "aa11"}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id    string
		board []generation.AssetID
	}{{"mdl-board", []generation.AssetID{"layer-1"}}, {"mdl-old", nil}} {
		if _, err := repo.db.ExecContext(ctx, `INSERT INTO generation_tasks(id,owner_id,session_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			row.id, "owner-a", "session-a", "image-to-3d", string(offering), `{"image":"layer-1"}`, "h-"+row.id, "RUNNING", 1, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.db.ExecContext(ctx, `INSERT INTO generation_attempts(id,task_id,ordinal,offering_json,state,submission_key,started_at,updated_at) VALUES (?,?,?,?,?,?,?,?)`,
			"att-"+row.id, row.id, 1, "{}", "RUNNING", "key-"+row.id, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if err := repo.CreatePreparedInput(ctx, generation.PreparedInput{ID: generation.PreparedInputID("prepared-" + row.id), OwnerID: "owner-a",
			SessionID: "session-a", NormalizedInput: json.RawMessage(`{"image":"layer-1"}`), InputHash: "hash", BoardAssets: row.board, CreatedAt: created}); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.db.ExecContext(ctx, `INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,
			prepared_input_hash,idempotency_key,operation_id,status,task_id,source,request_version,created_at,updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,'bound',?,'human_browser',1,?,?)`, "grant-"+row.id, "owner-a", "session-a", "model", "r1", "prepared-"+row.id,
			"hash", "idem-"+row.id, "op-"+row.id, row.id, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	// A refetch (#295) copies its source's input and has no grant of its own.
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO generation_tasks(id,owner_id,session_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		"mdl-refetch", "owner-a", "session-a", "image-to-3d", string(offering), `{"image":"layer-1"}`, "h-mdl-refetch", "RUNNING", 1, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.ExecContext(ctx, `INSERT INTO generation_upstream_refetches(task_id,owner_id,session_id,source_task_id,source_attempt_id,ordinal,requested_by,created_at) VALUES (?,?,?,?,?,?,?,?)`,
		"mdl-refetch", "owner-a", "session-a", "mdl-board", "att-mdl-board", 1, "user", stamp); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if repo, err = openTestRepository(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	ids := []generation.TaskID{"mdl-board", "mdl-old", "mdl-refetch", "missing"}
	if got, err := repo.BoardAssets(ctx, "owner-a", ids); err != nil || !reflect.DeepEqual(got, map[generation.TaskID][]generation.AssetID{"mdl-board": {"layer-1"}, "mdl-refetch": {"layer-1"}}) {
		t.Fatalf("board assets = %v err=%v", got, err)
	}
	if got, err := repo.BoardAssets(ctx, "owner-b", ids); err != nil || len(got) != 0 {
		t.Fatalf("another owner read %v err=%v", got, err)
	}
	service, err := lineage.New(lineageTasks{repo}, nil, repo, lineage.Config{MaxTasks: 100})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := service.SessionPage(ctx, "owner-a", "session-a", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]lineage.Input{}
	for _, node := range graph.Nodes {
		if node.TaskID != "" {
			got[node.TaskID] = node.Inputs
		}
	}
	want := map[string][]lineage.Input{
		"mdl-board":   {{AssetID: "layer-1", Source: lineage.InputUpload, Board: true}},
		"mdl-old":     {{AssetID: "layer-1", Source: lineage.InputUpload}},
		"mdl-refetch": {{AssetID: "layer-1", Source: lineage.InputUpload, Board: true}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs = %+v, want %+v", got, want)
	}
}

// Every read of a version-chain page asks for its Tasks' board facts, and the
// grant table only grows: the read must start from the listed Tasks, not walk
// every grant of the owner.
func TestBoardAssetsReadStartsFromTheListedTasks1214(t *testing.T) {
	repo, err := openTestRepository(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	for _, count := range []int{1, 50, boardAssetsBatch} {
		args := []any{"owner-a", "owner-a"}
		for range count {
			args = append(args, "task")
		}
		for first, query := range map[string]string{"grants": boardAssetsSQL(count), "refetch": refetchBoardAssetsSQL(count)} {
			rows, err := repo.db.Query("EXPLAIN QUERY PLAN "+query, args...)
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
			if len(plan) == 0 || !strings.HasPrefix(plan[0], "SEARCH "+first) || !strings.Contains(plan[0], "(task_id=?)") {
				t.Fatalf("%d tasks: the read does not start from task_id:\n%s", count, strings.Join(plan, "\n"))
			}
		}
	}
}
