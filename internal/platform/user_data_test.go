package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDestinationFromPicker(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{`C:\Users\me\AppData\Roaming`, filepath.Join(`C:\Users\me\AppData\Roaming`, UserDataDirName)},
		{filepath.Join(`D:\`, UserDataDirName), filepath.Join(`D:\`, UserDataDirName)},
		{"", ""},
	}
	for _, tc := range cases {
		got := ResolveDestinationFromPicker(tc.in)
		if got != tc.want {
			t.Fatalf("ResolveDestinationFromPicker(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveUserDataDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	custom := filepath.Join(dir, "custom", UserDataDirName)
	s := AppSettings{UserDataPath: custom}
	got, err := ResolveUserDataDir(exeDir, s)
	if err != nil {
		t.Fatal(err)
	}
	if got != custom {
		t.Fatalf("settings path: got %q want %q", got, custom)
	}

	portable := PortableUserDataDir(exeDir)
	if err := os.MkdirAll(portable, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = ResolveUserDataDir(exeDir, AppSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if got != portable {
		t.Fatalf("portable detect: got %q want %q", got, portable)
	}
}

func TestInitDataPathsMigratesLegacyStatistics(t *testing.T) {
	setTestAppData(t)

	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	portable := PortableUserDataDir(exeDir)
	if err := os.MkdirAll(portable, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(exeDir, "Statistics.json")
	if err := os.WriteFile(legacy, []byte(`{"Uuid":"legacy-uuid"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	ResetPathSingletonsForTest(exeDir)
	if err := InitDataPaths(exeDir); err != nil {
		t.Fatal(err)
	}
	migrated := filepath.Join(portable, "Statistics.json")
	if _, err := os.Stat(migrated); err != nil {
		t.Fatalf("expected migrated stats at %s: %v", migrated, err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy stats should be removed, err=%v", err)
	}
}

// The C# catalogs are frozen at the last C# release and must never reach the
// data folder, where they would shadow the ones this build ships.
func TestMigrateDoesNotImportLegacyCatalogs(t *testing.T) {
	dir := t.TempDir()
	exeDir := filepath.Join(dir, "bin")
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Platforms.json", "GameStats.json"} {
		if err := os.WriteFile(filepath.Join(exeDir, name), []byte(`{"stale":true}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := migrateLegacyExeRootFiles(exeDir, dataDir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Platforms.json", "GameStats.json"} {
		if _, err := os.Stat(filepath.Join(dataDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s must not be imported into the data folder, err=%v", name, err)
		}
	}
}

func TestLiftLegacyFileDropsGeneratedFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "Statistics.json")
	dst := filepath.Join(dir, "data", "Statistics.json")
	if err := os.WriteFile(src, []byte(`{"Uuid":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte(`{"Uuid":"current"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := liftLegacyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("source should have been removed, err=%v", err)
	}
}

func TestIsUnderSkippedUserData(t *testing.T) {
	src := filepath.Join(`C:\`, "XinSteamSwitcher")
	cases := []struct {
		path string
		want bool
	}{
		{filepath.Join(src, "WebViewCache", "Default"), true},
		{filepath.Join(src, "EBWebView", "Default", "Cache"), true},
		{filepath.Join(src, "Accounts", "Steam.json"), false},
		{filepath.Join(src, "Statistics.json"), false},
	}
	for _, tc := range cases {
		if got := isUnderSkippedUserData(tc.path, src); got != tc.want {
			t.Fatalf("isUnderSkippedUserData(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestUserDataMovePendingRoundTrip(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "old", UserDataDirName)
	to := filepath.Join(dir, "new", UserDataDirName)
	if err := writeUserDataMovePending(dir, from, to); err != nil {
		t.Fatal(err)
	}
	got, ok := loadUserDataMovePending(dir)
	if !ok {
		t.Fatal("expected pending file")
	}
	if got.From != from || got.To != to {
		t.Fatalf("pending = %+v, want from=%q to=%q", got, from, to)
	}
	resFrom, resTo, ok := resolveUserDataMoveCleanup(dir, "", "")
	if !ok || resFrom != from || resTo != to {
		t.Fatalf("resolve pending = %q %q ok=%v", resFrom, resTo, ok)
	}
	clearUserDataMovePending(dir)
	if _, ok := loadUserDataMovePending(dir); ok {
		t.Fatal("pending file should be cleared")
	}
}

func TestResolveUserDataMoveCleanupPrefersCLI(t *testing.T) {
	dir := t.TempDir()
	if err := writeUserDataMovePending(dir, `C:\old`, `C:\new`); err != nil {
		t.Fatal(err)
	}
	from, to, ok := resolveUserDataMoveCleanup(dir, `C:\cli-from`, `C:\cli-to`)
	if !ok || from != `C:\cli-from` || to != `C:\cli-to` {
		t.Fatalf("resolve = %q %q ok=%v", from, to, ok)
	}
}

func TestRemoveUserDataDir(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, UserDataDirName)
	if err := os.MkdirAll(filepath.Join(target, "Accounts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := removeUserDataDir(target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected dir removed, err=%v", err)
	}
}

func TestMigrateLegacyUserDataDirCopiesVerbatimAndKeepsLegacy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, LegacyUserDataDirName)
	dst := filepath.Join(dir, UserDataDirName)
	vault := filepath.Join(src, "SteamGuard", "vault.bin")
	if err := os.MkdirAll(filepath.Dir(vault), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vault, []byte("vault-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "TcNo-Acc-Switcher.settings.json"), []byte(`{"language":"id-ID"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "WebViewCache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "WebViewCache", "cache.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := migrateLegacyUserDataDir(src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "SteamGuard", "vault.bin"))
	if err != nil || string(got) != "vault-bytes" {
		t.Fatalf("vault copy = %q, err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "XinSteamSwitcher.settings.json")); err != nil {
		t.Fatalf("settings should land under new name: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "WebViewCache", "cache.bin")); !os.IsNotExist(err) {
		t.Fatalf("webview cache should be skipped, err=%v", err)
	}
	if _, err := os.Stat(vault); err != nil {
		t.Fatalf("legacy tree must be kept: %v", err)
	}
}

func TestMigrateLegacyUserDataDirNeverOverwritesNewSettings(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, LegacyUserDataDirName)
	dst := filepath.Join(dir, UserDataDirName)
	for _, d := range []string{src, dst} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(src, "data.txt"), []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "XinSteamSwitcher.settings.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyUserDataDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "data.txt")); !os.IsNotExist(err) {
		t.Fatalf("migrated/newer destination must not be merged over, err=%v", err)
	}
}
