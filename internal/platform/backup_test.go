package platform

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestShouldIncludeBackupFile_IncludeOverridesIgnore(t *testing.T) {
	include := normalizeExtensionSet([]string{".cfg", "json"})
	ignore := normalizeExtensionSet([]string{".cfg", ".log"})

	if !shouldIncludeBackupFile("a.cfg", include, ignore, false) {
		t.Fatal("expected .cfg to be included by include list")
	}
	if shouldIncludeBackupFile("a.log", include, ignore, false) {
		t.Fatal("expected .log to be excluded when not included")
	}
	if shouldIncludeBackupFile("a.txt", include, ignore, false) {
		t.Fatal("expected .txt to be excluded when include list is set")
	}
}

func TestShouldIncludeBackupFile_IgnoreOnly(t *testing.T) {
	ignore := normalizeExtensionSet([]string{".log"})
	if shouldIncludeBackupFile("keep.txt", nil, ignore, false) == false {
		t.Fatal("expected non-ignored extension to be kept")
	}
	if shouldIncludeBackupFile("skip.log", nil, ignore, false) {
		t.Fatal("expected ignored extension to be skipped")
	}
}

func TestSanitizeBackupRelativePathRejectsUnsafe(t *testing.T) {
	if _, err := sanitizeBackupRelativePath(`..\escape`, `C:\source`); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	if _, err := sanitizeBackupRelativePath(`C:\abs\path`, `C:\source`); err == nil {
		t.Fatal("expected absolute path to be rejected")
	}
}

func TestSafeJoinZipPathRejectsTraversal(t *testing.T) {
	base := t.TempDir()
	if _, err := safeJoinZipPath(base, `..\..\evil.txt`); err == nil {
		t.Fatal("expected traversal zip entry to be rejected")
	}
	if _, err := safeJoinZipPath(base, `C:\abs\path.txt`); err == nil {
		t.Fatal("expected absolute zip entry to be rejected")
	}
}

func TestLatestBackupZipSelectsNewest(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "Backup_EpicGames_2000-01-01_00-00-00.zip")
	newPath := filepath.Join(dir, "Backup_EpicGames_2001-01-01_00-00-00.zip")
	if err := os.WriteFile(oldPath, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-1 * time.Hour)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newPath, newTime, newTime); err != nil {
		t.Fatal(err)
	}

	got, err := latestBackupZip(dir, "EpicGames")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got) != filepath.Clean(newPath) {
		t.Fatalf("expected newest backup, got %q", got)
	}
}

func TestLatestBackupZipIgnoresSafetyBackups(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "Backup_Steam_2001-01-01_00-00-00.zip")
	safety := filepath.Join(dir, "SafetyBackup_Steam_2002-01-01_00-00-00_1.zip")
	for _, path := range []string{archive, safety} {
		if err := os.WriteFile(path, []byte("zip"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	newer := time.Now()
	if err := os.Chtimes(safety, newer, newer); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(archive, newer.Add(-time.Hour), newer.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := latestBackupZip(dir, "Steam")
	if err != nil {
		t.Fatal(err)
	}
	if got != archive {
		t.Fatalf("latest = %q, want the restore archive %q, not the safety backup", got, archive)
	}
}

func TestWriteBackupArchiveRemovesPartialArchiveOnFailure(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "loginusers.vdf")
	if err := os.WriteFile(source, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "Backup_Steam_partial.zip")
	mappings := []backupMapping{{sourcePath: source, archiveRel: "../evil"}}
	if _, _, err := writeBackupArchive(archive, mappings, nil, nil, true); err == nil {
		t.Fatal("expected unsafe archive entry to fail")
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Fatalf("partial archive left behind (stat err = %v); it would become the latest restore candidate", err)
	}
}

func TestValidateDeleteTargetPathRejectsRoot(t *testing.T) {
	for _, path := range []string{"", "  ", ".", string(filepath.Separator)} {
		if err := ValidateDeleteTargetPath(path); err == nil {
			t.Fatalf("ValidateDeleteTargetPath(%q) = nil, want error", path)
		}
	}
	if err := ValidateDeleteTargetPath(filepath.Join(t.TempDir(), "cache")); err != nil {
		t.Fatalf("ValidateDeleteTargetPath(child) = %v, want nil", err)
	}
}
