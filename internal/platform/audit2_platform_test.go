package platform

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An empty portable folder must not shadow a populated AppData folder.
func TestEmptyPortableDoesNotShadowAppData(t *testing.T) {
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(PortableUserDataDir(exeDir), 0o755); err != nil {
		t.Fatal(err)
	}
	appData, err := DefaultUserDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appData, settingsFileName), []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveUserDataDir(exeDir, AppSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if got != appData {
		t.Fatalf("empty portable shadowed AppData: got %q want %q", got, appData)
	}
	// A stored absolute portable path that is empty loses the same way.
	got, err = ResolveUserDataDir(exeDir, AppSettings{UserDataPath: PortableUserDataDir(exeDir)})
	if err != nil {
		t.Fatal(err)
	}
	if got != appData {
		t.Fatalf("stored empty portable shadowed AppData: got %q want %q", got, appData)
	}
}

func TestValidateUserDataMoveRejectsNested(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "data", UserDataDirName)
	exeDir := filepath.Join(root, "bin")
	for _, dir := range []string{current, exeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dest := range []string{
		filepath.Join(current, "inner", UserDataDirName), // inside source
		filepath.Join(root, "data"),                      // contains source
		exeDir,                                           // the install folder
		root,                                             // contains source and exe
		"relative/path",
	} {
		if err := validateUserDataMove(current, dest, exeDir); err == nil {
			t.Errorf("validateUserDataMove(dest=%q) succeeded, want error", dest)
		}
	}
	good := filepath.Join(root, "elsewhere", UserDataDirName)
	if err := validateUserDataMove(current, good, exeDir); err != nil {
		t.Errorf("validateUserDataMove(good) = %v", err)
	}
	// Non-empty unrelated destination is refused.
	busy := filepath.Join(root, "busy")
	if err := os.MkdirAll(busy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(busy, "photo.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateUserDataMove(current, busy, exeDir); err == nil {
		t.Error("non-empty unrelated destination accepted")
	}
}

func TestLooksLikeUserDataDir(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "Documents")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	if looksLikeUserDataDir(docs) {
		t.Error("Documents accepted as user data dir")
	}
	data := filepath.Join(root, UserDataDirName)
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if !looksLikeUserDataDir(data) {
		t.Error("XinSteamSwitcher folder rejected")
	}
}

// Corrupt app settings are quarantined and defaults load, instead of
// bricking startup.
func TestCorruptAppSettingsQuarantined(t *testing.T) {
	dir := testExeDirWithPortable(t)
	p := filepath.Join(PortableUserDataDir(dir), settingsFileName)
	if err := os.WriteFile(p, []byte(`{"version":1,"theme":`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatalf("corrupt settings should load defaults, got %v", err)
	}
	if s.Version != 1 {
		t.Fatalf("defaults not loaded: %+v", s)
	}
	entries, err := os.ReadDir(PortableUserDataDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if strings.Contains(e.Name(), ".corrupt-") {
			found = true
		}
	}
	if !found {
		t.Fatal("corrupt settings file was not quarantined")
	}
}

// Unknown keys survive a save; cleared known keys stay cleared.
func TestAppSettingsUnknownKeysPreserved(t *testing.T) {
	dir := testExeDirWithPortable(t)
	p := filepath.Join(PortableUserDataDir(dir), settingsFileName)
	raw := []byte(`{"version":1,"futureUnknown":42,"theme":"dark"}`)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Theme = ""
	if err := SaveAppSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), `"futureUnknown": 42`) {
		t.Fatalf("unknown key dropped on save: %s", saved)
	}
	if strings.Contains(string(saved), `"theme"`) {
		t.Fatalf("cleared theme resurrected: %s", saved)
	}
}

// Clearing LaunchArguments through the merge patch actually clears it.
func TestPlatformSettingsLaunchArgumentsCleared(t *testing.T) {
	setTestAppData(t)
	exeDir := filepath.Join(t.TempDir(), "bin")
	dataDir := PortableUserDataDir(exeDir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(exeDir)
	ResetUserDataPathsForTest(exeDir, dataDir)

	s := DefaultPlatformSettings()
	s.LaunchArguments = "-silent"
	if err := SavePlatformSettings(SteamPlatformName, s); err != nil {
		t.Fatal(err)
	}
	s.LaunchArguments = ""
	if err := SavePlatformSettings(SteamPlatformName, s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPlatformSettings(SteamPlatformName)
	if err != nil {
		t.Fatal(err)
	}
	if got.LaunchArguments != "" {
		t.Fatalf("LaunchArguments resurrected: %q", got.LaunchArguments)
	}
}

// Duplicate zip entries are rejected instead of overwriting.
func TestExtractZipRejectsDuplicates(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "dup.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, body := range []string{"one", "two"} {
		w, err := zw.Create("config/loginusers.vdf")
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
	if _, _, err := extractZipSafely(archive, filepath.Join(dir, "out")); err == nil {
		t.Fatal("duplicate zip entries accepted")
	}
}

// Rollback from an empty safety archive removes what the restore created
// and reports success.
func TestRollbackEmptySafetyArchive(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "new.vdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "safety.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	mappings := []backupMapping{{sourcePath: target, archiveRel: "config"}}
	if err := rollbackRestore(archive, dir, mappings); err != nil {
		t.Fatalf("empty rollback failed: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("rollback left restored folder behind: %v", err)
	}
}

// Overlapping backup mappings are rejected.
func TestResolveBackupMappingsOverlap(t *testing.T) {
	var d Descriptor
	d.Extras.BackupFolders = map[string]string{
		"%STEAM%/config":         "config",
		"%STEAM%/config/avatars": "avatars",
	}
	if _, err := resolveBackupMappings(d, PathTokenContext{PlatformFolder: t.TempDir()}); err == nil {
		t.Fatal("overlapping backup mappings accepted")
	}
}
