package steam

import (
	"os"
	"path/filepath"
	"testing"
)

// Unhiding the last ban must persist: the empty list is omitempty, and
// the unknown-key merge used to resurrect the old list.
func TestUnhideLastBanPersists(t *testing.T) {
	writeSteamSettingsFile(t, `{"Steam_HiddenBanStatus": ["76561197960287931"]}`)
	if err := UpdateSettings(func(st *Settings) error {
		st.HiddenBanStatus = []string{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.HiddenBanStatus) != 0 {
		t.Fatalf("unhidden ban resurrected: %v", got.HiddenBanStatus)
	}
}

// Session markers OR across duplicate rows and duplicate keys.
func TestLoginUsersMarkersOrAcrossDuplicates(t *testing.T) {
	users := dedupeLoginUsers([]LoginUser{
		{SteamID64: "76561197960287930", PersonaName: "a", AutoLogin: "0", MostRecent: "1"},
		{SteamID64: "76561197960287930", PersonaName: "a", AutoLogin: "1", MostRecent: "0"},
	})
	if len(users) != 1 || users[0].AutoLogin != "1" || users[0].MostRecent != "1" {
		t.Fatalf("merged markers = %+v", users)
	}
	if got := ActiveSessionSteamID64(users); got != "76561197960287930" {
		t.Fatalf("active session = %q", got)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "loginusers.vdf")
	body := `"users" { "76561197960287930" { "AccountName" "a" "PersonaName" "a" "AutoLogin" "0" "AutoLogin" "1" "MostRecent" "0" } }`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseLoginUsers(path)
	if err != nil || len(parsed) != 1 || parsed[0].AutoLogin != "1" {
		t.Fatalf("duplicate-key marker = %+v, %v", parsed, err)
	}
}

// Advanced clearing stays on the resolved (moved) install even without
// a loginusers.vdf, instead of walking to the old install that has one.
func TestAdvancedClearingRootStaysOnMovedInstall(t *testing.T) {
	moved := t.TempDir()
	if err := os.MkdirAll(filepath.Join(moved, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := t.TempDir()
	if err := os.MkdirAll(filepath.Join(old, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "config", "loginusers.vdf"), []byte(`"users" {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	previous := steamRootCandidatesFn
	steamRootCandidatesFn = func() []string { return []string{moved, old} }
	t.Cleanup(func() { steamRootCandidatesFn = previous })

	if got := advancedClearingRoot(moved); got != moved {
		t.Fatalf("clearing root = %q, want moved install %q", got, moved)
	}
	// A dead resolved path still falls back to a real install.
	dead := filepath.Join(t.TempDir(), "gone")
	if got := advancedClearingRoot(dead); got != old {
		t.Fatalf("clearing root for dead path = %q, want %q", got, old)
	}
}
