package platform

import (
	"XinSteamSwitcher/internal/security"
	"strings"

	"XinSteamSwitcher/internal/winutil"
)

// Must match steam.steamKillNames.
var steamKillNamesForAdmin = []string{
	"steam.exe",
	"SERVICE:Steam Client Service",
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
	return winutil.RestartElevated(args)
}
