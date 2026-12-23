// Package settingsfile resolves XinSteamSwitcher.settings.json locations without importing platform.
package settingsfile

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// FileName is the app-wide settings JSON filename.
	FileName = "XinSteamSwitcher.settings.json"
	// UserDataDirName is the folder that holds per-user app data.
	UserDataDirName = "XinSteamSwitcher"
	// LegacyFileName and LegacyUserDataDirName are the pre-rename (TcNo
	// Account Switcher) names. They are recognised only so existing data
	// can be migrated/fallen back to; new writes always use the names above
	// and legacy data is never deleted automatically.
	LegacyFileName        = "TcNo-Acc-Switcher.settings.json"
	LegacyUserDataDirName = "TcNo Account Switcher"
	// BootstrapDirName is the per-user folder beside the default user-data
	// folder that holds the settings file when user data lives at a custom
	// location, plus the user-data-move pending marker. It must sit outside
	// every user-data folder: a marker/settings file inside the folder being
	// moved away from would be deleted with it, and the old home beside the
	// exe is not writable for an unelevated Program Files install.
	BootstrapDirName = "XinSteamSwitcher-bootstrap"
)

// BootstrapDir returns the per-user bootstrap folder (see BootstrapDirName).
func BootstrapDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, BootstrapDirName), nil
}

// PortableUserDataDir returns {exeDir}/XinSteamSwitcher/.
func PortableUserDataDir(exeDir string) string {
	return filepath.Join(filepath.Clean(exeDir), UserDataDirName)
}

// DefaultUserDataDir returns the default install location (%AppData%/XinSteamSwitcher).
func DefaultUserDataDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, UserDataDirName), nil
}

// LegacyPortableUserDataDir returns {exeDir}/TcNo Account Switcher/ (pre-rename portable folder).
func LegacyPortableUserDataDir(exeDir string) string {
	return filepath.Join(filepath.Clean(exeDir), LegacyUserDataDirName)
}

// LegacyDefaultUserDataDir returns the pre-rename default folder (%AppData%/TcNo Account Switcher).
func LegacyDefaultUserDataDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, LegacyUserDataDirName), nil
}

// DefaultSearchDirs returns the default user data folders checked on launch:
// new portable, legacy portable, new AppData, legacy AppData.
func DefaultSearchDirs(exeDir string) []string {
	dirs := []string{PortableUserDataDir(exeDir), LegacyPortableUserDataDir(exeDir)}
	if appData, err := DefaultUserDataDir(); err == nil {
		dirs = append(dirs, appData)
	}
	if legacy, err := LegacyDefaultUserDataDir(); err == nil {
		dirs = append(dirs, legacy)
	}
	return dirs
}

// Discover finds an existing settings file. The per-user bootstrap folder
// is checked first: its presence means user data lives at a custom
// location and it holds the authoritative settings, so a stale (or
// corrupt) file left in a portable/AppData folder must never shadow it -
// loading the stale file used to overwrite the healthy custom settings
// and strand the custom folder. Moving back to a default location
// removes the bootstrap file on save, so it cannot go stale that way.
// Then the new portable folder, legacy portable, new/legacy AppData, and
// finally the exe dir (where older builds kept the custom-location
// settings file; it is migrated to the bootstrap folder on load). In each
// folder the new settings filename wins over the legacy one.
func Discover(exeDir string) (path string, ok bool) {
	exeDir = filepath.Clean(exeDir)
	if bootstrap, err := BootstrapDir(); err == nil {
		if p, found := fileInDir(bootstrap); found {
			return p, true
		}
	}
	for _, dir := range DefaultSearchDirs(exeDir) {
		if p, found := fileInDir(dir); found {
			return p, true
		}
	}
	return fileInDir(exeDir)
}

// DiscoverAll returns every existing settings file in Discover's
// priority order, de-duplicated. Recovery uses it to find a valid
// canonical file behind a corrupt higher-priority one instead of
// overwriting that valid file with defaults (audit5 High7).
func DiscoverAll(exeDir string) []string {
	exeDir = filepath.Clean(exeDir)
	var dirs []string
	if bootstrap, err := BootstrapDir(); err == nil {
		dirs = append(dirs, bootstrap)
	}
	dirs = append(dirs, DefaultSearchDirs(exeDir)...)
	dirs = append(dirs, exeDir)
	seen := map[string]bool{}
	var out []string
	for _, dir := range dirs {
		for _, name := range []string{FileName, LegacyFileName} {
			p := filepath.Join(filepath.Clean(dir), name)
			key := strings.ToLower(p)
			if seen[key] {
				continue
			}
			seen[key] = true
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				out = append(out, p)
			}
		}
	}
	return out
}

func fileInDir(dir string) (string, bool) {
	for _, name := range []string{FileName, LegacyFileName} {
		p := filepath.Join(filepath.Clean(dir), name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

// IsLegacySettingsPath reports whether path is a pre-rename settings file
// (legacy filename or inside a legacy user-data folder). Such files are
// migration sources and must never be deleted automatically.
func IsLegacySettingsPath(path string) bool {
	if strings.EqualFold(filepath.Base(path), LegacyFileName) {
		return true
	}
	return strings.EqualFold(filepath.Base(filepath.Dir(path)), LegacyUserDataDirName)
}

// IsDefaultUserDataDir reports whether dir is a portable or default AppData user data folder, new or legacy.
func IsDefaultUserDataDir(dir, exeDir string) bool {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "" {
		return false
	}
	if strings.EqualFold(dir, PortableUserDataDir(exeDir)) ||
		strings.EqualFold(dir, LegacyPortableUserDataDir(exeDir)) {
		return true
	}
	if appData, err := DefaultUserDataDir(); err == nil {
		if strings.EqualFold(dir, filepath.Clean(appData)) {
			return true
		}
	}
	if legacy, err := LegacyDefaultUserDataDir(); err == nil {
		if strings.EqualFold(dir, filepath.Clean(legacy)) {
			return true
		}
	}
	return false
}
