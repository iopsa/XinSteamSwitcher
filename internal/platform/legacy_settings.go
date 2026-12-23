package platform

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"XinSteamSwitcher/internal/settingsfile"
)

const legacyWindowSettingsFileName = "WindowSettings.json"

// legacyWindowSettings is the pre-v4 WindowSettings.json. Only the stats
// preferences carry over; its platform lists named platforms this build no
// longer supports, and settings normalization forces Steam-only anyway.
type legacyWindowSettings struct {
	CollectStats *bool `json:"CollectStats"`
}

func migrateLegacyWindowSettings(exeDir string) (AppSettings, string, bool, error) {
	for _, dir := range settingsfile.DefaultSearchDirs(exeDir) {
		legacyPath := filepath.Join(dir, legacyWindowSettingsFileName)
		data, err := os.ReadFile(legacyPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return AppSettings{}, "", false, err
		}

		var legacy legacyWindowSettings
		if err := json.Unmarshal(data, &legacy); err != nil {
			return AppSettings{}, "", false, err
		}

		settings := defaultSettings()
		if legacy.CollectStats != nil {
			settings.StatsEnabled = *legacy.CollectStats
		}

		path, err := resolveSettingsSavePath(exeDir, settings)
		if err != nil {
			return AppSettings{}, "", false, err
		}
		encoded, err := json.MarshalIndent(settings, "", "  ")
		if err != nil {
			return AppSettings{}, "", false, err
		}
		if err := atomicWriteBytes(path, encoded, 0o644); err != nil {
			return AppSettings{}, "", false, err
		}
		return settings, path, true, nil
	}
	return AppSettings{}, "", false, nil
}

// applyStatsInstallerPreference consumes the legacy installer markers
// (SendAnonymousStats.yes/.no). Statistics are local-only now, so the
// markers only seed local collection on/off; nothing is ever sent.
func applyStatsInstallerPreference(settings *AppSettings) (bool, error) {
	if no, err := installerMarkerPresent("SendAnonymousStats.no"); err != nil {
		return false, err
	} else if no {
		settings.StatsEnabled = false
		return true, nil
	}
	if yes, err := installerMarkerPresent("SendAnonymousStats.yes"); err != nil {
		return false, err
	} else if yes {
		settings.StatsEnabled = true
		return true, nil
	}
	return false, nil
}

// installerMarkerDirs lists where an installer may have left its one-shot
// preference markers: the per-user data folder, plus the all-users folder
// older installers wrote to because they ran with SetShellVarContext all
// ($AppData then means C:\\ProgramData, which this app never reads as user
// data). Markers are consumed once and removed.
func installerMarkerDirs() []string {
	var dirs []string
	if dir, err := DefaultUserDataDir(); err == nil {
		dirs = append(dirs, dir)
	}
	if runtime.GOOS == "windows" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			dirs = append(dirs, filepath.Join(pd, UserDataDirName))
		}
	}
	return dirs
}

func installerMarkerPresent(name string) (bool, error) {
	for _, dir := range installerMarkerDirs() {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func clearInstallerMarkers(names ...string) {
	for _, dir := range installerMarkerDirs() {
		for _, name := range names {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// applyOfflineInstallerPreference consumes the installer's OfflineMode
// markers. The installer checkbox used to write them where nothing read
// them, so the choice silently did nothing.
func applyOfflineInstallerPreference(settings *AppSettings) (bool, error) {
	if yes, err := installerMarkerPresent("OfflineMode.yes"); err != nil {
		return false, err
	} else if yes {
		settings.OfflineMode = true
		return true, nil
	}
	if no, err := installerMarkerPresent("OfflineMode.no"); err != nil {
		return false, err
	} else if no {
		settings.OfflineMode = false
		return true, nil
	}
	return false, nil
}

func clearOfflineInstallerPreference() {
	clearInstallerMarkers("OfflineMode.yes", "OfflineMode.no")
}

func clearStatsInstallerPreference() {
	clearInstallerMarkers("SendAnonymousStats.no", "SendAnonymousStats.yes")
}
