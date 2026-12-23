package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/generation"
	sqliteDriver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const outsideWriterDatabase = "PLINTH_TEST_OUTSIDE_WRITER_DATABASE"

// TestRetentionOutsideWriterProcess1269 is the body of the second process that
// outsideWriter starts; it does nothing in a normal test run. POSIX locks never
// conflict inside one process, so only another process can observe them.
func TestRetentionOutsideWriterProcess1269(t *testing.T) {
	path := os.Getenv(outsideWriterDatabase)
	if path == "" {
		t.Skip("runs only as the second process of the lock tests")
	}
	db, e := sql.Open("sqlite", retentionDSN(path, "rw"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	_, e = db.Exec("CREATE TABLE outside_writer (id INTEGER); DROP TABLE outside_writer")
	var failure *sqliteDriver.Error
	switch {
	case e == nil:
		fmt.Println("outside-writer=committed")
	case errors.As(e, &failure) && failure.Code()&0xff == sqlite3.SQLITE_BUSY:
		fmt.Println("outside-writer=busy")
	default:
		t.Fatal(e)
	}
}

// outsideWriter reports whether another process can commit a write now.
func outsideWriter(t *testing.T, path string) bool {
	t.Helper()
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "-test.run=^TestRetentionOutsideWriterProcess1269$", "-test.v")
	command.Env = append(os.Environ(), outsideWriterDatabase+"="+path)
	out, e := command.CombinedOutput()
	committed, busy := strings.Contains(string(out), "outside-writer=committed"), strings.Contains(string(out), "outside-writer=busy")
	if e != nil || committed == busy {
		t.Fatalf("outside writer process: %v\n%s", e, out)
	}
	return committed
}

// lockProbe has a second process try to write after every step of the service
// that must run under the write reservation.
type lockProbe struct {
	t       *testing.T
	path    string
	reached map[string]bool
}

func (p *lockProbe) held(step string) {
	p.t.Helper()
	p.reached[step] = true
	if outsideWriter(p.t, p.path) {
		p.t.Errorf("another process wrote to the database after %s", step)
	}
}

type probedSession struct {
	*RetentionSession
	probe *lockProbe
}

func (s probedSession) Inventory(ctx context.Context) (generation.RetentionInventory, error) {
	defer s.probe.held("Inventory")
	return s.RetentionSession.Inventory(ctx)
}
func (s probedSession) BackupAndVerify(ctx context.Context, directory string) (string, error) {
	defer s.probe.held("BackupAndVerify")
	return s.RetentionSession.BackupAndVerify(ctx, directory)
}
func (s probedSession) ReserveCleanup(ctx context.Context) error {
	defer s.probe.held("ReserveCleanup")
	return s.RetentionSession.ReserveCleanup(ctx)
}

type probedFiles struct {
	*local.RetentionFiles
	probe      *lockProbe
	failRemove bool
}

func (f *probedFiles) PrepareBackup(ctx context.Context, directory, database string, files []generation.RetentionFile) error {
	defer f.probe.held("PrepareBackup")
	return f.RetentionFiles.PrepareBackup(ctx, directory, database, files)
}
func (f *probedFiles) SaveManifest(ctx context.Context, directory string, m generation.RetentionManifest) error {
	defer f.probe.held("SaveManifest")
	return f.RetentionFiles.SaveManifest(ctx, directory, m)
}
func (f *probedFiles) Backup(ctx context.Context, files []generation.RetentionFile, directory string) error {
	defer f.probe.held("Backup")
	return f.RetentionFiles.Backup(ctx, files, directory)
}
func (f *probedFiles) VerifyBackup(ctx context.Context, directory string, m generation.RetentionManifest, hash string) error {
	// The last step before DeleteAndRecord, and the first one of a cleanup.
	defer f.probe.held("VerifyBackup")
	return f.RetentionFiles.VerifyBackup(ctx, directory, m, hash)
}
func (f *probedFiles) Remove(ctx context.Context, file generation.RetentionFile) error {
	defer f.probe.held("Remove")
	if f.failRemove {
		return errors.New("fixture unlink failure")
	}
	return f.RetentionFiles.Remove(ctx, file)
}

func retentionDatabase1269(t *testing.T, journal string) (path, cas string) {
	t.Helper()
	root := retentionTestDir(t)
	path, cas = filepath.Join(root, "source.sqlite"), filepath.Join(root, "cas")
	r, e := openTestRepository(path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	data := []byte("retention-lock-fixture")
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	key := "blobs/" + digest[:2] + "/" + digest + ".bin"
	if e = os.MkdirAll(filepath.Dir(filepath.Join(cas, key)), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(cas, key), data, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = r.db.Exec(`INSERT INTO generation_input_assets(id,owner_id,storage_key,media_type,size_bytes,sha256,created_at) VALUES ('isolated-input','owner',?,'application/octet-stream',?,?,'2020-01-01T00:00:00Z')`, key, len(data), digest); e != nil {
		t.Fatal(e)
	}
	var mode string
	if e = r.db.QueryRow("PRAGMA journal_mode = " + journal).Scan(&mode); e != nil || !strings.EqualFold(mode, journal) {
		t.Fatalf("journal mode %q: %v", mode, e)
	}
	return path, cas
}

// #1269: closing any descriptor of a file drops every POSIX lock this process
// holds on it, so no check may open and close the database or its sidecars
// while the session relies on its write reservation.
func TestRetentionHoldsWriteLockAgainstOtherProcesses1269(t *testing.T) {
	for _, journal := range []string{"WAL", "DELETE"} {
		t.Run(journal, func(t *testing.T) {
			ctx := context.Background()
			path, cas := retentionDatabase1269(t, journal)
			if !outsideWriter(t, path) {
				t.Fatal("the second process cannot write even without a session")
			}
			files, e := local.OpenRetentionFiles(cas)
			if e != nil {
				t.Fatal(e)
			}
			defer files.Close()
			device, inode, e := local.RetentionPathIdentity(path, false)
			if e != nil {
				t.Fatal(e)
			}
			probe := &lockProbe{t: t, path: path, reached: map[string]bool{}}
			open := func() *RetentionSession {
				session, e := OpenRetentionSession(ctx, path)
				if e != nil {
					t.Fatal(e)
				}
				t.Cleanup(func() { session.Close() })
				probe.held("OpenRetentionSession")
				return session
			}
			session := open()
			probed := &probedFiles{RetentionFiles: files, probe: probe, failRemove: true}
			service := generation.RetentionService{
				Repository: probedSession{session, probe}, Files: probed, Policy: retentionTestPolicy(), Approver: &retentionFixtureApprover{},
				Identity: generation.RetentionIdentity{Database: path, Storage: cas, DatabaseDevice: device, DatabaseInode: inode, StorageDevice: files.Device, StorageInode: files.Inode},
			}
			m, e := service.Prepare(ctx, time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC))
			if e != nil {
				t.Fatal(e)
			}
			result, e := service.Apply(ctx, m, filepath.Join(filepath.Dir(path), "backup"))
			if e == nil || !result.DatabaseCommitted || result.FailedKey == "" {
				t.Fatalf("apply did not reach the file cleanup: %+v %v", result, e)
			}
			session.Close()

			session = open()
			service.Repository = probedSession{session, probe}
			probed.failRemove = false
			if result, e = service.Cleanup(ctx, m); e != nil || len(result.Deleted) != 1 {
				t.Fatalf("resumed cleanup: %+v %v", result, e)
			}
			session.Close()
			for _, step := range []string{"OpenRetentionSession", "Inventory", "PrepareBackup", "SaveManifest", "BackupAndVerify", "Backup", "VerifyBackup", "ReserveCleanup", "Remove"} {
				if !probe.reached[step] {
					t.Errorf("no write was attempted after %s", step)
				}
			}
			if !outsideWriter(t, path) {
				t.Fatal("the closed session still blocks other processes")
			}
		})
	}
}

// A database swapped under the same path must still be noticed when the check
// reads metadata only.
func TestRetentionSessionRejectsReplacedOrLinkedDatabase1269(t *testing.T) {
	for name, change := range map[string]func(path string) error{
		"replaced": func(path string) error {
			data, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			if e = os.WriteFile(path+".new", data, 0600); e != nil {
				return e
			}
			return os.Rename(path+".new", path)
		},
		"symlink": func(path string) error {
			if e := os.Rename(path, path+".moved"); e != nil {
				return e
			}
			return os.Symlink(path+".moved", path)
		},
		"hardlink":         func(path string) error { return os.Link(path, path+".alias") },
		"sidecar symlink":  func(path string) error { return os.Symlink(path, path+"-journal") },
		"sidecar hardlink": func(path string) error { return os.Link(path+"-shm", path+"-shm.alias") },
	} {
		t.Run(name, func(t *testing.T) {
			path, _ := retentionDatabase1269(t, "WAL")
			session, e := OpenRetentionSession(context.Background(), path)
			if e != nil {
				t.Fatal(e)
			}
			defer session.Close()
			if e = change(path); e != nil {
				t.Fatal(e)
			}
			directory := filepath.Join(filepath.Dir(path), "backup")
			if e = os.Mkdir(directory, 0700); e != nil {
				t.Fatal(e)
			}
			if _, e = session.BackupAndVerify(context.Background(), directory); e == nil {
				t.Fatal("backup accepted an unsafe database path")
			}
			if entries, e := os.ReadDir(directory); e != nil || len(entries) != 0 {
				t.Fatalf("backup copied an unsafe database: %v %v", entries, e)
			}
		})
	}
}
