package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"XinSteamSwitcher/internal/settingsfile"
)

// Custom-location settings used to live beside the exe, unwritable for an
// unelevated Program Files install; they now live in the bootstrap folder
// and a legacy exe-dir file is migrated there on load.
func TestCustomSettingsMigrateFromExeDirToBootstrap(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "Program Files", "XinSteamSwitcher")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(dir, "custom", UserDataDirName)
	legacy := filepath.Join(exeDir, settingsFileName)
	if err := os.WriteFile(legacy, []byte(`{"version":1,"userDataPath":`+quoteJSON(custom)+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserDataPath != custom {
		t.Fatalf("UserDataPath = %q, want %q", s.UserDataPath, custom)
	}
	bootstrap, err := settingsfile.BootstrapDir()
	if err != nil {
		t.Fatal(err)
	}
	migrated := filepath.Join(bootstrap, settingsFileName)
	st, err := os.Stat(migrated)
	if err != nil {
		t.Fatalf("settings not migrated to bootstrap: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("settings perm = %o, want 600", st.Mode().Perm())
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy exe-dir settings should be removed, err=%v", err)
	}
}

func quoteJSON(s string) string {
	return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"`
}

func TestUserDataMovePendingMarkerLivesInBootstrap(t *testing.T) {
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	from := filepath.Join(t.TempDir(), UserDataDirName)
	to := filepath.Join(t.TempDir(), UserDataDirName)
	if err := writeUserDataMovePending(exeDir, from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(exeDir, userDataMovePendingFileName)); !os.IsNotExist(err) {
		t.Fatalf("marker written beside exe, err=%v", err)
	}
	pending, found := loadUserDataMovePending(exeDir)
	if !found || pending.From != from || pending.To != to {
		t.Fatalf("pending = %+v found=%v", pending, found)
	}
	clearUserDataMovePending(exeDir)
	if _, found := loadUserDataMovePending(exeDir); found {
		t.Fatal("marker not cleared")
	}

	// Legacy exe-dir marker is still honoured and cleared.
	legacy := filepath.Join(exeDir, userDataMovePendingFileName)
	if err := os.WriteFile(legacy, []byte(`{"from":`+quoteJSON(from)+`,"to":`+quoteJSON(to)+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if pending, found := loadUserDataMovePending(exeDir); !found || pending.To != to {
		t.Fatalf("legacy pending = %+v found=%v", pending, found)
	}
	clearUserDataMovePending(exeDir)
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy marker not cleared, err=%v", err)
	}
}

// A locked/unreadable non-cache file must abort the copy so the old folder
// is kept; only WebView caches may be skipped.
func TestCopyUserDataTreeAbortsOnSymlinkAndSkipsCache(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "accounts.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "WebViewCache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "WebViewCache", "locked"), []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	if err := copyUserDataTree(src, dst, false, nil); err != nil {
		t.Fatalf("cache-only copy should succeed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "accounts.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "accounts.json"), filepath.Join(src, "link.json")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := copyUserDataTree(src, t.TempDir(), false, nil); err == nil {
		t.Fatal("symlink in user data must abort the move, not be silently dropped")
	}
}

func TestBackupOverwrittenDestFiles(t *testing.T) {
	src := t.TempDir()
	dest := t.TempDir()
	for dir, files := range map[string]map[string]string{
		src:  {"settings.json": "new", "only-src.json": "s"},
		dest: {"settings.json": "old", "only-dest.json": "d"},
	} {
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	backupDir, err := backupOverwrittenDestFiles(src, dest)
	if err != nil {
		t.Fatal(err)
	}
	if backupDir == "" {
		t.Fatal("expected a backup folder")
	}
	body, err := os.ReadFile(filepath.Join(backupDir, "settings.json"))
	if err != nil || string(body) != "old" {
		t.Fatalf("backed-up settings = %q err=%v", body, err)
	}
	if _, err := os.Stat(filepath.Join(backupDir, "only-dest.json")); !os.IsNotExist(err) {
		t.Fatalf("non-overwritten file should not be backed up, err=%v", err)
	}
	// Nothing to overwrite -> no backup folder.
	if dir, err := backupOverwrittenDestFiles(src, t.TempDir()); err != nil || dir != "" {
		t.Fatalf("empty dest backup = %q err=%v", dir, err)
	}
}

// Corrupt settings must not strand a custom user-data folder.
func TestCorruptSettingsSalvageCustomUserDataPath(t *testing.T) {
	setTestAppData(t)
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(dir, "custom", UserDataDirName)
	bootstrap, err := settingsfile.BootstrapDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bootstrap, 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := `{"version":1,"userDataPath":` + quoteJSON(custom) + `,"theme":"dark",` // truncated
	if err := os.WriteFile(filepath.Join(bootstrap, settingsFileName), []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserDataPath != custom {
		t.Fatalf("salvaged UserDataPath = %q, want %q", s.UserDataPath, custom)
	}
	// Persisted immediately, so the next launch still finds the custom folder.
	ResetPathSingletonsForTest(exeDir)
	s, err = LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserDataPath != custom {
		t.Fatalf("persisted UserDataPath = %q, want %q", s.UserDataPath, custom)
	}
}

// An unchecked offline checkbox on upgrade writes OfflineMode.no; it must
// not turn off offline mode the user enabled in the app.
func TestOfflineMarkerDoesNotResetExistingSettings(t *testing.T) {
	setTestAppData(t)
	userDataDir, err := DefaultUserDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userDataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDataDir, "OfflineMode.no"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := defaultSettings()
	s.OfflineMode = true
	changed, err := applyOfflineInstallerPreference(&s, true)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v, want marker consumed", changed, err)
	}
	if !s.OfflineMode {
		t.Fatal("upgrade marker reset offline mode")
	}
	// First install: .no still seeds off, .yes seeds on.
	s.OfflineMode = true
	if _, err := applyOfflineInstallerPreference(&s, false); err != nil {
		t.Fatal(err)
	}
	if s.OfflineMode {
		t.Fatal("first-install .no should seed offline off")
	}
}

// Background writers and Steam-side writers share the settings lock, so
// concurrent updates to different fields both survive.
func TestBackgroundAndSteamSettingsWritersDoNotClobber(t *testing.T) {
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	p := &PlatformService{}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = p.SetAppBackgroundOpacity(0.5)
		}()
		go func() {
			defer wg.Done()
			_ = UpdateAppSettings(exeDir, func(s *AppSettings) error {
				s.Theme = "dark"
				return nil
			})
		}()
	}
	wg.Wait()
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Theme != "dark" || s.AppBgOpacity == nil || *s.AppBgOpacity != 0.5 {
		t.Fatalf("concurrent writers clobbered each other: %+v", s)
	}
}

// A failed autostart registration must not leave the setting claiming the
// opposite of what is registered.
func TestAutostartSettingNotSavedWhenRegistrationFails(t *testing.T) {
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	orig := setAutostartPreference
	setAutostartPreference = func(enabled, elevated bool) error {
		return errors.New("registration failed")
	}
	defer func() { setAutostartPreference = orig }()
	p := &PlatformService{}
	if err := p.SetStartTrayWithWindows(true); err == nil {
		t.Fatal("expected registration error")
	}
	s, err := LoadAppSettings(exeDir)
	if err != nil {
		t.Fatal(err)
	}
	if s.StartTrayWithWindows {
		t.Fatal("setting saved despite failed autostart registration")
	}
}

// Windows strips trailing dots/spaces, so these entries would alias or
// traverse differently on the restore target than they read in the zip.
func TestSafeJoinZipPathRejectsWindowsAliasing(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{
		"config/config.vdf.",
		"config/config.vdf ",
		"foo./../evil.txt",
		"CON.txt",
		"config/NUL",
		`config\..\evil.txt`,
		"config/file.txt:ads",
		"../evil.txt",
		"/abs.txt",
	} {
		if _, err := safeJoinZipPath(base, name); err == nil {
			t.Errorf("safeJoinZipPath(%q) accepted", name)
		}
	}
	if _, err := safeJoinZipPath(base, "config/config.vdf"); err != nil {
		t.Errorf("normal entry rejected: %v", err)
	}
}

func TestPruneSafetyBackupsKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"SafetyBackup_Steam_2026-01-01_00-00-00_1.zip",
		"SafetyBackup_Steam_2026-01-02_00-00-00_2.zip",
		"SafetyBackup_Steam_2026-01-03_00-00-00_3.zip",
		"SafetyBackup_Steam_2026-01-04_00-00-00_4.zip",
		"Backup_Steam_2026-01-01_00-00-00_1.zip",
	}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := int64(1700000000 + i*100)
		if err := os.Chtimes(path, time.Unix(ts, 0), time.Unix(ts, 0)); err != nil {
			t.Fatal(err)
		}
	}
	pruneSafetyBackups(dir, "Steam", 2)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 { // 2 safety + the regular backup, untouched
		t.Fatalf("remaining = %v, want 2 safety + 1 regular", entries)
	}
	if _, err := os.Stat(filepath.Join(dir, names[0])); !os.IsNotExist(err) {
		t.Fatal("oldest safety backup not pruned")
	}
}

// The Steam-running guard must be re-checked after the last mapping, not
// only before each one.
func TestRestoreGuardCheckedAfterLastMapping(t *testing.T) {
	restoreRoot := t.TempDir()
	target := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(filepath.Join(restoreRoot, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restoreRoot, "config", "a.vdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	guard := func() error {
		calls++
		if calls > 1 {
			return ErrSteamRunningForRestore
		}
		return nil
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "config"}}
	if err := restoreExtractedBackup(restoreRoot, mappings, nil, nil, true, guard); !errors.Is(err, ErrSteamRunningForRestore) {
		t.Fatalf("guard after last mapping: err = %v", err)
	}
	if calls < 2 {
		t.Fatalf("guard called %d times, want re-checks during/after mapping", calls)
	}
}
