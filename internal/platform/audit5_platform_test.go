package platform

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"XinSteamSwitcher/internal/settingsfile"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// High7: a corrupt bootstrap settings file must not make defaults
// overwrite the healthy portable/AppData settings; the valid file wins
// and is left byte-identical, the corrupt one is quarantined.
func TestCorruptBootstrapDoesNotOverwriteValidSettings(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	portable := PortableUserDataDir(exeDir)
	bootstrap, err := settingsfile.BootstrapDir()
	if err != nil {
		t.Fatal(err)
	}
	validBody := `{"version":1,"theme":"healthy"}`
	writeFile(t, filepath.Join(portable, settingsfile.FileName), validBody)
	writeFile(t, filepath.Join(bootstrap, settingsfile.FileName), `{"version":1,"theme":`)
	ResetPathSingletonsForTest(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Theme != "healthy" {
		t.Fatalf("valid settings not used after corrupt bootstrap: %+v", s)
	}
	body, err := os.ReadFile(filepath.Join(portable, settingsfile.FileName))
	if err != nil || string(body) != validBody {
		t.Fatalf("valid canonical settings overwritten: %q err=%v", body, err)
	}
	if _, err := os.Stat(filepath.Join(bootstrap, settingsfile.FileName)); !os.IsNotExist(err) {
		t.Fatalf("corrupt bootstrap file not quarantined: %v", err)
	}
	entries, _ := os.ReadDir(bootstrap)
	foundQuarantine := false
	for _, e := range entries {
		if strings.Contains(e.Name(), ".corrupt-") {
			foundQuarantine = true
		}
	}
	if !foundQuarantine {
		t.Fatal("no quarantine file for corrupt bootstrap settings")
	}
}

// High7, no valid file anywhere: defaults apply and persist only where
// nothing sits; a corrupt canonical file that cannot be quarantined is
// never overwritten by a later save.
func TestCorruptSettingsDefaultsOnlyWhenNothingValid(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	portable := PortableUserDataDir(exeDir)
	writeFile(t, filepath.Join(portable, settingsfile.FileName), `not json`)
	ResetPathSingletonsForTest(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != 1 {
		t.Fatalf("defaults not applied: %+v", s)
	}
	body, err := os.ReadFile(filepath.Join(portable, settingsfile.FileName))
	if err != nil || !strings.Contains(string(body), `"version"`) {
		t.Fatalf("recovered defaults not persisted to the vacated slot: %q err=%v", body, err)
	}
}

// Empty-token legacy offline marker applies exactly once even when it
// cannot be deleted; an invalid token is ignored.
func TestOfflineMarkerEmptyAndInvalidTokens(t *testing.T) {
	setTestAppData(t)
	userDataDir, err := DefaultUserDataDir()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(userDataDir, "OfflineMode.yes"), "")
	s := defaultSettings()
	changed, err := applyOfflineInstallerPreference(&s, true)
	if err != nil || !changed || !s.OfflineMode {
		t.Fatalf("empty marker first apply: changed=%v offline=%v err=%v", changed, s.OfflineMode, err)
	}
	s.OfflineMode = false
	changed, err = applyOfflineInstallerPreference(&s, true)
	if err != nil || changed || s.OfflineMode {
		t.Fatalf("empty marker re-applied forever: changed=%v offline=%v err=%v", changed, s.OfflineMode, err)
	}
	writeFile(t, filepath.Join(userDataDir, "OfflineMode.yes"), "planted-by-something-else")
	s2 := defaultSettings()
	changed, err = applyOfflineInstallerPreference(&s2, true)
	if err != nil || s2.OfflineMode {
		t.Fatalf("invalid marker token honoured: changed=%v offline=%v err=%v", changed, s2.OfflineMode, err)
	}
}

// High8: finalize with a manifest must not resurrect a file deleted in
// the new folder, but a source file changed after the copy (new data)
// and a file never copied still come across.
func TestFinalizeManifestDoesNotResurrectDeleted(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	from := filepath.Join(dir, "old", UserDataDirName)
	to := filepath.Join(dir, "new", UserDataDirName)
	writeFile(t, filepath.Join(from, settingsfile.FileName), `{"version":1}`)
	writeFile(t, filepath.Join(from, "deleted.json"), "gone")
	writeFile(t, filepath.Join(from, "changed.json"), "v2-after-copy")
	writeFile(t, filepath.Join(from, "never-copied.json"), "fresh")
	writeFile(t, filepath.Join(to, settingsfile.FileName), `{"version":1}`)
	// Manifest from the initial copy: deleted.json copied as-is,
	// changed.json copied at v1, never-copied.json absent.
	_, deletedHash, err := hashUserDataFile(filepath.Join(from, "deleted.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := []userDataMoveManifestEntry{
		{Rel: "deleted.json", Size: 4, SHA256: deletedHash},
		{Rel: "changed.json", Size: 2, SHA256: "0000"},
	}
	if err := writeUserDataMovePendingFull(exeDir, userDataMovePending{
		From: from, To: to, Version: 2, Committed: true, Manifest: manifest,
	}); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	FinalizeUserDataMove(exeDir, from, to)
	if _, err := os.Stat(filepath.Join(to, "deleted.json")); !os.IsNotExist(err) {
		t.Fatal("deliberately deleted file was resurrected by finalize")
	}
	for name, want := range map[string]string{
		"changed.json":      "v2-after-copy",
		"never-copied.json": "fresh",
	} {
		body, err := os.ReadFile(filepath.Join(to, name))
		if err != nil || string(body) != want {
			t.Fatalf("%s = %q err=%v, want %q", name, body, err, want)
		}
	}
	// Complete manifest persisted before old-folder removal.
	pending, found := loadUserDataMovePending(exeDir)
	if found && !pending.Complete {
		t.Fatal("pending marker not marked complete after finalize")
	}
}

// A failed move's partial destination can be retried to the same dest;
// a destination with unrelated files still cannot.
func TestValidateMoveAllowsPartialRetryDestination(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	current := filepath.Join(dir, "cur", UserDataDirName)
	dest := filepath.Join(dir, "dst", UserDataDirName)
	writeFile(t, filepath.Join(current, "vault.json"), "v")
	writeFile(t, filepath.Join(current, "sub", "a.json"), "a")
	writeFile(t, filepath.Join(dest, "vault.json"), "v") // partial copy, no settings
	if err := validateUserDataMove(current, dest, exeDir); err != nil {
		t.Fatalf("retry to partial destination rejected: %v", err)
	}
	writeFile(t, filepath.Join(dest, "unrelated.txt"), "x")
	if err := validateUserDataMove(current, dest, exeDir); err == nil {
		t.Fatal("destination with unrelated files accepted")
	}
}

// Nested settings-named files move; only the top-level one is skipped
// for a custom destination.
func TestCopyTreeSkipsOnlyTopLevelSettings(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "dst")
	writeFile(t, filepath.Join(src, settingsfile.FileName), "top")
	writeFile(t, filepath.Join(src, "sub", settingsfile.FileName), "nested")
	if err := copyUserDataTree(src, dst, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, settingsfile.FileName)); !os.IsNotExist(err) {
		t.Fatal("top-level settings file copied to custom destination")
	}
	body, err := os.ReadFile(filepath.Join(dst, "sub", settingsfile.FileName))
	if err != nil || string(body) != "nested" {
		t.Fatalf("nested settings file lost: %q err=%v", body, err)
	}
}

// Backup skips symlinks and reports partial instead of failing total.
func TestBackupSkipsSymlinkPartial(t *testing.T) {
	src := filepath.Join(t.TempDir(), "config")
	writeFile(t, filepath.Join(src, "config.vdf"), "data")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	writeFile(t, outside, "secret")
	if err := os.Symlink(outside, filepath.Join(src, "link.vdf")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	archive := filepath.Join(t.TempDir(), "Backup_Steam_2026-01-01_00-00-00_1.zip")
	files, _, skipped, err := writeBackupArchiveReport(archive,
		[]backupMapping{{sourcePath: src, archiveRel: "config"}}, nil, nil, true)
	if err != nil {
		t.Fatalf("backup failed total over a symlink: %v", err)
	}
	if files != 1 || len(skipped) != 1 {
		t.Fatalf("files=%d skipped=%v, want 1 file + 1 skipped", files, skipped)
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.Contains(f.Name, "link") {
			t.Fatal("symlink target archived")
		}
	}
}

// Restore skips a symlinked target path and reports partial.
func TestRestoreSkipsSymlinkTargetPartial(t *testing.T) {
	restoreRoot := t.TempDir()
	target := filepath.Join(t.TempDir(), "config")
	writeFile(t, filepath.Join(restoreRoot, "config", "a.vdf"), "restored-a")
	writeFile(t, filepath.Join(restoreRoot, "config", "b.vdf"), "restored-b")
	writeFile(t, filepath.Join(target, "keep.vdf"), "keep")
	outside := filepath.Join(t.TempDir(), "outside.vdf")
	writeFile(t, outside, "outside")
	if err := os.Symlink(outside, filepath.Join(target, "b.vdf")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "config"}}
	skipped, err := restoreExtractedBackupReport(restoreRoot, mappings, nil, nil, true, nil)
	if err != nil {
		t.Fatalf("restore failed total over a symlink: %v", err)
	}
	if len(skipped) == 0 {
		t.Fatal("symlink skip not reported")
	}
	body, _ := os.ReadFile(filepath.Join(target, "a.vdf"))
	if string(body) != "restored-a" {
		t.Fatalf("non-symlink file not restored: %q", body)
	}
	body, _ = os.ReadFile(outside)
	if string(body) != "outside" {
		t.Fatalf("symlink target overwritten through the link: %q", body)
	}
}

// Latest backup is chosen by filename timestamp, not mtime.
func TestLatestBackupByFilenameTime(t *testing.T) {
	dir := t.TempDir()
	older := filepath.Join(dir, "Backup_Steam_2026-01-01_00-00-00_1.zip")
	newer := filepath.Join(dir, "Backup_Steam_2026-02-01_00-00-00_2.zip")
	for _, p := range []string{older, newer} {
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		w, _ := zw.Create("config/a.vdf")
		_, _ = w.Write([]byte("x"))
		_ = zw.Close()
		_ = f.Close()
	}
	// Older archive copied back recently: mtime newest, name oldest.
	now := time.Now()
	_ = os.Chtimes(older, now, now)
	_ = os.Chtimes(newer, now.Add(-time.Hour), now.Add(-time.Hour))
	got, err := latestBackupZip(dir, "Steam")
	if err != nil {
		t.Fatal(err)
	}
	if got != newer {
		t.Fatalf("latest = %q, want %q (filename time)", got, newer)
	}
}
