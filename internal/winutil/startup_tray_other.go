//go:build !windows

package winutil

const RunValueNameStartupTray = "XinSteamSwitcher"

// LegacyRunValueNameStartupTray is the pre-rename Run value name (Windows).
const LegacyRunValueNameStartupTray = "TcNoAccSwitcher"

func RunAtStartupTrayCommand(exePath string) string { return "" }

func SetRunAtStartupTray(exePath string, enabled bool) error { return nil }

// ClearLegacyRunEntries is a no-op outside Windows.
func ClearLegacyRunEntries() {}
