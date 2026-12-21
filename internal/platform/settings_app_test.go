package platform

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// testExeDirWithPortable points the process-global path and settings-cache singletons at a
// fresh temp dir. Those singletons are shared by the whole package, so callers must stay
// sequential — see ResetPathSingletonsForTest.
func testExeDirWithPortable(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(PortableUserDataDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	ResetPathSingletonsForTest(dir)
	return dir
}

func TestAppSettingsJSON_RoundTripTrayFields(t *testing.T) {
	dir := testExeDirWithPortable(t)
	s := AppSettings{
		Version:          1,
		Language:         "en-US",
		ExitToTray:       true,
		MinimizeOnSwitch: true,
		PlatformExePaths: map[string]string{},
	}
	if err := SaveAppSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.ExitToTray || !loaded.MinimizeOnSwitch {
		t.Fatalf("got %+v", loaded)
	}
}

func TestAppSettingsJSON_UnknownFieldsIgnored(t *testing.T) {
	dir := testExeDirWithPortable(t)
	p := filepath.Join(PortableUserDataDir(dir), settingsFileName)
	raw := []byte(`{"version":1,"language":"en-US","futureUnknown":42}`)
	if err := atomicWriteBytes(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.ExitToTray || s.MinimizeOnSwitch {
		t.Fatalf("defaults should be false, got %+v", s)
	}
}

func TestAppSettingsJSON_AnimationsEnabled(t *testing.T) {
	dir := testExeDirWithPortable(t)
	s := AppSettings{
		Version:           1,
		Language:          "en-US",
		AnimationsEnabled: false,
		PlatformExePaths:  map[string]string{},
	}
	if err := SaveAppSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AnimationsEnabled {
		t.Fatalf("expected AnimationsEnabled=false after round-trip, got %+v", loaded)
	}

	dir2 := testExeDirWithPortable(t)
	p := filepath.Join(PortableUserDataDir(dir2), settingsFileName)
	raw := []byte(`{"version":1,"language":"en-US"}`)
	if err := atomicWriteBytes(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded2, err := LoadAppSettings(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded2.AnimationsEnabled {
		t.Fatalf("expected AnimationsEnabled=true when omitted, got %+v", loaded2)
	}
}

// Settings files from before the Steam-only trim carry discordRpc /
// prereleaseUpdates and multi-platform lists. They must load cleanly, force
// Steam-only platform lists, and drop the removed keys on the next save.
func TestAppSettingsJSON_RemovedFieldsIgnoredAndSteamOnlyForced(t *testing.T) {
	dir := testExeDirWithPortable(t)
	p := filepath.Join(PortableUserDataDir(dir), settingsFileName)
	raw := []byte(`{"version":1,"language":"en-US","discordRpc":true,"discordRpcShare":true,` +
		`"prereleaseUpdates":true,"platformOrder":["Epic Games","Steam"],` +
		`"disabledPlatforms":["Steam"],"knownPlatforms":["Steam","Epic Games"],` +
		`"platformExePaths":{"Steam":"C:/Steam/steam.exe","Epic Games":"C:/Epic/epic.exe"}}`)
	if err := atomicWriteBytes(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.PlatformOrder) != 1 || loaded.PlatformOrder[0] != SteamPlatformName {
		t.Fatalf("platformOrder = %v, want [Steam]", loaded.PlatformOrder)
	}
	if len(loaded.DisabledPlatforms) != 0 {
		t.Fatalf("disabledPlatforms = %v, want []", loaded.DisabledPlatforms)
	}
	if len(loaded.KnownPlatforms) != 1 || loaded.KnownPlatforms[0] != SteamPlatformName {
		t.Fatalf("knownPlatforms = %v, want [Steam]", loaded.KnownPlatforms)
	}
	if _, ok := loaded.PlatformExePaths["Epic Games"]; ok {
		t.Fatalf("non-Steam exe path survived: %v", loaded.PlatformExePaths)
	}
	if err := SaveAppSettings(dir, loaded); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{"discordRpc", "prereleaseUpdates", "Epic Games"} {
		if bytes.Contains(saved, []byte(removed)) {
			t.Fatalf("saved settings still contain %q: %s", removed, saved)
		}
	}
}
