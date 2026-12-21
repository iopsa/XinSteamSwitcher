package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The custom overlay may replace Steam, but entries for other platforms in
// either file are dropped: the merged catalog is Steam-only.
func TestMergePlatformsJSON_steamOnly(t *testing.T) {
	t.Parallel()
	base := []byte(`{"Platforms":{"Steam":{"x":1},"Discord":{"y":2}}}`)
	over := []byte(`{"Platforms":{"Steam":{"z":3},"Epic Games":{"w":4}}}`)
	out, err := mergePlatformsJSON(base, over)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := filterPlatformsJSONToSteam(out)
	if err != nil {
		t.Fatal(err)
	}
	var got platformsFile
	if err := json.Unmarshal(filtered, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Platforms) != 1 {
		t.Fatalf("expected 1 platform, got %d: %v", len(got.Platforms), got.Platforms)
	}
	if string(got.Platforms["Steam"]) != `{"z":3}` {
		t.Fatalf("Steam should be replaced by the overlay: %s", string(got.Platforms["Steam"]))
	}
}

func TestLoadPlatformsJSON_customNonSteamFilteredOut(t *testing.T) {
	dir := t.TempDir()
	prev := append([]byte(nil), embeddedPlatformsJSON...)
	defer SetEmbeddedPlatformsJSON(prev)
	SetEmbeddedPlatformsJSON([]byte(`{"Platforms":{"Steam":{"Identifiers":["s"]}}}`))

	if err := os.MkdirAll(PortableUserDataDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteBytes(filepath.Join(PortableUserDataDir(dir), settingsFileName), []byte(`{"version":1,"language":"en-US"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ud := UserDataDir(dir)
	if err := atomicWriteBytes(filepath.Join(ud, "Platforms.custom.json"), []byte(`{"Platforms":{"Epic Games":{"Identifiers":["e"]},"Discord":{"Identifiers":["d"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	ResetPathSingletonsForTest(dir)
	raw, err := LoadPlatformsJSON(dir)
	if err != nil {
		t.Fatal(err)
	}
	names, err := parsePlatformNames(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != SteamPlatformName {
		t.Fatalf("names = %v, want [Steam]", names)
	}
}

// loadCatalogWithEmbedded seeds a user-data catalog and settings file, swaps the
// embedded catalog, and returns the platform names LoadPlatformsJSON resolves.
func loadCatalogWithEmbedded(t *testing.T, localCatalog, embedded string) []string {
	t.Helper()
	setTestAppData(t)
	dir := t.TempDir()
	userDataDir := PortableUserDataDir(dir)
	if err := os.MkdirAll(userDataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteBytes(filepath.Join(userDataDir, settingsFileName), []byte(`{"version":1,"language":"en-US"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteBytes(filepath.Join(userDataDir, PlatformsFileName()), []byte(localCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	previous := append([]byte(nil), embeddedPlatformsJSON...)
	t.Cleanup(func() { SetEmbeddedPlatformsJSON(previous) })
	SetEmbeddedPlatformsJSON([]byte(embedded))

	ResetPathSingletonsForTest(dir)
	raw, err := LoadPlatformsJSON(dir)
	if err != nil {
		t.Fatal(err)
	}
	names, err := parsePlatformNames(raw)
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// The C# releases wrote a date-tagged catalog to the same path v4 uses. Without
// this, an in-place upgrade keeps a pre-rewrite catalog forever and no
// descriptor fix ever reaches the user.
func TestLoadPlatformsJSON_supersedesLegacyDateTaggedCatalog(t *testing.T) {
	names := loadCatalogWithEmbedded(t,
		`{"Version":"2025-11-09_00","Platforms":{"Epic Games":{"Identifiers":["e"]}}}`,
		`{"Version":"4.0.4","Platforms":{"Steam":{"Identifiers":["s","steam"]}}}`)

	if slices.Contains(names, "Epic Games") {
		t.Errorf("legacy catalog survived instead of being superseded: %v", names)
	}
	if !slices.Contains(names, "Steam") {
		t.Errorf("embedded catalog was not seeded: %v", names)
	}
}

// A catalog with no Version at all is also pre-rewrite and must be replaced.
func TestLoadPlatformsJSON_supersedesVersionlessCatalog(t *testing.T) {
	names := loadCatalogWithEmbedded(t,
		`{"Platforms":{"Epic Games":{"Identifiers":["e"]}}}`,
		`{"Version":"4.0.4","Platforms":{"Steam":{"Identifiers":["s","steam"]}}}`)

	if slices.Contains(names, "Epic Games") {
		t.Errorf("version-less catalog survived instead of being superseded: %v", names)
	}
}

// A catalog that is already current must not be clobbered on disk, but the
// effective catalog is still filtered to Steam only.
func TestLoadPlatformsJSON_keepsCurrentCatalogFilteredToSteam(t *testing.T) {
	names := loadCatalogWithEmbedded(t,
		`{"Version":"4.0.4","Platforms":{"Steam":{"Identifiers":["s"]},"Epic Games":{"Identifiers":["e"]}}}`,
		`{"Version":"4.0.4","Platforms":{"Steam":{"Identifiers":["s","steam"]}}}`)

	if len(names) != 1 || names[0] != SteamPlatformName {
		t.Errorf("names = %v, want [Steam]", names)
	}
}

// An on-disk catalog with no Steam entry at all still yields Steam (restored
// from the embedded catalog), never the other platforms it lists.
func TestLoadPlatformsJSON_noSteamOnDiskRestoresEmbeddedSteamOnly(t *testing.T) {
	names := loadCatalogWithEmbedded(t,
		`{"Version":"4.0.4","Platforms":{"Epic Games":{"Identifiers":["e"]},"Discord":{"Identifiers":["d"]}}}`,
		`{"Version":"4.0.4","Platforms":{"Steam":{"Identifiers":["s","steam"]}}}`)

	if len(names) != 1 || names[0] != SteamPlatformName {
		t.Errorf("names = %v, want [Steam]", names)
	}
}
