package app

import (
	"strings"

	"XinSteamSwitcher/internal/accounttags"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/stats"
	"XinSteamSwitcher/internal/steam"
)

// RegisterStartupAccountCounts wires Steam account and tag totals for GetStartup skeleton hints.
func RegisterStartupAccountCounts() {
	platform.SetStartupCountResolver(resolveStartupCounts)
}

// resolveStartupCounts gathers the Steam account and tag totals GetStartup
// shows as skeleton hints. Steam is the only platform; any other name a
// caller passes is ignored rather than counted.
func resolveStartupCounts(platformNames []string, statsEnabled bool) (map[string]int, map[string]platform.PlatformTagCountInfo) {
	accounts := make(map[string]int, 1)
	tagCounts := make(map[string]platform.PlatformTagCountInfo, 1)
	if security.AppLocked() {
		return accounts, tagCounts
	}
	for _, name := range platformNames {
		if !strings.EqualFold(strings.TrimSpace(name), steam.PlatformKey) {
			continue
		}
		accounts[steam.PlatformKey], tagCounts[steam.PlatformKey] = resolveSteamCounts(statsEnabled)
		break
	}
	return accounts, tagCounts
}

func resolveSteamCounts(statsEnabled bool) (int, platform.PlatformTagCountInfo) {
	accountCount := 0
	if count, ok := stats.LookupPlatformAccountCount(steam.PlatformKey); statsEnabled && ok {
		accountCount = count
	} else {
		accountCount = steam.CountSavedAccounts()
	}

	var tags platform.PlatformTagCountInfo
	if defs, err := accounttags.NewService().ListTagDefinitions(steam.PlatformKey); err == nil {
		tags.TagCount = len(defs)
	}
	if byAccount, err := accounttags.BuildAccountTagMap(steam.PlatformKey); err == nil {
		tags.TaggedAccountCount = len(byAccount)
	}
	return accountCount, tags
}
