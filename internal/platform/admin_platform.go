package platform

import (
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/swapgate"
	"strings"

	"XinSteamSwitcher/internal/winutil"
)

// Must match steam.steamKillNames. No Steam Client Service entry:
// switching accounts must not require administrator rights to stop it.
var steamKillNamesForAdmin = []string{
	"steam.exe",
	"steamwebhelper.exe",
	"GameOverlayUI.exe",
}

type AdminCheckResult struct {
	NeedsAdmin bool   `json:"needsAdmin"`
	Blocker    string `json:"blocker,omitempty"`
}

func (p *PlatformService) CheckAdminForPlatform(platformKey string) (AdminCheckResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := RequireSteamPlatform(platformKey); err != nil {
		return AdminCheckResult{}, err
	}
	ps, err := LoadPlatformSettings(SteamPlatformName)
	if err != nil {
		return AdminCheckResult{}, err
	}
	method := winutil.ClosingMethod(strings.TrimSpace(ps.ClosingMethod))
	if method == "" {
		method = winutil.ClosingCombined
	}
	blocker, ok := winutil.CanKillProcesses(steamKillNamesForAdmin, method)
	if !ok {
		return AdminCheckResult{NeedsAdmin: true, Blocker: blocker}, nil
	}
	return AdminCheckResult{}, nil
}

// RestartAsAdmin re-execs elevated with args and exits; main should register winutil.RegisterSingletonReleaser first.
func (p *PlatformService) RestartAsAdmin(args []string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	_ = p // satisfy staticcheck if receiver unused in future
	// Restarting exits this process: doing it mid-swap cut the swap
	// between closing Steam and relaunching it. Claim the gate (which
	// waits for any swap in flight and blocks new ones) and hold it
	// across the exit; released only if the restart itself fails.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return gateErr
	}
	defer releaseSwap()
	return winutil.RestartElevated(args)
}
