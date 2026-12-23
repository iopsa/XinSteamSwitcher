package platform

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeZipFixture(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteBackupArchiveMissingSourceErrorsAndLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "Backup_Steam_x.zip")
	mappings := []backupMapping{{sourcePath: filepath.Join(dir, "config"), archiveRel: "config"}}
	if _, _, err := writeBackupArchive(archive, mappings, nil, nil, true); err == nil {
		t.Fatal("missing backup source reported success")
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Fatalf("archive left behind: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("temp archive left behind: %v", entries)
	}
}

func TestWriteBackupArchiveEmptySourceErrors(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "config")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "notes.log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "Backup_Steam_x.zip")
	mappings := []backupMapping{{sourcePath: src, archiveRel: "config"}}
	if _, _, err := writeBackupArchive(archive, mappings, []string{".vdf"}, nil, false); !errors.Is(err, ErrBackupEmpty) {
		t.Fatalf("err = %v, want ErrBackupEmpty", err)
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Fatalf("empty archive left behind: %v", err)
	}
}

func TestLatestBackupZipSkipsEmptyAndInvalidArchives(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "Backup_Steam_2001-01-01_00-00-00.zip")
	writeZipFixture(t, good, map[string]string{"config/loginusers.vdf": "x"})
	empty := filepath.Join(dir, "Backup_Steam_2002-01-01_00-00-00.zip")
	writeZipFixture(t, empty, nil)
	invalid := filepath.Join(dir, "Backup_Steam_2003-01-01_00-00-00.zip")
	if err := os.WriteFile(invalid, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-3 * time.Hour)
	for i, path := range []string{good, empty, invalid} {
		mt := base.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	got, err := latestBackupZip(dir, "Steam")
	if err != nil {
		t.Fatal(err)
	}
	if got != good {
		t.Fatalf("latest = %q, want the last non-empty archive %q", got, good)
	}
}

func TestRestoreExtractedBackupPrunesStaleInScopeFilesOnly(t *testing.T) {
	root := t.TempDir()
	extracted := filepath.Join(root, "extracted", "userdata")
	target := filepath.Join(root, "steam", "userdata")
	for path, body := range map[string]string{
		filepath.Join(extracted, "111", "config.vdf"): "from backup",
		filepath.Join(target, "111", "config.vdf"):    "current",
		filepath.Join(target, "222", "config.vdf"):    "stale account",
		filepath.Join(target, "222", "notes.log"):     "out of backup scope",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "userdata"}}
	if err := restoreExtractedBackup(filepath.Join(root, "extracted"), mappings, []string{".vdf"}, nil, false, nil); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(filepath.Join(target, "111", "config.vdf")); string(body) != "from backup" {
		t.Fatalf("restored file = %q", body)
	}
	if _, err := os.Stat(filepath.Join(target, "222", "config.vdf")); !os.IsNotExist(err) {
		t.Fatal("stale in-scope account file survived the restore")
	}
	if _, err := os.Stat(filepath.Join(target, "222", "notes.log")); err != nil {
		t.Fatal("out-of-scope file was deleted by the restore")
	}
}

func TestRestoreExtractedBackupEmptyErrors(t *testing.T) {
	root := t.TempDir()
	mappings := []backupMapping{{sourcePath: filepath.Join(root, "userdata"), archiveRel: "userdata"}}
	if err := restoreExtractedBackup(root, mappings, nil, nil, false, nil); !errors.Is(err, ErrBackupEmpty) {
		t.Fatalf("err = %v, want ErrBackupEmpty", err)
	}
}

func TestRollbackRestoreUndoesPartialRestore(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "steam", "config")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "loginusers.vdf"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "config"}}
	safety := filepath.Join(root, "SafetyBackup_Steam_x.zip")
	if _, _, err := writeSafetyBackupArchive(safety, mappings); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "loginusers.vdf"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "created.vdf"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rollbackRestore(safety, root, mappings); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(filepath.Join(target, "loginusers.vdf")); string(body) != "before" {
		t.Fatalf("after rollback loginusers = %q, want pre-restore content", body)
	}
	if _, err := os.Stat(filepath.Join(target, "created.vdf")); !os.IsNotExist(err) {
		t.Fatal("file created by the failed restore survived rollback")
	}
}

func TestBackupRestoreLockRefusesConcurrentOperation(t *testing.T) {
	svc := &PlatformService{}
	unlock, err := svc.tryBackupLock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.tryBackupLock(); !errors.Is(err, ErrBackupRestoreBusy) {
		t.Fatalf("second lock err = %v, want ErrBackupRestoreBusy", err)
	}
	unlock()
	unlock2, err := svc.tryBackupLock()
	if err != nil {
		t.Fatal(err)
	}
	unlock2()
}

func TestRequireSteamStoppedForRestore(t *testing.T) {
	orig := steamRunningForRestore
	t.Cleanup(func() { steamRunningForRestore = orig })
	steamRunningForRestore = func([]string) (bool, error) { return true, nil }
	if err := requireSteamStoppedForRestore(Descriptor{}); !errors.Is(err, ErrSteamRunningForRestore) {
		t.Fatalf("err = %v, want ErrSteamRunningForRestore", err)
	}
	steamRunningForRestore = func([]string) (bool, error) { return false, errors.New("no process table") }
	if err := requireSteamStoppedForRestore(Descriptor{}); err == nil {
		t.Fatal("unknown Steam state allowed a restore")
	}
	steamRunningForRestore = func([]string) (bool, error) { return false, nil }
	if err := requireSteamStoppedForRestore(Descriptor{}); err != nil {
		t.Fatal(err)
	}
}
