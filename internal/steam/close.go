package steam

import (
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/swapgate"
	"XinSteamSwitcher/internal/winutil"
)

// CloseSteam ends Steam the way switching accounts does: the client and
// its helper processes, gracefully first and by force if they linger. The
// Steam Client Service is left running - stopping it needs administrator
// rights and is not required to close or switch the client.
func (s *SteamService) CloseSteam() error {
	if err := s.gateThenLock(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	// The swap gate too, like Forget and advanced clearing: a swap
	// launched from the tray or forwarded CLI holds no s.mu, so this
	// could kill Steam halfway through its close/write/relaunch -
	// and a launch landing after the kill undid the close. Begin
	// waits the swap out instead of racing it.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return gateErr
	}
	defer releaseSwap()
	settings, err := LoadSettings()
	if err != nil {
		return err
	}
	method := winutil.ClosingMethod(settings.ClosingMethod)
	if err := winutil.ErrIfCannotKill(steamKillNames, method); err != nil {
		platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatformFailed", PlatformKey)
		return err
	}
	platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatform", PlatformKey)
	stopSteamLaunchWatch()
	if err := winutil.KillByNameWithOpts(steamKillNames, method, nativeQuitOpts("")); err != nil {
		platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatformFailed", PlatformKey)
		return err
	}
	platform.EmitActionBarStatus("")
	return nil
}
