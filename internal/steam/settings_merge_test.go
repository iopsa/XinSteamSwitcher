package steam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"XinSteamSwitcher/internal/accounttags"
	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
)

func writeSteamSettingsFile(t *testing.T, body string) string {
	t.Helper()
	exeDir := t.TempDir()
	platform.ResetPathSingletonsForTest(exeDir)
	paths.ResetForTest(filepath.Join(exeDir, "XinSteamSwitcher"))
	dir, err := paths.SettingsDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A stale settings-page snapshot must not revert fields other paths write:
// account notes, the install folder, hidden ban status.
func TestSaveSteamSettingsPreservesNonUIFields(t *testing.T) {
	writeSteamSettingsFile(t, `{
		"FolderPath": "/games/Steam",
		"AccountNotes": {"76561197960287930": "main"},
		"Steam_HiddenBanStatus": ["76561197960287931"],
		"RunAsAdmin": true,
		"TrayAccNumber": 5
	}`)

	stale, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	// Another writer lands after the snapshot was taken.
	if err := UpdateSettings(func(cur *Settings) error {
		cur.AccountNotes["76561197960287930"] = "edited elsewhere"
		cur.FolderPath = "/elsewhere/Steam"
		cur.HiddenBanStatus = []string{"76561197960287932"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	stale.ShowShortNotes = false
	svc := &SteamService{}
	if err := svc.SaveSteamSettings(stale); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.AccountNotes["76561197960287930"] != "edited elsewhere" {
		t.Errorf("note reverted: %v", got.AccountNotes)
	}
	if got.FolderPath != "/elsewhere/Steam" {
		t.Errorf("folder reverted: %q", got.FolderPath)
	}
	if len(got.HiddenBanStatus) != 1 || got.HiddenBanStatus[0] != "76561197960287932" {
		t.Errorf("hidden ban status reverted: %v", got.HiddenBanStatus)
	}
	if got.ShowShortNotes {
		t.Error("the UI edit itself was not saved")
	}
}

// The platform cache must not keep serving the pre-save snapshot after the
// typed Steam save rewrites the same file.
func TestSaveSettingsInvalidatesPlatformCache(t *testing.T) {
	writeSteamSettingsFile(t, `{"RunAsAdmin": false, "TrayAccNumber": 3}`)
	platform.InvalidatePlatformSettingsCache()
	before, err := platform.LoadPlatformSettings(platform.SteamPlatformName)
	if err != nil {
		t.Fatal(err)
	}
	if before.RunAsAdmin || before.TrayAccNumber != 3 {
		t.Fatalf("unexpected before: %+v", before)
	}
	st, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	st.RunAsAdmin = true
	st.TrayAccNumber = 9
	if err := SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	after, err := platform.LoadPlatformSettings(platform.SteamPlatformName)
	if err != nil {
		t.Fatal(err)
	}
	if !after.RunAsAdmin || after.TrayAccNumber != 9 {
		t.Fatalf("stale platform cache after Steam save: %+v", after)
	}
}

// Explicit 0 image expiry is honoured (expire immediately); -vgui is stripped.
func TestLoadSettingsExpiryZeroAndVguiStrip(t *testing.T) {
	writeSteamSettingsFile(t, `{"Steam_ImageExpiryTime": 0, "LaunchArguments": "-silent -vgui -offline"}`)
	got, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.SteamImageExpiryTime != 0 {
		t.Errorf("SteamImageExpiryTime = %d, want explicit 0 honoured", got.SteamImageExpiryTime)
	}
	if strings.Contains(got.LaunchArguments, "-vgui") {
		t.Errorf("-vgui not stripped: %q", got.LaunchArguments)
	}
	if got.LaunchArguments != "-silent -offline" {
		t.Errorf("LaunchArguments = %q", got.LaunchArguments)
	}
}

// With cooldown collection off, the sweep's tag application is a no-op even
// though rank/Prime keep the sweep running.
func TestCooldownTagGateRespectsOff(t *testing.T) {
	writeSteamSettingsFile(t, `{"Steam_CollectCS2Cooldowns": false, "Steam_ShowCS2Rank": true}`)
	if accounttags.ManagedTagEnabled == nil {
		t.Fatal("managed tag gate not registered")
	}
	if accounttags.ManagedTagEnabled(accounttags.ManagedTagCS2Cooldown) {
		t.Error("cooldown tag allowed while collection is off")
	}
	tags := visibleManagedTags([]accounttags.AccountTagDTO{
		{Name: accounttags.ManagedTagCS2Cooldown},
		{Name: "Mine"},
	}, Settings{})
	if len(tags) != 1 || tags[0].Name != "Mine" {
		t.Errorf("visibleManagedTags = %v, want only the user tag", tags)
	}
}

// The key is created inside an existing Steam section that lacks it.
func TestSetAlwaysShowUserChooserCreatesKeyInSteamSection(t *testing.T) {
	in := "\"InstallConfigStore\"\n{\n\t\"Software\"\n\t{\n\t\t\"Valve\"\n\t\t{\n\t\t\t\"Steam\"\n\t\t\t{\n\t\t\t\t\"Other\"\t\t\"x\"\n\t\t\t}\n\t\t}\n\t}\n}\n"
	out, changed, err := setAlwaysShowUserChooser(in, "1")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !strings.Contains(out, "\"AlwaysShowUserChooser\"\t\t\"1\"") {
		t.Errorf("key not created:\n%s", out)
	}
	if strings.Index(out, "AlwaysShowUserChooser") > strings.Index(out, "\t\t\t}\n\t\t}") {
		t.Errorf("key landed outside the Steam section:\n%s", out)
	}
}
