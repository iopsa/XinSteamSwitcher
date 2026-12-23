//go:build !windows

package winutil

const RunValueNameStartupTray = "XinSteamSwitcher"

// LegacyRunValueNameStartupTray is the pre-rename Run value name (Windows).
const LegacyRunValueNameStartupTray = "TcNoAccSwitcher"

func RunAtStartupTrayCommand(exePath string) string { return "" }

func SetRunAtStartupTray(exePath string, enabled, force bool) error { return nil }

// RunEntryOwnedByOther is always false outside Windows.
func RunEntryOwnedByOther(exePath string) bool { return false }

// ClearLegacyRunEntries is a no-op outside Windows.
func ClearLegacyRunEntries() {}

// StartupTrayTaskOwnedByOther is always false outside Windows.
func StartupTrayTaskOwnedByOther(exePath string) (bool, error) { return false, nil }
