package platform

import (
	"fmt"
	"strings"
)

// SteamPlatformName is the only platform this build supports. Catalogs,
// settings and service calls naming anything else are filtered out or
// rejected rather than honoured.
const SteamPlatformName = "Steam"

// IsSteamPlatformKey reports whether platformKey names Steam, in any casing.
func IsSteamPlatformKey(platformKey string) bool {
	return strings.EqualFold(strings.TrimSpace(platformKey), SteamPlatformName)
}

// RequireSteamPlatform returns a clear error for an empty or non-Steam
// platform key, so a stale frontend or shortcut naming a removed platform
// fails loudly instead of acting on the wrong account store.
func RequireSteamPlatform(platformKey string) error {
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return fmt.Errorf("empty platform: only %s is supported", SteamPlatformName)
	}
	if !IsSteamPlatformKey(platformKey) {
		return fmt.Errorf("unsupported platform %q: only %s is supported", platformKey, SteamPlatformName)
	}
	return nil
}
