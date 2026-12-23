package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"XinSteamSwitcher/internal/settingsfile"
)

// High6: a finalize retry after the app has run in the new folder must
// not copy the old folder over newer data, but files only the old folder
// has still come across, and the old folder is then removed.
func TestFinalizeUserDataMoveDoesNotOverwriteNewerData(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	from := filepath.Join(dir, "old", UserDataDirName)
	to := filepath.Join(dir, "new", UserDataDirName)
	for d, files := range map[string]map[string]string{
		from: {settingsfile.FileName: `{"version":1,"theme":"old"}`, "vault.json": "old-vault", "only-old.json": "carried"},
		to:   {settingsfile.FileName: `{"version":1,"theme":"new"}`, "vault.json": "new-vault"},
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	ResetPathSingletonsForTest(exeDir)
	FinalizeUserDataMove(exeDir, from, to)
	for name, want := range map[string]string{
		"vault.json":          "new-vault",
		settingsfile.FileName: `{"version":1,"theme":"new"}`,
		"only-old.json":       "carried",
	} {
		body, err := os.ReadFile(filepath.Join(to, name))
		if err != nil || string(body) != want {
			t.Fatalf("%s = %q err=%v, want %q", name, body, err, want)
		}
	}
}

// High7: bootstrap (custom location) settings win over a stale portable
// file, and the stale file does not overwrite the canonical one.
func TestBootstrapSettingsWinOverStalePortable(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	portable := PortableUserDataDir(exeDir)
	custom := filepath.Join(dir, "custom", UserDataDirName)
	bootstrap, err := settingsfile.BootstrapDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{portable, bootstrap, custom} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(portable, settingsfile.FileName),
		[]byte(`{"version":1,"theme":"stale"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bootstrap, settingsfile.FileName),
		[]byte(`{"version":1,"theme":"custom","userDataPath":`+quoteJSON(custom)+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Theme != "custom" || s.UserDataPath != custom {
		t.Fatalf("stale portable settings won: %+v", s)
	}
	body, err := os.ReadFile(filepath.Join(bootstrap, settingsfile.FileName))
	if err != nil || string(body) == `{"version":1,"theme":"stale"}` {
		t.Fatalf("bootstrap settings overwritten by stale file: %q err=%v", body, err)
	}
}

// Corrupt settings in an unwritable location must not stop startup.
func TestCorruptSettingsUnwritableLocationStillStarts(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("read-only directory semantics differ here")
	}
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	portable := PortableUserDataDir(exeDir)
	custom := filepath.Join(dir, "custom", UserDataDirName)
	if err := os.MkdirAll(portable, 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := `{"version":1,"userDataPath":` + quoteJSON(custom) + `,`
	if err := os.WriteFile(filepath.Join(portable, settingsfile.FileName), []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(portable, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(portable, 0o755) })
	ResetPathSingletonsForTest(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatalf("corrupt settings in unwritable folder blocked startup: %v", err)
	}
	if s.UserDataPath != custom {
		t.Fatalf("salvaged path lost: %q", s.UserDataPath)
	}
}

// Relative/empty stored paths must never resolve to the working directory.
func TestRelativeUserDataPathIgnored(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	for _, bad := range []string{".", "relative/data", "..", "  "} {
		got, err := ResolveUserDataDir(exeDir, AppSettings{UserDataPath: bad})
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsAbs(got) || got == "." {
			t.Fatalf("UserDataPath %q resolved to %q", bad, got)
		}
	}
	if got := ResolveDestinationFromPicker("relative/folder"); got != "" {
		t.Fatalf("relative picker destination accepted: %q", got)
	}
	// A pending marker with empty paths (Clean("") == ".") is invalid.
	bootstrap, err := settingsfile.BootstrapDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bootstrap, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bootstrap, userDataMovePendingFileName),
		[]byte(`{"from":"","to":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, found := loadUserDataMovePending(exeDir); found {
		t.Fatal("empty pending marker honoured")
	}
	if _, _, ok := resolveUserDataMoveCleanup(exeDir, ".", "."); ok {
		t.Fatal("relative CLI move paths honoured")
	}
}

// A symlinked/junction destination into the current folder is rejected.
func TestValidateUserDataMoveRejectsSymlinkAlias(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "current", UserDataDirName)
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(current, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	dest := filepath.Join(alias, "nested")
	if err := validateUserDataMove(current, dest, filepath.Join(dir, "bin")); err == nil {
		t.Fatal("destination inside current folder via symlink accepted")
	}
	if err := validateUserDataMove(current, alias, filepath.Join(dir, "bin")); err == nil {
		t.Fatal("destination aliasing current folder accepted")
	}
}

// Copied user-data files/dirs are owner-only on Unix (the Windows DACL
// half is covered by hardenPrivatePath; it cannot run here).
func TestCopyUserDataTreeRestrictsPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits")
	}
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "dest")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "vault.json"), []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyUserDataTree(src, dst, false, nil); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(dst, "sub"):               0o700,
		filepath.Join(dst, "sub", "vault.json"): 0o600,
	} {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != want {
			t.Fatalf("%s perm = %o, want %o", path, st.Mode().Perm(), want)
		}
	}
}

// Restore prune must not delete a restored file whose name differs only
// in case from the archive entry (same file on Windows).
func TestRestorePruneCaseInsensitive(t *testing.T) {
	restoreRoot := t.TempDir()
	target := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(filepath.Join(restoreRoot, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restoreRoot, "config", "config.vdf"), []byte("restored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "CONFIG.VDF"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "stale.vdf"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "config"}}
	if err := restoreExtractedBackup(restoreRoot, mappings, nil, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "CONFIG.VDF")); err != nil {
		t.Fatalf("case-variant restored file pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "stale.vdf")); !os.IsNotExist(err) {
		t.Fatal("genuinely stale file not pruned")
	}
}

// Safety-backup retention keeps the archive a failed rollback needs for
// manual recovery, even when it is not among the newest.
func TestPruneSafetyBackupsKeeping(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 5; i++ {
		path := filepath.Join(dir, "SafetyBackup_Steam_2026-01-0"+string(rune('1'+i))+"_00-00-00_1.zip")
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := int64(1700000000 + i*100)
		if err := os.Chtimes(path, time.Unix(ts, 0), time.Unix(ts, 0)); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	pruneSafetyBackupsKeeping(dir, "Steam", 2, paths[0])
	if _, err := os.Stat(paths[0]); err != nil {
		t.Fatalf("kept safety archive pruned: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 { // 2 newest + the kept oldest
		t.Fatalf("remaining = %d, want 3", len(entries))
	}
}

// A ProgramData offline marker the app cannot delete must apply once,
// not re-enable offline mode on every launch.
func TestOfflineMarkerTokenConsumedOnce(t *testing.T) {
	setTestAppData(t)
	userDataDir, err := DefaultUserDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userDataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDataDir, "OfflineMode.yes"), []byte("20261223120000"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := defaultSettings()
	changed, err := applyOfflineInstallerPreference(&s, true)
	if err != nil || !changed || !s.OfflineMode {
		t.Fatalf("first apply: changed=%v offline=%v err=%v", changed, s.OfflineMode, err)
	}
	// User turns it off in the app; marker still on disk.
	s.OfflineMode = false
	changed, err = applyOfflineInstallerPreference(&s, true)
	if err != nil || changed || s.OfflineMode {
		t.Fatalf("marker re-applied: changed=%v offline=%v err=%v", changed, s.OfflineMode, err)
	}
}
