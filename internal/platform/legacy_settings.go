package platform

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"XinSteamSwitcher/internal/settingsfile"
)

const legacyWindowSettingsFileName = "WindowSettings.json"

// legacyWindowSettings is the pre-v4 WindowSettings.json. Only the stats
// preferences carry over; its platform lists named platforms this build no
// longer supports, and settings normalization forces Steam-only anyway.
type legacyWindowSettings struct {
	CollectStats        *bool `json:"CollectStats"`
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
	dir, err := DefaultUserDataDir()
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(filepath.Join(dir, "SendAnonymousStats.no")); err == nil {
		settings.StatsEnabled = false
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if _, err := os.Stat(filepath.Join(dir, "SendAnonymousStats.yes")); err == nil {
		settings.StatsEnabled = true
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return false, nil
}

func clearStatsInstallerPreference() {
	dir, err := DefaultUserDataDir()
	if err != nil {
		return
	}
	_ = os.Remove(filepath.Join(dir, "SendAnonymousStats.no"))
	_ = os.Remove(filepath.Join(dir, "SendAnonymousStats.yes"))
}
