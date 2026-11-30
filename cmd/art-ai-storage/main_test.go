package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
)

func TestRunCheckEmitsReadOnlyIntegrityReport(t *testing.T) {
	root := t.TempDir()
	store, err := local.New(root)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := store.PutBlob(t.Context(), bytes.NewBufferString("expected bytes"), "image/png", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, blob.StorageKey), []byte("corrupt bytes!"), 0o600); err != nil {
		t.Fatal(err)
	}
	databasePath := filepath.Join(t.TempDir(), "refs.db")
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE generation_assets (id TEXT, storage_key TEXT, size_bytes INTEGER, sha256 TEXT)`,
		`CREATE TABLE generation_input_assets (id TEXT, storage_key TEXT, size_bytes INTEGER, sha256 TEXT)`,
		`CREATE TABLE generation_artifact_claims (attempt_id TEXT, claim_id TEXT, stored_asset_json TEXT)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO generation_assets VALUES (?, ?, ?, ?)`, "output", blob.StorageKey, blob.Size, blob.SHA256); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(context.Background(), []string{"--storage", root, "--database", databasePath, "--check"}, &output); err != nil {
		t.Fatal(err)
	}
	var report local.IntegrityReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report %q: %v", output.String(), err)
	}
	if !report.ReadOnly || report.ReferenceCount != 1 || report.IssueCount != 1 || len(report.Issues) != 1 || report.Issues[0].Status != "corrupt" || report.Issues[0].References[0].SourceID != "output" {
		t.Fatalf("unexpected integrity output: %+v", report)
	}
	if err := os.WriteFile(filepath.Join(root, blob.StorageKey), []byte("corrupt bytes!"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// #291: the dry run reports the asset previews of the default Schema's cache folder with the blobs.
func TestRunDryRunReportsAssetPreviewsOfTheSchemaFolder(t *testing.T) {
	root := t.TempDir()
	store, err := local.New(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("ab", 32)
	preview := filepath.Join(root, "asset-previews", "ab", digest+"-512.png")
	if err := os.MkdirAll(filepath.Dir(preview), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(preview, []byte("preview"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(preview, old, old); err != nil {
		t.Fatal(err)
	}
	databasePath := filepath.Join(t.TempDir(), "refs.db")
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE generation_assets (id TEXT, storage_key TEXT, size_bytes INTEGER, sha256 TEXT)`,
		`CREATE TABLE generation_input_assets (id TEXT, storage_key TEXT, size_bytes INTEGER, sha256 TEXT)`,
		`CREATE TABLE generation_artifact_claims (attempt_id TEXT, claim_id TEXT, stored_asset_json TEXT)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(context.Background(), []string{"--storage", root, "--database", databasePath}, &output); err != nil {
		t.Fatal(err)
	}
	var report local.MaintenanceReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report %q: %v", output.String(), err)
	}
	if !report.DryRun || report.PreviewSubdirectory != "asset-previews" || report.PreviewOrphanCount != 1 || len(report.Candidates) != 1 ||
		report.Candidates[0].StorageKey != "asset-previews/ab/"+digest+"-512.png" || report.DeletedCount != 0 {
		t.Fatalf("unexpected maintenance output: %+v", report)
	}
	if _, err := os.Stat(preview); err != nil {
		t.Fatalf("dry run removed the preview: %v", err)
	}
}

// #762: the upgrade drill reads its integrity verdict from this mode, so a
// database the engine wrote consistently must pass here, including the
// expression index on unixepoch(created_at,'subsec') whose sub-millisecond
// carry a system sqlite3 evaluates differently.
func TestRunIntegrityPassesAConsistentDatabaseWithoutWriting(t *testing.T) {
	databasePath := writeIntegrityDatabase(t,
		`PRAGMA journal_mode = WAL`,
		`CREATE TABLE parents (id TEXT PRIMARY KEY)`,
		`CREATE TABLE generation_tasks (id TEXT PRIMARY KEY, parent_id TEXT REFERENCES parents(id), created_at TEXT NOT NULL)`,
		`CREATE INDEX generation_tasks_unix_created ON generation_tasks(unixepoch(created_at,'subsec') DESC, id DESC)`,
		`INSERT INTO parents VALUES ('p')`,
		`INSERT INTO generation_tasks VALUES ('a', 'p', '2026-11-29T12:00:00.9999999Z'), ('b', 'p', '2026-11-29T12:00:00.1239995Z'), ('c', NULL, '2026-11-29T12:00:01Z')`,
	)
	before := directorySnapshot(t, filepath.Dir(databasePath))
	var output bytes.Buffer
	if err := run(context.Background(), []string{"--integrity", "--database", databasePath}, &output); err != nil {
		t.Fatalf("consistent database failed: %v (%s)", err, output.String())
	}
	var report sqlite.IntegrityReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report %q: %v", output.String(), err)
	}
	if !report.OK || !report.ReadOnly || len(report.IntegrityCheck) != 1 || report.IntegrityCheck[0] != "ok" ||
		report.ForeignKeyViolationCount != 0 || report.ForeignKeyCheck == nil || len(report.ForeignKeyCheck) != 0 {
		t.Fatalf("unexpected integrity report: %+v", report)
	}
	if after := directorySnapshot(t, filepath.Dir(databasePath)); !reflect.DeepEqual(before, after) {
		t.Fatalf("integrity check changed the data directory: %v -> %v", before, after)
	}
}

func TestRunIntegrityFailsOnARowMissingFromAnIndex(t *testing.T) {
	databasePath := writeIntegrityDatabase(t,
		`CREATE TABLE items (id INTEGER PRIMARY KEY, label TEXT NOT NULL)`,
		`CREATE INDEX items_label ON items(label)`,
		`INSERT INTO items(label) VALUES ('b'), ('a'), ('c')`,
		// The index b-tree keeps its label entries while its definition now
		// says id: every row is missing from the index as the schema states it.
		`PRAGMA writable_schema = ON`,
		`UPDATE sqlite_schema SET sql = 'CREATE INDEX items_label ON items(id)' WHERE name = 'items_label'`,
	)
	var output bytes.Buffer
	err := run(context.Background(), []string{"--integrity", "--database", databasePath}, &output)
	if err == nil {
		t.Fatalf("damaged index passed: %s", output.String())
	}
	var report sqlite.IntegrityReport
	if decodeErr := json.Unmarshal(output.Bytes(), &report); decodeErr != nil {
		t.Fatalf("invalid JSON report %q: %v", output.String(), decodeErr)
	}
	if report.OK || len(report.IntegrityCheck) == 0 || report.IntegrityCheck[0] == "ok" ||
		!strings.Contains(strings.Join(report.IntegrityCheck, "\n"), "missing from index items_label") {
		t.Fatalf("unexpected integrity report: %+v", report)
	}
}

func TestRunIntegrityReportsForeignKeyViolations(t *testing.T) {
	databasePath := writeIntegrityDatabase(t,
		`CREATE TABLE parents (id TEXT PRIMARY KEY)`,
		`CREATE TABLE children (id TEXT PRIMARY KEY, parent_id TEXT REFERENCES parents(id))`,
		`INSERT INTO children VALUES ('orphan', 'gone')`,
	)
	var output bytes.Buffer
	if err := run(context.Background(), []string{"--integrity", "--database", databasePath}, &output); err == nil {
		t.Fatalf("dangling reference passed: %s", output.String())
	}
	var report sqlite.IntegrityReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report %q: %v", output.String(), err)
	}
	if report.OK || report.IntegrityCheck[0] != "ok" || report.ForeignKeyViolationCount != 1 || len(report.ForeignKeyCheck) != 1 ||
		report.ForeignKeyCheck[0].Table != "children" || report.ForeignKeyCheck[0].Parent != "parents" || report.ForeignKeyCheck[0].RowID == nil {
		t.Fatalf("unexpected integrity report: %+v", report)
	}
}

func TestRunIntegrityTakesOnlyADatabase(t *testing.T) {
	databasePath := writeIntegrityDatabase(t, `CREATE TABLE items (id TEXT PRIMARY KEY)`)
	missing := filepath.Join(t.TempDir(), "absent.db")
	for name, args := range map[string][]string{
		"no database":  {"--integrity"},
		"with storage": {"--integrity", "--database", databasePath, "--storage", t.TempDir()},
		"with catalog": {"--integrity", "--database", databasePath, "--catalog", "schema.json"},
		"with check":   {"--integrity", "--database", databasePath, "--check"},
		"with execute": {"--integrity", "--database", databasePath, "--execute"},
		"extra args":   {"--integrity", "--database", databasePath, "more"},
		"missing file": {"--integrity", "--database", missing},
	} {
		var output bytes.Buffer
		if err := run(context.Background(), args, &output); err == nil {
			t.Fatalf("%s: accepted %v", name, args)
		}
		if output.Len() != 0 {
			t.Fatalf("%s: wrote a report %q", name, output.String())
		}
	}
	if _, err := os.Lstat(missing); !os.IsNotExist(err) {
		t.Fatalf("integrity check created the missing database: %v", err)
	}
}

func writeIntegrityDatabase(t *testing.T, statements ...string) string {
	t.Helper()
	databasePath := filepath.Join(t.TempDir(), "art-ai.db")
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return databasePath
}

func directorySnapshot(t *testing.T, directory string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := map[string]string{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(data)
		snapshot[entry.Name()] = hex.EncodeToString(digest[:])
	}
	return snapshot
}
