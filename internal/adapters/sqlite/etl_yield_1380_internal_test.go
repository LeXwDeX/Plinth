package sqlite

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"
	"time"
)

// Back-to-back ETL transactions used to keep another connection waiting until
// its busy timeout expired, although no single transaction was that long
// (#1380). The import holds the lock for 4s in total here and the other writer
// gives up after 3s, so it only succeeds when the import pauses in between.
func TestETLImportLetsAnotherWriterInBetweenTransactions_1380(t *testing.T) {
	t.Parallel()
	const hold, transactions = 500 * time.Millisecond, 8
	for _, test := range []struct {
		name     string
		calls    int
		perCall  int
		rowTotal int
	}{
		{"batches of one domain", 1, transactions, transactions * etlImportBatchSize},
		{"one row per call", transactions, 1, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "target.db")
			repository, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = repository.Close() }()
			live, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+
				url.Values{"_pragma": {"busy_timeout(3000)"}}.Encode())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = live.Close() }()

			locked := make(chan struct{})
			imported := make(chan error, 1)
			go func() {
				first := true
				for call := range test.calls {
					_, err := repository.importETLBatches(t.Context(), "yield", test.rowTotal,
						func(tx *sql.Tx, start, _ int) (ImportStats, error) {
							if _, err := tx.Exec(`INSERT INTO etl_import_items (domain, source_id, migrated_at)
								VALUES ('yield', ?, '')`, call*test.rowTotal+start); err != nil {
								return ImportStats{}, err
							}
							if first {
								first = false
								close(locked)
							}
							time.Sleep(hold)
							return ImportStats{}, nil
						})
					if err != nil {
						imported <- err
						return
					}
				}
				imported <- nil
			}()
			select {
			case <-locked:
			case err := <-imported:
				t.Fatalf("import ended before it took the lock: %v", err)
			}
			if _, err := live.Exec(`INSERT INTO etl_import_items (domain, source_id, migrated_at)
				VALUES ('live', 'x', '')`); err != nil {
				t.Errorf("a live write during the import: %v", err)
			}
			if err := <-imported; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestETLYieldStopsWhenCanceled_1380(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var repository Repository
	if err := repository.yieldETLWriteLock(ctx, etlHoldLimit-1); err != nil {
		t.Fatalf("a short hold must not pause: %v", err)
	}
	if err := repository.yieldETLWriteLock(ctx, 1); err == nil {
		t.Fatal("a canceled import must not go on after the pause")
	}
}
