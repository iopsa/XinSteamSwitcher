package platform

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"XinSteamSwitcher/internal/fsutil"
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
		data, err := fsutil.ReadFileLimit(legacyPath, maxSettingsBytes)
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
		if _, statErr := os.Stat(path); statErr == nil {
			// A settings file already sits at the canonical location;
			// legacy seeding must never overwrite it.
			continue
		}
		if err := atomicWriteBytes(path, encoded, 0o600); err != nil {
			return AppSettings{}, "", false, err
		}
		return settings, path, true, nil
	}
	return AppSettings{}, "", false, nil
}

// applyStatsInstallerPreference consumes the legacy installer markers
// (SendAnonymousStats.yes/.no). Statistics are local-only now, so the
// markers only seed local collection on/off; nothing is ever sent.
// settingsExisted reports whether a settings file was already on disk.
// Installer markers are a first-install seed: on an upgrade they must not
// override choices the user has since made in the app (the offline
// checkbox, left unchecked on upgrade, used to write OfflineMode.no and
// silently turn offline mode back off).
func applyStatsInstallerPreference(settings *AppSettings, settingsExisted bool) (bool, error) {
	if settingsExisted {
		// Current installers write no stats markers; any present are
		// stale leftovers. Report changed so they are cleared.
		yes, _ := installerMarkerPresent("SendAnonymousStats.yes")
		no, _ := installerMarkerPresent("SendAnonymousStats.no")
		return yes || no, nil
	}
	if no, _ := installerMarkerPresent("SendAnonymousStats.no"); no {
		settings.StatsEnabled = false
		return true, nil
	}
	if yes, _ := installerMarkerPresent("SendAnonymousStats.yes"); yes {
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

// installerMarkerPath validates one marker location. The ProgramData
// folder is world-creatable: a low-privilege user can pre-create
// %ProgramData%\XinSteamSwitcher as a junction to somewhere else
// (junction squat), and the elevated installer - or this app
// clearing markers - would then write/delete through it. A marker
// directory or file that is a link is therefore never read, honoured
// or deleted through (audit6 Medium).
func installerMarkerPath(dir, name string) (string, bool) {
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return "", false
	}
	if linked, err := fsutil.IsLinkOrReparse(dir); err != nil || linked {
		return "", false
	}
	path := filepath.Join(dir, name)
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return "", false
	}
	if linked, err := fsutil.IsLinkOrReparse(path); err == nil && linked {
		return "", false
	}
	return path, true
}

// installerMarkerContent returns the marker's contents (its token) and
// whether it exists in any marker folder.
func installerMarkerContent(name string) (string, bool, error) {
	for _, dir := range installerMarkerDirs() {
		path, ok := installerMarkerPath(dir, name)
		if !ok {
			continue
		}
		data, err := fsutil.ReadFileLimit(path, 1024)
		if err == nil {
			return string(data), true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", false, err
		}
	}
	return "", false, nil
}

func installerMarkerPresent(name string) (bool, error) {
	for _, dir := range installerMarkerDirs() {
		path, ok := installerMarkerPath(dir, name)
		if !ok {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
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
			if path, ok := installerMarkerPath(dir, name); ok {
				_ = os.Remove(path)
			}
		}
	}
}

// applyOfflineInstallerPreference consumes the installer's OfflineMode
// markers. The installer checkbox used to write them where nothing read
// them, so the choice silently did nothing.
//
// A marker must never lock startup or force offline mode forever
// (audit5 Medium): read errors are logged and ignored, an empty-token
// legacy marker is recorded with a sentinel so an undeletable copy
// applies exactly once, and a token that is not the installer's
// timestamp shape is ignored rather than honoured.
func applyOfflineInstallerPreference(settings *AppSettings, settingsExisted bool) (bool, error) {
	if token, yes, err := installerMarkerContent("OfflineMode.yes"); err != nil {
		log.Printf("installer offline marker unreadable, ignoring it: %v", err)
	} else if yes {
		token = strings.TrimSpace(token)
		if token == "" {
			token = "legacy-empty"
		}
		if !validInstallerMarkerToken(token) {
			log.Printf("installer offline marker has an invalid token, ignoring it")
			return true, nil // report changed so the marker is cleared
		}
		if token == settings.InstallerOfflineMarker {
			// Already applied for this user; the marker may be
			// undeletable in ProgramData, and re-applying would undo
			// the user turning offline mode off in the app.
			return false, nil
		}
		// An explicitly checked box is a choice made in this install.
		settings.OfflineMode = true
		settings.InstallerOfflineMarker = token
		return true, nil
	}
	if no, err := installerMarkerPresent("OfflineMode.no"); err != nil {
		log.Printf("installer offline marker unreadable, ignoring it: %v", err)
	} else if no {
		if settingsExisted {
			// Unchecked-on-upgrade (or a stale marker): keep the user's
			// in-app choice. Still report changed so the marker clears.
			return true, nil
		}
		settings.OfflineMode = false
		return true, nil
	}
	return false, nil
}

// validInstallerMarkerToken accepts the installer's timestamp token
// (YYYYMMDDHHMMSS, optionally with a suffix) and the empty-marker
// sentinel. Anything else was not written by the installer.
func validInstallerMarkerToken(token string) bool {
	if token == "legacy-empty" {
		return true
	}
	if len(token) < 14 || len(token) > 32 {
		return false
	}
	for _, r := range token[:14] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func clearOfflineInstallerPreference() {
	clearInstallerMarkers("OfflineMode.yes", "OfflineMode.no")
}

func clearStatsInstallerPreference() {
	clearInstallerMarkers("SendAnonymousStats.no", "SendAnonymousStats.yes")
}
