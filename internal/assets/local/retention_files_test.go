package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"golang.org/x/sys/unix"
)

func retentionFixture(t *testing.T) (*RetentionFiles, generation.RetentionFile, string) {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "cas")
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	data := []byte("retention-fixture-bytes")
	h := sha256.Sum256(data)
	digest := hex.EncodeToString(h[:])
	key := "blobs/" + digest[:2] + "/" + digest + ".bin"
	if e = os.MkdirAll(filepath.Dir(filepath.Join(root, key)), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, key), data, 0600); e != nil {
		t.Fatal(e)
	}
	files, e := OpenRetentionFiles(root)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { files.Close() })
	info, e := files.Inspect(context.Background(), generation.RetentionFile{Key: key, Size: int64(len(data)), SHA256: digest})
	if e != nil {
		t.Fatal(e)
	}
	return files, info, base
}
func TestRetentionIndependentBackupAndLimitedUnlink(t *testing.T) {
	files, file, base := retentionFixture(t)
	ctx := context.Background()
	backup := filepath.Join(base, "backup")
	if e := CreateRetentionDirectory(backup, files.Path); e != nil {
		t.Fatal(e)
	}
	if e := files.Backup(ctx, []generation.RetentionFile{file}, backup); e != nil {
		t.Fatal(e)
	}
	if e := files.Remove(ctx, file); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(files.Path, file.Key)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(backup, file.Key))
	if e != nil || string(b) != "retention-fixture-bytes" {
		t.Fatalf("backup not independently restorable: %s %v", b, e)
	}
	if e = files.Remove(ctx, file); !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("second deletion must report absent: %v", e)
	}
	if _, e = os.Stat(filepath.Dir(filepath.Join(files.Path, file.Key))); e != nil {
		t.Fatal("cleanup removed directory", e)
	}
}
func TestRetentionRefusesPathAliasesAndModifiedFiles(t *testing.T) {
	files, file, base := retentionFixture(t)
	ctx := context.Background()
	if _, e := OpenRetentionFiles(files.Path); !errors.Is(e, ErrStorageInUse) {
		t.Fatalf("missing exclusive CAS lease: %v", e)
	}
	path := filepath.Join(files.Path, file.Key)
	hard := filepath.Join(base, "hardlink")
	if e := os.Link(path, hard); e != nil {
		t.Fatal(e)
	}
	if _, e := files.Inspect(ctx, file); e == nil {
		t.Fatal("hardlinked CAS accepted")
	}
	os.Remove(hard)
	original := path + ".original"
	if e := os.Rename(path, original); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(original, path); e != nil {
		t.Fatal(e)
	}
	if e := files.Remove(ctx, file); e == nil {
		t.Fatal("symlink accepted")
	}
	os.Remove(path)
	os.Rename(original, path)
	alias := filepath.Join(base, "alias")
	if e := os.Symlink(files.Path, alias); e != nil {
		t.Fatal(e)
	}
	if _, e := OpenRetentionFiles(alias); e == nil {
		t.Fatal("root symlink accepted")
	}
	subalias := filepath.Join(base, "parentalias")
	if e := os.Symlink(base, subalias); e != nil {
		t.Fatal(e)
	}
	if _, _, e := RetentionPathIdentity(filepath.Join(subalias, "cas"), true); e == nil {
		t.Fatal("ancestor symlink accepted")
	}
	if e := os.WriteFile(path, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := files.Remove(ctx, file); e == nil {
		t.Fatal("modified CAS accepted")
	}
	for _, bad := range []string{"../outside", "/absolute", "blobs/../escape"} {
		v := file
		v.Key = bad
		if _, e := files.Inspect(ctx, v); e == nil {
			t.Fatalf("unsafe key %q accepted", bad)
		}
	}
	if e := CreateRetentionDirectory(filepath.Join(files.Path, "backup"), files.Path); e == nil {
		t.Fatal("backup inside source accepted")
	}
	fifo := filepath.Join(base, "fifo")
	if e := unix.Mkfifo(fifo, 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e := RetentionPathIdentity(fifo, false); e == nil {
		t.Fatal("FIFO accepted")
	}
}
func TestRetentionArtifactsAreExclusiveAndCanonicalInputBound(t *testing.T) {
	_, _, base := retentionFixture(t)
	path := filepath.Join(base, "manifest.json")
	if e := WriteRetentionArtifact(path, []byte("{}")); e != nil {
		t.Fatal(e)
	}
	if e := WriteRetentionArtifact(path, []byte("changed")); e == nil {
		t.Fatal("manifest overwritten")
	}
	b, e := ReadRetentionArtifact(path)
	if e != nil || string(b) != "{}" {
		t.Fatal(string(b), e)
	}
}

// verifyBackupFixture 备份一个 CAS 文件并写出可被 VerifyBackup 复核的清单与数据库副本，
// 返回 manifest、数据库摘要与备份目录。清单里的设备号/inode 是备份时刻源文件的身份。
func verifyBackupFixture(t *testing.T) (*RetentionFiles, generation.RetentionManifest, string, string, string) {
	t.Helper()
	files, file, base := retentionFixture(t)
	ctx := context.Background()
	dbBytes := []byte("sqlite-fixture")
	dbSum := sha256.Sum256(dbBytes)
	livePath := filepath.Join(base, "live.sqlite")
	if e := os.WriteFile(livePath, dbBytes, 0600); e != nil {
		t.Fatal(e)
	}
	dbDev, dbIno, e := RetentionPathIdentity(livePath, false)
	if e != nil {
		t.Fatal(e)
	}
	backup := filepath.Join(base, "backup")
	if e = CreateRetentionDirectory(backup, files.Path, livePath); e != nil {
		t.Fatal(e)
	}
	if e = files.Backup(ctx, []generation.RetentionFile{file}, backup); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(backup, "database.sqlite"), dbBytes, 0600); e != nil {
		t.Fatal(e)
	}
	m := generation.RetentionManifest{Version: generation.RetentionManifestVersion, Database: livePath, Storage: files.Path, DatabaseDevice: dbDev, DatabaseInode: dbIno, StorageDevice: files.Device, StorageInode: files.Inode, Tasks: []string{}, Inputs: []string{}, Files: []generation.RetentionFile{file}, BackupFiles: []generation.RetentionFile{file}, Retained: []generation.RetentionDecision{}}
	if e = files.SaveManifest(ctx, backup, m); e != nil {
		t.Fatal(e)
	}
	return files, m, hex.EncodeToString(dbSum[:]), backup, base
}

// #1163：源文件已删除后，其 inode 可能被后来的文件复用，备份恰好落在清单记录的
// 设备号加 inode 上；保护对象是“备份不与源共享存储”，源已不在就没有共享可言，必须放行。
func TestVerifyBackupAcceptsReusedSourceInodeAfterSourceDeleted1163(t *testing.T) {
	files, m, dbHash, backup, _ := verifyBackupFixture(t)
	ctx := context.Background()
	if e := files.VerifyBackup(ctx, backup, m, dbHash); e != nil {
		t.Fatalf("backup beside live source rejected: %v", e)
	}
	if e := files.Remove(ctx, m.Files[0]); e != nil {
		t.Fatal(e)
	}
	// 模拟 Linux 上 inode 号复用：清单里记录的源身份恰与备份文件现在的身份相同。
	// 备份目录的清单只能独占写一次，所以用新目录承载同一份备份字节与“复用身份”的清单。
	reused := m
	reused.BackupFiles = []generation.RetentionFile{m.Files[0]}
	reusedDir := filepath.Join(filepath.Dir(backup), "backup-reused")
	if e := CreateRetentionDirectory(reusedDir, files.Path, m.Database); e != nil {
		t.Fatal(e)
	}
	copyTree(t, backup, reusedDir, "database.sqlite", m.Files[0].Key)
	rd, ri, e := RetentionPathIdentity(filepath.Join(reusedDir, m.Files[0].Key), false)
	if e != nil {
		t.Fatal(e)
	}
	reused.BackupFiles[0].Device, reused.BackupFiles[0].Inode = rd, ri
	if e = files.SaveManifest(ctx, reusedDir, reused); e != nil {
		t.Fatal(e)
	}
	if e = files.VerifyBackup(ctx, reusedDir, reused, dbHash); e != nil {
		t.Fatalf("legitimate backup rejected after source inode reuse: %v", e)
	}
}

// 源仍存在时保持与清单记录身份的比较：清单记录的源设备号加 inode 与备份相同就拒绝。
// 真正共享 inode 的备份会因 Nlink!=1 先被拒，这里只能让清单记录的身份等于备份身份来覆盖该分支。
func TestVerifyBackupRejectsSharedIdentityWhileSourceExists1163(t *testing.T) {
	files, m, dbHash, backup, _ := verifyBackupFixture(t)
	same := m
	same.BackupFiles = []generation.RetentionFile{m.Files[0]}
	dir := filepath.Join(filepath.Dir(backup), "backup-same")
	if e := CreateRetentionDirectory(dir, files.Path, m.Database); e != nil {
		t.Fatal(e)
	}
	copyTree(t, backup, dir, "database.sqlite", m.Files[0].Key)
	nd, ni, e := RetentionPathIdentity(filepath.Join(dir, m.Files[0].Key), false)
	if e != nil {
		t.Fatal(e)
	}
	same.BackupFiles[0].Device, same.BackupFiles[0].Inode = nd, ni
	if e = files.SaveManifest(context.Background(), dir, same); e != nil {
		t.Fatal(e)
	}
	if e = files.VerifyBackup(context.Background(), dir, same, dbHash); e == nil {
		t.Fatal("backup sharing the live source identity accepted")
	}
}

// 硬链接：备份文件另有一个链接（无论源是否仍在）都表示与别处共享存储，必须拒绝。
func TestVerifyBackupRejectsHardlinkedBackup1163(t *testing.T) {
	for _, sourceDeleted := range []bool{false, true} {
		files, m, dbHash, backup, base := verifyBackupFixture(t)
		ctx := context.Background()
		if sourceDeleted {
			if e := files.Remove(ctx, m.Files[0]); e != nil {
				t.Fatal(e)
			}
		}
		if e := os.Link(filepath.Join(backup, m.Files[0].Key), filepath.Join(base, "alias-link")); e != nil {
			t.Fatal(e)
		}
		if e := files.VerifyBackup(ctx, backup, m, dbHash); e == nil {
			t.Fatalf("hardlinked backup accepted (sourceDeleted=%v)", sourceDeleted)
		}
	}
}

// sourceExists 只把明确的“源不存在”当作已删除：根目录不见了或路径分量被换成符号链接都必须报错。
func TestSourceExistsFailsClosedOnRootOrPathErrors1163(t *testing.T) {
	files, file, base := retentionFixture(t)
	ctx := context.Background()
	if ok, e := files.sourceExists(file.Key); e != nil || !ok {
		t.Fatalf("live source: exists=%v err=%v", ok, e)
	}
	if e := files.Remove(ctx, file); e != nil {
		t.Fatal(e)
	}
	if ok, e := files.sourceExists(file.Key); e != nil || ok {
		t.Fatalf("deleted source: exists=%v err=%v", ok, e)
	}
	shard := filepath.Dir(filepath.Join(files.Path, file.Key))
	if e := os.Rename(shard, shard+".moved"); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(shard+".moved", shard); e != nil {
		t.Fatal(e)
	}
	if ok, e := files.sourceExists(file.Key); e == nil {
		t.Fatalf("symlinked shard directory treated as answer: exists=%v", ok)
	}
	if e := os.Rename(files.Path, filepath.Join(base, "cas-moved")); e != nil {
		t.Fatal(e)
	}
	if ok, e := files.sourceExists(file.Key); e == nil {
		t.Fatalf("missing root treated as deleted source: exists=%v", ok)
	}
}

const backupDatabaseIdentityError = "backup database identity or hash changed"

// databaseBackupVariant 用新目录承载同一份备份字节，清单由 change 改写后写入。
// 备份目录的清单只能独占写一次，所以每个变体各用一个目录。
func databaseBackupVariant(t *testing.T, files *RetentionFiles, m generation.RetentionManifest, backup, name string, change func(dir string, m *generation.RetentionManifest)) (generation.RetentionManifest, string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(backup), name)
	if e := CreateRetentionDirectory(dir, files.Path, m.Database); e != nil {
		t.Fatal(e)
	}
	copyTree(t, backup, dir, "database.sqlite", m.BackupFiles[0].Key)
	change(dir, &m)
	if e := files.SaveManifest(context.Background(), dir, m); e != nil {
		t.Fatal(e)
	}
	return m, dir
}

// #1185：在线库被替换后，清单记录的旧 inode 可能被拷回的备份复用；备份与当前在线库
// 不是同一文件就没有共享存储，必须放行。
func TestVerifyBackupAcceptsReusedDatabaseInodeAfterReplacement1185(t *testing.T) {
	files, m, dbHash, backup, base := verifyBackupFixture(t)
	reused, dir := databaseBackupVariant(t, files, m, backup, "backup-db-reused", func(dir string, m *generation.RetentionManifest) {
		d, i, e := RetentionPathIdentity(filepath.Join(dir, "database.sqlite"), false)
		if e != nil {
			t.Fatal(e)
		}
		m.DatabaseDevice, m.DatabaseInode = d, i
	})
	replacement := filepath.Join(base, "replacement.sqlite")
	if e := os.WriteFile(replacement, []byte("replaced-live-database"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(replacement, m.Database); e != nil {
		t.Fatal(e)
	}
	if e := files.VerifyBackup(context.Background(), dir, reused, dbHash); e != nil {
		t.Fatalf("legitimate database backup rejected after live inode reuse: %v", e)
	}
}

// 备份就是当前在线库本身时必须拒绝，即使清单记录的是另一个（旧）身份。
// 备份目录用未规范化的写法传入，绕过前面的路径重叠检查，只剩身份比较能拦住它。
func TestVerifyBackupRejectsBackupThatIsTheLiveDatabase1185(t *testing.T) {
	files, m, dbHash, backup, _ := verifyBackupFixture(t)
	same, dir := databaseBackupVariant(t, files, m, backup, "backup-db-live", func(dir string, m *generation.RetentionManifest) {
		m.Database = filepath.Join(dir, "database.sqlite")
	})
	unclean := filepath.Dir(dir) + "/./" + filepath.Base(dir)
	e := files.VerifyBackup(context.Background(), unclean, same, dbHash)
	if e == nil || e.Error() != backupDatabaseIdentityError {
		t.Fatalf("live database accepted as its own backup or rejected for another reason: %v", e)
	}
}

// 硬链接：数据库备份与在线库或任何别的路径共享存储都必须拒绝。
func TestVerifyBackupRejectsHardlinkedDatabaseBackup1185(t *testing.T) {
	for _, shared := range []string{"live database", "other path"} {
		files, m, dbHash, backup, base := verifyBackupFixture(t)
		path := filepath.Join(backup, "database.sqlite")
		from, to := path, filepath.Join(base, "alias-link")
		if shared == "live database" {
			if e := os.Remove(path); e != nil {
				t.Fatal(e)
			}
			from, to = m.Database, path
		}
		if e := os.Link(from, to); e != nil {
			t.Fatal(e)
		}
		if e := files.VerifyBackup(context.Background(), backup, m, dbHash); e == nil {
			t.Fatalf("database backup hardlinked to %s accepted", shared)
		}
	}
}

// 读不到当前在线库身份时不能当作“不共享”：缺失、符号链接与非普通文件都必须报错。
func TestVerifyBackupFailsClosedWithoutLiveDatabaseIdentity1185(t *testing.T) {
	for name, replace := range map[string]func(path string) error{
		"missing":   func(string) error { return nil },
		"symlink":   func(path string) error { return os.Symlink(path+".moved", path) },
		"directory": func(path string) error { return os.Mkdir(path, 0700) },
	} {
		files, m, dbHash, backup, _ := verifyBackupFixture(t)
		if e := os.Rename(m.Database, m.Database+".moved"); e != nil {
			t.Fatal(e)
		}
		if e := replace(m.Database); e != nil {
			t.Fatal(e)
		}
		if e := files.VerifyBackup(context.Background(), backup, m, dbHash); e == nil {
			t.Fatalf("backup accepted while the live database is %s", name)
		}
	}
}

func copyTree(t *testing.T, from, to string, names ...string) {
	t.Helper()
	for _, name := range names {
		b, e := os.ReadFile(filepath.Join(from, name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.MkdirAll(filepath.Dir(filepath.Join(to, name)), 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(to, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
}

// #1269: the database and its sidecars are checked by metadata alone, and that
// must refuse everything the earlier open-and-inspect check refused.
func TestRetentionFileChecksWithoutOpening1269(t *testing.T) {
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	file := func(name string) string {
		path := filepath.Join(base, name)
		if e := os.WriteFile(path, []byte("x"), 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	regular := file("regular")
	device, inode, e := RetentionPathIdentity(regular, false)
	must(e)
	var st unix.Stat_t
	must(unix.Lstat(regular, &st))
	if device != uint64(st.Dev) || inode != st.Ino {
		t.Fatalf("identity %d:%d, want %d:%d", device, inode, st.Dev, st.Ino)
	}

	must(os.Symlink(regular, filepath.Join(base, "symlink")))
	must(os.Link(file("linked"), filepath.Join(base, "alias")))
	must(os.Mkdir(filepath.Join(base, "directory"), 0700))
	must(unix.Mkfifo(filepath.Join(base, "fifo"), 0600))
	must(os.Symlink(base, filepath.Join(base, "parent")))
	refused := []string{"symlink", "linked", "alias", "directory", "fifo", "parent/regular", "regular/child"}
	if os.Geteuid() != 0 {
		must(os.Chmod(file("unreadable"), 0))
		refused = append(refused, "unreadable")
	}
	for _, name := range refused {
		if _, _, e := RetentionPathIdentity(filepath.Join(base, name), false); e == nil {
			t.Errorf("%s accepted", name)
		} else if errors.Is(e, os.ErrNotExist) {
			t.Errorf("%s reported as absent, which callers skip: %v", name, e)
		}
	}
	for _, path := range []string{"regular", base + "/./regular", "/"} {
		if _, _, e := RetentionPathIdentity(path, false); e == nil {
			t.Errorf("path %q accepted", path)
		}
	}
	if _, _, e := RetentionPathIdentity(filepath.Join(base, "absent"), false); !errors.Is(e, os.ErrNotExist) {
		t.Errorf("absent file: %v", e)
	}
}
