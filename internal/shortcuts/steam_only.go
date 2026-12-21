package shortcuts

import "XinSteamSwitcher/internal/platform"

// requireSteam rejects any platform but Steam and returns the canonical key.
// Shortcuts are Steam account/platform shortcuts only; a stale caller naming a
// removed platform gets a clear error instead of a shortcut into a dead
// account store.
func requireSteam(platformKey string) (string, error) {
	if err := platform.RequireSteamPlatform(platformKey); err != nil {
		return "", err
	}
	return platform.SteamPlatformName, nil
}
