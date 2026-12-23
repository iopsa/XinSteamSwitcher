package platform

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"XinSteamSwitcher/internal/settingsfile"
)

// High: a source that cannot be read is skipped entirely - no partial
// entry under a valid-looking header lands in the archive.
func TestBackupUnreadableEntryNotInZip(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "config")
	writeFile(t, filepath.Join(src, "good.vdf"), "good")
	// A FIFO source cannot be opened as a regular file; it must be
	// skipped without an entry (and without blocking).
	bad := filepath.Join(src, "bad.vdf")
	if err := makeFIFOForTest(bad); err != nil {
		t.Skipf("fifo unavailable: %v", err)
	}
	archive := filepath.Join(root, "Backup_Steam_x.zip")
	files, _, skipped, err := writeBackupArchiveReport(archive,
		[]backupMapping{{sourcePath: src, archiveRel: "config"}}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if files != 1 || len(skipped) != 1 {
		t.Fatalf("files=%d skipped=%v, want 1 file 1 skipped", files, skipped)
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.Contains(f.Name, "bad.vdf") {
			t.Fatalf("partial/unreadable entry %q present in archive", f.Name)
		}
	}
}

// High: rollback must not prune a file the safety snapshot missed.
func TestRollbackPreservesUnsnapshotted(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "config")
	writeFile(t, filepath.Join(target, "kept.vdf"), "current")
	writeFile(t, filepath.Join(target, "stale.vdf"), "stale")
	// Safety archive holding only kept.vdf (older contents).
	safetySrc := filepath.Join(root, "safety-src")
	writeFile(t, filepath.Join(safetySrc, "kept.vdf"), "before")
	safety := filepath.Join(root, "SafetyBackup_Steam_x.zip")
	if _, _, err := writeSafetyBackupArchive(safety,
		[]backupMapping{{sourcePath: safetySrc, archiveRel: "config"}}); err != nil {
		t.Fatal(err)
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "config"}}
	preserve := []string{filepath.Join(target, "stale.vdf")}
	if err := rollbackRestorePreserving(safety, root, mappings, preserve); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(target, "stale.vdf")); err != nil || string(body) != "stale" {
		t.Fatalf("unsnapshotted file pruned by rollback: %q err=%v", body, err)
	}
	if body, _ := os.ReadFile(filepath.Join(target, "kept.vdf")); string(body) != "before" {
		t.Fatalf("snapshotted file not rolled back: %q", body)
	}
}

// Medium: same-second backups order by the nano suffix, and a corrupt
// newest archive falls back to the older intact one.
func TestLatestBackupSameSecondAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	makeZip := func(name, body string) string {
		path := filepath.Join(dir, name)
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: "config/a.vdf", Method: zip.Store})
		_, _ = w.Write([]byte(body))
		_ = zw.Close()
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	older := makeZip("Backup_Steam_2026-01-01_00-00-00_1000000000.zip", "older")
	newer := makeZip("Backup_Steam_2026-01-01_00-00-00_2000000000.zip", "newer")
	got, err := latestBackupZip(dir, "Steam")
	if err != nil || got != newer {
		t.Fatalf("latest = %q err=%v, want same-second newer %q", got, err, newer)
	}
	// Corrupt the newest archive's entry body (CRC mismatch).
	data, _ := os.ReadFile(newer)
	idx := bytes.Index(data, []byte("newer"))
	if idx < 0 {
		t.Fatal("stored body not found")
	}
	data[idx] ^= 0xFF
	if err := os.WriteFile(newer, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = latestBackupZip(dir, "Steam")
	if err != nil || got != older {
		t.Fatalf("latest with corrupt newest = %q err=%v, want older intact %q", got, err, older)
	}
}

func manifestEntryFor(t *testing.T, rel, body string, copied time.Time) userDataMoveManifestEntry {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	return userDataMoveManifestEntry{
		Rel: rel, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]),
		CopiedUnixNano: copied.UnixNano(),
	}
}

// High: resume verifies destination contents - a same-size corrupted
// target is re-copied, not resumed as done.
func TestMoveResumeRecopiesCorruptTarget(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "from"), filepath.Join(root, "to")
	writeFile(t, filepath.Join(src, "vault.bin"), "original-data")
	writeFile(t, filepath.Join(dst, "vault.bin"), "corrupted-dat") // same size
	entry := manifestEntryFor(t, "vault.bin", "original-data", time.Now())
	err := copyUserDataTreeOpts(src, dst, userDataCopyOptions{
		overwrite: true, resume: true,
		manifest: map[string]userDataMoveManifestEntry{"vault.bin": entry},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(dst, "vault.bin"))
	if string(body) != "original-data" {
		t.Fatalf("corrupt resume target kept: %q", body)
	}
}

// High: finalize re-copies a corrupted destination (copy-time mtime,
// hash mismatch) and refuses a symlinked destination, keeping the old
// folder in the symlink case.
func TestFinalizeCorruptAndSymlinkTarget(t *testing.T) {
	setTestAppData(t)
	root := t.TempDir()
	exeDir := filepath.Join(root, "bin")
	from := filepath.Join(root, "old", UserDataDirName)
	to := filepath.Join(root, "new", UserDataDirName)
	writeFile(t, filepath.Join(from, settingsfile.FileName), `{}`)
	writeFile(t, filepath.Join(from, "vault.bin"), "original-data")
	writeFile(t, filepath.Join(to, settingsfile.FileName), `{}`)
	writeFile(t, filepath.Join(to, "vault.bin"), "corrupted-dat")
	copied := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(to, "vault.bin"), copied, copied); err != nil {
		t.Fatal(err)
	}
	entry := manifestEntryFor(t, "vault.bin", "original-data", copied)
	if err := writeUserDataMovePendingFull(exeDir, userDataMovePending{
		From: from, To: to, Version: 2, Committed: true,
		Manifest: []userDataMoveManifestEntry{entry},
	}); err != nil {
		t.Fatal(err)
	}
	FinalizeUserDataMove(exeDir, from, to)
	body, _ := os.ReadFile(filepath.Join(to, "vault.bin"))
	if string(body) != "original-data" {
		t.Fatalf("corrupt finalize target not re-copied: %q", body)
	}

	// Symlink target: finalize must keep the old folder.
	from2 := filepath.Join(root, "old2", UserDataDirName)
	to2 := filepath.Join(root, "new2", UserDataDirName)
	writeFile(t, filepath.Join(from2, settingsfile.FileName), `{}`)
	writeFile(t, filepath.Join(from2, "vault.bin"), "original-data")
	writeFile(t, filepath.Join(to2, settingsfile.FileName), `{}`)
	outside := filepath.Join(root, "outside.bin")
	writeFile(t, outside, "outside")
	if err := os.Symlink(outside, filepath.Join(to2, "vault.bin")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := writeUserDataMovePendingFull(exeDir, userDataMovePending{
		From: from2, To: to2, Version: 2, Committed: true,
		Manifest: []userDataMoveManifestEntry{entry},
	}); err != nil {
		t.Fatal(err)
	}
	FinalizeUserDataMove(exeDir, from2, to2)
	// Removal of the old folder is async; give a wrong implementation
	// a moment, then require the old copy to still exist.
	time.Sleep(600 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(from2, "vault.bin")); err != nil {
		t.Fatalf("old folder deleted despite symlinked destination: %v", err)
	}
	if body, _ := os.ReadFile(outside); string(body) != "outside" {
		t.Fatalf("symlink target overwritten: %q", body)
	}
}

// Medium: finalize CLI flags cannot aim the merge at an arbitrary
// folder with no pending move naming it.
func TestFinalizeRejectsArbitraryDestination(t *testing.T) {
	setTestAppData(t)
	root := t.TempDir()
	exeDir := filepath.Join(root, "bin")
	from := filepath.Join(root, "old", UserDataDirName)
	documents := filepath.Join(root, "Documents")
	writeFile(t, filepath.Join(from, settingsfile.FileName), `{}`)
	writeFile(t, filepath.Join(from, "vault.bin"), "data")
	if err := os.MkdirAll(documents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validateFinalizeDestination(exeDir, documents, false); err == nil {
		t.Fatal("arbitrary destination accepted")
	}
	RunUserDataMoveCleanup(exeDir, from, documents)
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(from, "vault.bin")); err != nil {
		t.Fatalf("old folder deleted after arbitrary-destination finalize: %v", err)
	}
	if _, err := os.Stat(filepath.Join(documents, "vault.bin")); !os.IsNotExist(err) {
		t.Fatal("merge copied into arbitrary destination")
	}
}

// Medium: a legacy vault is rescued even when the new folder already
// has settings; afterwards the marker seals the migration.
func TestLegacyVaultRescuedDespiteNewSettings(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "legacy")
	dst := filepath.Join(root, "new")
	id := "123e4567-e89b-12d3-a456-426614174000"
	writeFile(t, filepath.Join(src, "SteamGuard", "active"), id)
	writeFile(t, filepath.Join(src, "SteamGuard", "generation-"+id, "header.json"), "{}")
	writeFile(t, filepath.Join(src, "SteamGuard", "generation-"+id, "keyring.bin"), "key")
	if err := os.MkdirAll(filepath.Join(src, "SteamGuard", "generation-"+id, "records"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dst, settingsfile.FileName), `{}`)
	if err := migrateLegacyUserDataDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if !usableVaultDirLite(filepath.Join(dst, "SteamGuard")) {
		t.Fatal("stranded legacy vault not rescued")
	}
	// Sealed: deleting the rescued vault does not resurrect it.
	if err := os.RemoveAll(filepath.Join(dst, "SteamGuard")); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyUserDataDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "SteamGuard")); !os.IsNotExist(err) {
		t.Fatal("sealed migration resurrected deleted vault")
	}
}

// Medium: a marker folder that is a link (junction squat) is never
// honoured or deleted through.
func TestInstallerMarkerLinkNotHonoured(t *testing.T) {
	setTestAppData(t)
	userDataDir, err := DefaultUserDataDir()
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(t.TempDir(), "real")
	writeFile(t, filepath.Join(real, "OfflineMode.yes"), "20260101000000")
	if err := os.MkdirAll(filepath.Dir(userDataDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, userDataDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	s := defaultSettings()
	changed, err := applyOfflineInstallerPreference(&s, false)
	if err != nil || s.OfflineMode {
		t.Fatalf("marker through link honoured: changed=%v offline=%v err=%v", changed, s.OfflineMode, err)
	}
	clearOfflineInstallerPreference()
	if _, err := os.Stat(filepath.Join(real, "OfflineMode.yes")); err != nil {
		t.Fatalf("marker deleted through link: %v", err)
	}
}

// Medium: InitDataPaths hardens only recognisably-our folders, and an
// unusable resolved folder falls back instead of bricking startup.
func TestShouldHardenAndEnsureFallback(t *testing.T) {
	setTestAppData(t)
	root := t.TempDir()
	exeDir := filepath.Join(root, "bin")
	documents := filepath.Join(root, "Documents")
	if err := os.MkdirAll(documents, 0o755); err != nil {
		t.Fatal(err)
	}
	if shouldHardenUserDataDir(exeDir, documents) {
		t.Fatal("arbitrary folder would be hardened")
	}
	ours := filepath.Join(root, "custom", UserDataDirName)
	if err := os.MkdirAll(ours, 0o755); err != nil {
		t.Fatal(err)
	}
	if !shouldHardenUserDataDir(exeDir, ours) {
		t.Fatal("user-data folder would not be hardened")
	}
	blocker := filepath.Join(root, "blocker")
	writeFile(t, blocker, "file, not a folder")
	got, err := ensureUserDataDir(exeDir, blocker)
	if err != nil {
		t.Fatal(err)
	}
	if got == blocker || !isDir(got) {
		t.Fatalf("fallback = %q, want a usable folder", got)
	}
}

// Medium: an oversized settings file is rejected by the read limit,
// not loaded whole.
func TestSettingsReadLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), settingsfile.FileName)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxSettingsBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readSettingsFile(path); err == nil {
		t.Fatal("oversized settings file accepted")
	}
}
