package steam

import (
	"errors"
	"testing"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/security"
)

// Audit 4 High: SaveSteamSettings and SetAddToSteam had no app-lock gate.
func TestAppLockGatesSteamSettingsAndShortcutToggle(t *testing.T) {
	env := newSteamTestEnv(t)
	_ = env
	paths.ResetForTest(t.TempDir())
	t.Cleanup(func() { _ = security.Lock() })
	const appPassword = "audit4 steam app password"
	if err := security.SetAppPassword(appPassword); err != nil {
		t.Fatal(err)
	}
	if err := security.Lock(); err != nil {
		t.Fatal(err)
	}
	service := &SteamService{}
	if err := service.SaveSteamSettings(Settings{}); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("SaveSteamSettings while app-locked = %v, want ErrLocked", err)
	}
	if _, err := service.SetAddToSteam(true); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("SetAddToSteam while app-locked = %v, want ErrLocked", err)
	}
	if _, err := service.GetSteamSettings(); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("GetSteamSettings while app-locked = %v, want ErrLocked", err)
	}
}
