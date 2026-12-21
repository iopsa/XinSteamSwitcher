package api

import "strings"

// UserAgent identifies XinSteamSwitcher on the few third-party requests it
// still makes (for example the Steam server picker and Steam store app-name
// lookups). XinSteamSwitcher contacts no third-party telemetry endpoints: the stats,
// crash-report, feedback, stability-rating, version-check, app-name mirror,
// CS2 stats, and Crowdin endpoints were all removed.
func UserAgent(version string) string {
	return "XinSteamSwitcher/" + strings.TrimSpace(version)
}
