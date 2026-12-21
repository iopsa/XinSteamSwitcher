package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// defaultOnFields are the settings that default to on for a file written before
// they existed - each one also a switch the user can turn off.
var defaultOnFields = []struct {
	name string
	get  func(AppSettings) bool
	set  func(*AppSettings, bool)
}{
	{"statsEnabled", func(s AppSettings) bool { return s.StatsEnabled }, func(s *AppSettings, v bool) { s.StatsEnabled = v }},
	{"animationsEnabled", func(s AppSettings) bool { return s.AnimationsEnabled }, func(s *AppSettings, v bool) { s.AnimationsEnabled = v }},
	{"controllerSupportEnabled", func(s AppSettings) bool { return s.ControllerSupportEnabled }, func(s *AppSettings, v bool) { s.ControllerSupportEnabled = v }},
}

func TestSwitchingADefaultOnSettingOffSurvivesASave(t *testing.T) {
	for _, field := range defaultOnFields {
		t.Run(field.name, func(t *testing.T) {
			dir := testExeDirWithPortable(t)

			s := defaultSettings()
			field.set(&s, false)
			if err := SaveAppSettings(dir, s); err != nil {
				t.Fatal(err)
			}

			raw, err := os.ReadFile(filepath.Join(PortableUserDataDir(dir), settingsFileName))
			if err != nil {
				t.Fatal(err)
			}
			var onDisk map[string]json.RawMessage
			if err := json.Unmarshal(raw, &onDisk); err != nil {
				t.Fatal(err)
			}
			if string(onDisk[field.name]) != "false" {
				t.Fatalf("%s written as %s, want false", field.name, onDisk[field.name])
			}

			loaded, err := LoadAppSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			if field.get(loaded) {
				t.Fatalf("%s came back on after a save and load", field.name)
			}
		})
	}
}

// Saving applies no defaults, but the shape rules are invariants and still hold.
func TestSavingStillNormalisesShape(t *testing.T) {
	dir := testExeDirWithPortable(t)

	s := defaultSettings()
	s.Version = 0
	s.Language = ""
	s.AppBgAlignment = "nonsense"
	// Multi-platform lists from an older file are not a meaningful state to
	// leave behind either.
	s.PlatformOrder = []string{"Epic Games"}
	s.DisabledPlatforms = []string{"Steam"}
	s.KnownPlatforms = []string{"Epic Games", "Steam"}

	if err := SaveAppSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version == 0 {
		t.Error("Version left at 0")
	}
	if loaded.Language != "en-US" {
		t.Errorf("Language = %q, want en-US", loaded.Language)
	}
	if loaded.AppBgAlignment == "nonsense" {
		t.Error("AppBgAlignment kept a value outside its set")
	}
	if len(loaded.PlatformOrder) != 1 || loaded.PlatformOrder[0] != SteamPlatformName ||
		len(loaded.DisabledPlatforms) != 0 ||
		len(loaded.KnownPlatforms) != 1 || loaded.KnownPlatforms[0] != SteamPlatformName {
		t.Errorf("platform lists not forced Steam-only: order=%v disabled=%v known=%v",
			loaded.PlatformOrder, loaded.DisabledPlatforms, loaded.KnownPlatforms)
	}
}

// Telling this apart from an explicit false is the whole reason the load path
// looks at the raw JSON.
func TestASettingAbsentFromTheFileStillDefaultsOn(t *testing.T) {
	dir := testExeDirWithPortable(t)
	path := filepath.Join(PortableUserDataDir(dir), settingsFileName)
	if err := os.WriteFile(path, []byte(`{"version":1,"language":"en-US"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadAppSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range defaultOnFields {
		if !field.get(loaded) {
			t.Errorf("%s came back off for a file that never mentioned it", field.name)
		}
	}
}
