package platform

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/settingsfile"
)

const settingsFileName = settingsfile.FileName

// maxSettingsBytes bounds a settings read: the file is a few KB of
// JSON, and an unbounded read of a planted multi-GB (or FIFO) file
// hung/OOMed startup before parsing could reject it (audit6).
const maxSettingsBytes = 8 << 20

// AppSettings is stored as indented JSON in the user data folder (default
// locations) or in the per-user bootstrap folder when user data is custom.
// It used to sit next to the executable for custom locations, which an
// unelevated Program Files install cannot write.
type AppSettings struct {
	Version int `json:"version"`

	Theme string `json:"theme,omitempty"`

	// Zero selects automatic handheld scaling; other values are window zoom factors.
	InterfaceScale float64 `json:"interfaceScale,omitempty"`

	// ControllerSupportEnabled controls app-wide gamepad polling.
	// Stored without omitempty so false round-trips: omitted key plus normalize defaults would otherwise force true on load.
	ControllerSupportEnabled bool `json:"controllerSupportEnabled"`

	CommandPaletteHotkey string `json:"commandPaletteHotkey,omitempty"`

	PlatformExePaths map[string]string `json:"platformExePaths,omitempty"`

	PlatformsJSONPath string `json:"platformsJsonPath,omitempty"`

	// UserDataPath is the absolute path to the XinSteamSwitcher user data folder.
	UserDataPath string `json:"userDataPath,omitempty"`

	// ProtocolEnabled registers the xss:// URL scheme on Windows when true.
	ProtocolEnabled bool `json:"protocolEnabled,omitempty"`

	// OfflineMode blocks this app's own outbound HTTP (avatars, Steam APIs,
	// etc.) when true. It does not stop the Steam client itself.
	OfflineMode bool `json:"offlineMode,omitempty"`

	// InstallerOfflineMarker records the token of the installer's
	// OfflineMode marker already applied for this user. The marker lives
	// in ProgramData (the installer runs elevated, possibly as a
	// different admin account, so a per-user marker landed in the wrong
	// profile) and the app may be unable to delete it there; the token
	// is what stops it re-applying on every launch.
	InstallerOfflineMarker string `json:"installerOfflineMarker,omitempty"`

	// ExitToTray keeps the app running when the main window is closed; the window is hidden instead.
	ExitToTray bool `json:"exitToTray,omitempty"`

	// MinimizeOnSwitch hides the main window after a successful account switch (when launch succeeds if AutoStart is on).
	MinimizeOnSwitch bool `json:"minimizeOnSwitch,omitempty"`

	// StartTrayWithWindows registers Windows startup with the -tray flag (Tray-only launch).
	StartTrayWithWindows bool `json:"startTrayWithWindows,omitempty"`

	// AlwaysRunAsAdmin re-launches the app elevated on startup when it is not already.
	AlwaysRunAsAdmin bool `json:"alwaysRunAsAdmin,omitempty"`

	// AddToSteam keeps the app in Steam's non-Steam game list, so it can be
	// launched from Big Picture and Game Mode.
	AddToSteam bool `json:"addToSteam,omitempty"`

	// AddToSteamManaged records that the toggle above has been on at least once,
	// which is what licenses the background pass to touch Steam's shortcut files.
	// It is never cleared: turning the option back off is exactly when the pass
	// still has to run, to remove the entry from the accounts it is still in.
	AddToSteamManaged bool `json:"addToSteamManaged,omitempty"`

	StartProgramCentered bool `json:"startProgramCentered,omitempty"`

	// WindowWidth and WindowHeight are the main window's last un-maximised size,
	// in device-independent pixels. Either being zero means no size has been
	// recorded yet, and WindowX/WindowY are not read: a stored 0 is a real
	// coordinate, so the size is what says whether a placement exists at all.
	WindowWidth  int `json:"windowWidth,omitempty"`
	WindowHeight int `json:"windowHeight,omitempty"`
	WindowX      int `json:"windowX,omitempty"`
	WindowY      int `json:"windowY,omitempty"`

	// WindowMaximised reopens the main window maximised, over the restored size
	// above so that un-maximising still lands on the size the user chose.
	WindowMaximised bool `json:"windowMaximised,omitempty"`

	// StreamerMode censors account identifiers and profile images unconditionally.
	StreamerMode bool `json:"streamerMode,omitempty"`

	// AutoStreamerMode turns censoring on for as long as broadcasting software is
	// running, without touching the StreamerMode override.
	AutoStreamerMode bool `json:"autoStreamerMode,omitempty"`

	// HideFromScreenshots excludes the app's windows from screen capture for as
	// long as it is on, the way the Steam Guard windows always are.
	HideFromScreenshots bool `json:"hideFromScreenshots,omitempty"`

	// StatsEnabled toggles local statistics collection. Statistics never
	// leave this device; there is no sharing/upload option.
	// Stored without omitempty so an explicit opt-out survives a restart.
	StatsEnabled bool `json:"statsEnabled"`

	// AppBgImage is the filename (under wwwroot/backgrounds/) of the app-wide background image.
	AppBgImage string `json:"appBgImage,omitempty"`

	// AppBgOpacity is the opacity of the app-wide background (0.0–1.0).
	// A pointer so an explicit 0 round-trips: nil means unset (default 0.6),
	// while a stored 0 is a choice the user made on the slider.
	AppBgOpacity *float64 `json:"appBgOpacity,omitempty"`

	// AppBgBlur is the blur radius in px for the app-wide background. 0 means use default (4.0).
	AppBgBlur float64 `json:"appBgBlur,omitempty"`

	AppBgAlignment string `json:"appBgAlignment,omitempty"`

	AppBgFit string `json:"appBgFit,omitempty"`

	// AppBgLuma caches how bright AppBgImage is, measured once when the image is
	// set. Cached rather than recomputed on launch because decoding a 4K photo to
	// answer "is this dark?" on every start would be wasteful.
	AppBgLuma BackgroundLuma `json:"appBgLuma,omitempty"`

	// PlatformBgs stores per-platform background image settings keyed by platform name.
	PlatformBgs map[string]PlatformBgSettings `json:"platformBgs,omitempty"`
}

// PlatformBgSettings holds background image configuration for a single platform.
type PlatformBgSettings struct {
	// Image is the filename (under wwwroot/backgrounds/) of the platform background.
	Image string `json:"image,omitempty"`
	// Opacity is the opacity (0.0–1.0). A pointer so an explicit 0
	// round-trips: nil means unset (default 0.6).
	Opacity *float64 `json:"opacity,omitempty"`
	// Blur is the blur radius in px. 0 means use default (4.0).
	Blur      float64 `json:"blur,omitempty"`
	Alignment string  `json:"alignment,omitempty"`
	Fit       string  `json:"fit,omitempty"`
	// Luma caches how bright Image is, measured once when the image is set.
	Luma BackgroundLuma `json:"luma,omitempty"`
}

// AppBackgroundInfo is returned to the frontend with background image state.
type AppBackgroundInfo struct {
	HasImage  bool    `json:"hasImage"`
	ImageURL  string  `json:"imageUrl"`
	Opacity   float64 `json:"opacity"`
	Blur      float64 `json:"blur"`
	Alignment string  `json:"alignment"`
	Fit       string  `json:"fit"`
	// Luma is unset (Measured false) for backgrounds chosen before the app started
	// measuring them; the frontend samples those on a canvas instead.
	Luma BackgroundLuma `json:"luma"`
}

func defaultSettings() AppSettings {
	return AppSettings{
		Version:                  1,
		PlatformExePaths:         map[string]string{},
		StatsEnabled:             true,
		ControllerSupportEnabled: true,
		CommandPaletteHotkey:     "Ctrl+K",
		AppBgAlignment:           defaultBgAlignment,
		AppBgFit:                 defaultBgFit,
	}
}

// normalizeAppSettingsShape enforces what has to hold of any settings value,
// whatever produced it: a version, a map rather than nil, values
// inside the set their field allows, and the interlocks between related fields.
// It applies no defaults, so it is safe to run on settings heading out to disk
// as well as on ones read in.
func normalizeAppSettingsShape(s *AppSettings) {
	if s == nil {
		return
	}
	if s.Version == 0 {
		s.Version = 1
	}
	if !validInterfaceScale(s.InterfaceScale) {
		s.InterfaceScale = 0
	}
	// Steam-only invariants: whatever an older or hand-edited settings file
	// says, Steam is the one platform. Keys for removed platforms
	// (discordRpc, prereleaseUpdates, platformOrder, disabledPlatforms,
	// knownPlatforms, ...) are unknown JSON fields and are ignored on load,
	// then dropped on the next save. The same applies to the removed
	// telemetry keys (statsShare, crashReportAutoSubmit): old files still
	// load, nothing is ever sent. The removed accent-picker keys
	// (themeAccentPreset, themeAccentCustom) are the same: ignored on
	// load, dropped on save via removedSettingsKeys.
	s.PlatformExePaths = steamOnlyStringMap(s.PlatformExePaths)
	if len(s.PlatformBgs) > 0 {
		bgs := make(map[string]PlatformBgSettings, 1)
		for key, background := range s.PlatformBgs {
			if IsSteamPlatformKey(key) {
				bgs[SteamPlatformName] = background
			}
		}
		s.PlatformBgs = bgs
	}
	s.AppBgAlignment = normalizeBackgroundAlignment(s.AppBgAlignment)
	s.AppBgFit = normalizeBackgroundFit(s.AppBgFit)
	for key, background := range s.PlatformBgs {
		background.Alignment = normalizeBackgroundAlignment(background.Alignment)
		background.Fit = normalizeBackgroundFit(background.Fit)
		s.PlatformBgs[key] = background
	}
	s.CommandPaletteHotkey = normalizeCommandPaletteHotkey(s.CommandPaletteHotkey)
}

// steamOnlyStringMap keeps only the Steam entry of a per-platform map,
// canonicalising its key. The result is never nil.
func steamOnlyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, 1)
	for key, value := range in {
		if IsSteamPlatformKey(key) {
			out[SteamPlatformName] = value
		}
	}
	return out
}

// normalizeAppSettingsDefaults turns on the settings that default to on for a
// file written before they existed, then applies the shape rules.
//
// raw is the decoded JSON object, consulted only to tell a key that was absent
// from one the user explicitly set to false. Only call this on settings read
// from disk: for a struct that never came from JSON every key reads as absent,
// and every setting that defaults to on is turned back on.
func normalizeAppSettingsDefaults(s *AppSettings, raw map[string]json.RawMessage) {
	if s == nil {
		return
	}
	if _, ok := raw["statsEnabled"]; !ok {
		s.StatsEnabled = true
	}
	// A file from before the flag existed, with the option already on, is a user
	// who has turned it on - which is what the flag records.
	if _, ok := raw["addToSteamManaged"]; !ok {
		s.AddToSteamManaged = s.AddToSteam
	}
	if _, ok := raw["controllerSupportEnabled"]; !ok {
		s.ControllerSupportEnabled = true
	}
	normalizeAppSettingsShape(s)
}

func resolveSettingsSavePath(exeDir string, s AppSettings) (string, error) {
	userDataDir, err := ResolveUserDataDir(exeDir, s)
	if err != nil {
		return "", err
	}
	if settingsfile.IsDefaultUserDataDir(userDataDir, exeDir) {
		if err := os.MkdirAll(userDataDir, 0o700); err != nil {
			return "", err
		}
		return filepath.Join(userDataDir, settingsFileName), nil
	}
	bootstrap, err := settingsfile.BootstrapDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(bootstrap, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(bootstrap, settingsFileName), nil
}

// LoadAppSettings reads XinSteamSwitcher.settings.json from the resolved location.
func LoadAppSettings(exeDir string) (AppSettings, error) {
	return loadSettings(exeDir)
}

// SaveAppSettings writes XinSteamSwitcher.settings.json atomically.
func SaveAppSettings(exeDir string, s AppSettings) error {
	return saveSettingsAtomic(exeDir, s)
}

var (
	settingsCache struct {
		mu       sync.RWMutex
		exeDir   string
		path     string
		settings AppSettings
		loaded   bool
	}
)

// cloneAppSettings deep-copies the reference fields so a caller mutating a
// loaded snapshot cannot race or poison the cached value.
func cloneAppSettings(s AppSettings) AppSettings {
	if s.PlatformExePaths != nil {
		m := make(map[string]string, len(s.PlatformExePaths))
		for k, v := range s.PlatformExePaths {
			m[k] = v
		}
		s.PlatformExePaths = m
	}
	if s.PlatformBgs != nil {
		m := make(map[string]PlatformBgSettings, len(s.PlatformBgs))
		for k, v := range s.PlatformBgs {
			m[k] = v
		}
		s.PlatformBgs = m
	}
	if s.AppBgOpacity != nil {
		v := *s.AppBgOpacity
		s.AppBgOpacity = &v
	}
	return s
}

// QuarantineCorruptSettingsFile moves an unparseable settings file aside
// (never deletes it) so startup can proceed on defaults instead of the app
// refusing to start over one bad edit, with the original preserved for
// manual recovery. Returns the quarantine path.
func QuarantineCorruptSettingsFile(path string) (string, error) {
	dst := fmt.Sprintf("%s.corrupt-%s-%d.bak", path, time.Now().Format("20060102-150405"), time.Now().UnixNano()%1000000)
	if err := os.Rename(path, dst); err != nil {
		return "", err
	}
	log.Printf("settings file %q was corrupt and has been moved to %q; recovery will use a valid settings file if one exists", path, dst)
	return dst, nil
}

func loadSettingsFromDisk(exeDir string) (AppSettings, error) {
	s, _, err := loadSettingsFromDiskAt(exeDir)
	return s, err
}

func loadSettingsFromDiskAt(exeDir string) (AppSettings, string, error) {
	path, found := settingsfile.Discover(exeDir)
	if !found {
		if migrated, migratedPath, ok, err := migrateLegacyWindowSettings(exeDir); err != nil {
			// A corrupt or unwritable legacy file must not block
			// startup; it only ever seeded the stats toggle.
			log.Printf("legacy window settings migration failed, continuing with defaults: %v", err)
		} else if ok {
			return migrated, migratedPath, nil
		}
		return defaultSettings(), "", nil
	}
	data, err := fsutil.ReadFileLimit(path, maxSettingsBytes)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultSettings(), "", nil
		}
		// An unreadable settings file (permissions, a folder the user
		// cannot write) must not stop the app starting: run on defaults
		// in memory and leave the file alone. Saving later will surface
		// the real error where the user can act on it.
		if valid, validPath, ok := findValidSettings(exeDir, path); ok {
			log.Printf("settings file %q could not be read (%v); using valid settings at %q", path, err, validPath)
			return valid, validPath, nil
		}
		log.Printf("settings file %q could not be read, continuing with defaults: %v", path, err)
		return defaultSettings(), path, nil
	}
	var raw map[string]json.RawMessage
	var s AppSettings
	if err := json.Unmarshal(data, &raw); err != nil {
		return recoverCorruptSettings(exeDir, path, data, err)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return recoverCorruptSettings(exeDir, path, data, err)
	}
	normalizeAppSettingsDefaults(&s, raw)

	if bootstrap, bErr := settingsfile.BootstrapDir(); bErr == nil &&
		strings.EqualFold(filepath.Dir(path), filepath.Clean(bootstrap)) {
		// Bootstrap settings are authoritative (see settingsfile.Discover):
		// never migrate them onto, or replace them with, a stale file in a
		// default folder just because resolution currently points there.
		return s, path, nil
	}
	savePath, err := resolveSettingsSavePath(exeDir, s)
	if err != nil {
		// The canonical location cannot be prepared (unwritable folder):
		// the settings just parsed are still usable for this run.
		log.Printf("settings save location unavailable, continuing with loaded settings: %v", err)
		return s, path, nil
	}
	if savePath != path {
		if _, err := os.Stat(savePath); err == nil {
			// A settings file already sits at the canonical location.
			// The discovered file is a stale leftover; copying it over
			// the canonical one would roll back newer settings (and a
			// custom user-data path) with no way back. Load the
			// canonical file instead when it parses.
			if canonical, cErr := readSettingsFile(savePath); cErr == nil {
				return canonical, savePath, nil
			} else {
				log.Printf("settings at %q unusable (%v); keeping %q for this run", savePath, cErr, path)
				return s, path, nil
			}
		}
		if err := atomicWriteBytes(savePath, data, 0o600); err != nil {
			// Migration to the canonical location failed (read-only
			// exe folder, full disk): keep running on the loaded
			// settings instead of refusing to start.
			log.Printf("settings migration %q -> %q failed, continuing: %v", path, savePath, err)
			return s, path, nil
		}
		// A pre-rename settings file is a migration source: keep it. Other
		// superseded locations keep the old cleanup behaviour.
		if !settingsfile.IsLegacySettingsPath(path) {
			_ = os.Remove(path)
		}
		path = savePath
	}
	return s, path, nil
}

// readSettingsFile parses one settings file without any migration or
// recovery side effects.
func readSettingsFile(path string) (AppSettings, error) {
	data, err := fsutil.ReadFileLimit(path, maxSettingsBytes)
	if err != nil {
		return AppSettings{}, err
	}
	var raw map[string]json.RawMessage
	var s AppSettings
	if err := json.Unmarshal(data, &raw); err != nil {
		return AppSettings{}, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return AppSettings{}, err
	}
	normalizeAppSettingsDefaults(&s, raw)
	return s, nil
}

// loadSettingsReadOnly parses the discovered settings file with no
// migration, quarantine, or save side effects.
func loadSettingsReadOnly(exeDir string) (AppSettings, string) {
	path, found := settingsfile.Discover(exeDir)
	if !found {
		return defaultSettings(), ""
	}
	s, err := readSettingsFile(path)
	if err == nil {
		return s, path
	}
	if valid, validPath, ok := findValidSettings(exeDir, path); ok {
		return valid, validPath
	}
	recovered := defaultSettings()
	if data, rErr := fsutil.ReadFileLimit(path, maxSettingsBytes); rErr == nil {
		recovered.UserDataPath = salvageUserDataPath(data)
	}
	return recovered, path
}

var corruptUserDataPathRe = regexp.MustCompile(`"userDataPath"\s*:\s*("(?:\\.|[^"\\])*")`)

// salvageUserDataPath pulls the custom user-data path out of a settings
// file too corrupt to parse as JSON (truncated write, bad hand edit). It is
// the one field whose loss strands everything else: defaults resolve to
// AppData/portable and the custom folder, vault included, is orphaned.
func salvageUserDataPath(data []byte) string {
	m := corruptUserDataPathRe.FindSubmatch(data)
	if m == nil {
		return ""
	}
	p, err := strconv.Unquote(string(m[1]))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(p)
}

// findValidSettings returns the first parseable settings file other
// than excludePath, in discovery priority order.
func findValidSettings(exeDir, excludePath string) (AppSettings, string, bool) {
	for _, candidate := range settingsfile.DiscoverAll(exeDir) {
		if strings.EqualFold(filepath.Clean(candidate), filepath.Clean(excludePath)) {
			continue
		}
		if s, err := readSettingsFile(candidate); err == nil {
			return s, candidate, true
		}
	}
	return AppSettings{}, "", false
}

// recoverCorruptSettings quarantines a corrupt settings file and
// recovers without ever overwriting a valid canonical file (audit5
// High7: a corrupt bootstrap file used to make defaults resolve to the
// healthy portable/AppData location and persist over it). Order:
//  1. a valid settings file elsewhere wins and is used as-is;
//  2. only when nothing valid exists do defaults apply, carrying a
//     salvaged custom user-data path, and they are persisted only to a
//     location where no settings file currently sits.
func recoverCorruptSettings(exeDir, path string, data []byte, parseErr error) (AppSettings, string, error) {
	salvaged := salvageUserDataPath(data)
	quarantined := true
	if _, qErr := QuarantineCorruptSettingsFile(path); qErr != nil {
		// The corrupt file sits somewhere this process cannot write
		// (read-only portable folder, another user's AppData). Refusing
		// to start over it strands the user with no way in; leave the
		// file for manual repair and persist nothing over it. The save
		// guard in saveSettingsAtomicLocked keeps a later save from
		// destroying it either.
		quarantined = false
		log.Printf("settings file %q is corrupt (%v) and could not be moved aside (%v); continuing with recovered settings", path, parseErr, qErr)
	}
	if valid, validPath, ok := findValidSettings(exeDir, path); ok {
		if salvaged != "" && !strings.EqualFold(filepath.Clean(salvaged), filepath.Clean(valid.UserDataPath)) {
			// The corrupt file was the authoritative (bootstrap) one
			// and named a custom data folder the valid fallback does
			// not: keep that location, with the valid settings, and
			// persist the merge only where nothing sits yet (the
			// quarantined bootstrap slot), never over the valid file.
			merged := valid
			merged.UserDataPath = salvaged
			if savePath, err := resolveSettingsSavePath(exeDir, merged); err == nil {
				if _, statErr := os.Stat(savePath); os.IsNotExist(statErr) {
					if encoded, mErr := json.MarshalIndent(merged, "", "  "); mErr == nil {
						if wErr := atomicWriteBytes(savePath, encoded, 0o600); wErr == nil {
							return merged, savePath, nil
						}
					}
				}
			}
			return merged, validPath, nil
		}
		log.Printf("settings file %q was corrupt (%v); using valid settings at %q", path, parseErr, validPath)
		return valid, validPath, nil
	}
	s := defaultSettings()
	s.UserDataPath = salvaged
	if !quarantined {
		return s, path, nil
	}
	savePath, err := resolveSettingsSavePath(exeDir, s)
	if err != nil {
		return s, "", nil
	}
	if _, statErr := os.Stat(savePath); statErr == nil {
		// Something sits at the canonical location and it is not valid
		// (the valid case returned above): defaults must not persist
		// over it. Run on them in memory only.
		log.Printf("settings recovery: %q already exists and is not valid; not overwriting it with defaults", savePath)
		return s, "", nil
	}
	encoded, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return s, "", nil
	}
	if err := atomicWriteBytes(savePath, encoded, 0o600); err != nil {
		log.Printf("settings recovery: could not persist recovered settings to %q: %v", savePath, err)
		return s, "", nil
	}
	return s, savePath, nil
}

func loadSettings(exeDir string) (AppSettings, error) {
	settingsCache.mu.RLock()
	if settingsCache.loaded && settingsCache.exeDir == exeDir {
		s := cloneAppSettings(settingsCache.settings)
		settingsCache.mu.RUnlock()
		return s, nil
	}
	settingsCache.mu.RUnlock()

	settingsCache.mu.Lock()
	defer settingsCache.mu.Unlock()

	if settingsCache.loaded && settingsCache.exeDir == exeDir {
		return cloneAppSettings(settingsCache.settings), nil
	}

	s, path, err := loadSettingsFromDiskAt(exeDir)
	if err != nil {
		return s, err
	}
	settingsCache.exeDir = exeDir
	settingsCache.path = path
	settingsCache.settings = cloneAppSettings(s)
	settingsCache.loaded = true
	return s, nil
}

// settingsSaveMu serializes whole settings writes. Load-mutate-save cycles
// additionally hold PlatformService.mu (withSettingsWrite and friends), so
// two writers cannot interleave snapshots and drop each other's fields.
var settingsSaveMu sync.Mutex

// removedSettingsKeys are keys older builds wrote that nothing reads any
// more. They are dropped on save rather than preserved as unknown keys.
var removedSettingsKeys = map[string]bool{
	"discordRpc": true, "discordRpcShare": true, "prereleaseUpdates": true, "platformOrder": true,
	"disabledPlatforms": true, "knownPlatforms": true, "statsShare": true,
	"crashReportAutoSubmit": true, "language": true,
	"themeAccentPreset": true, "themeAccentCustom": true,
}

// mergeUnknownSettingsKeys carries keys this build does not know (written by
// a newer build, or a hand edit) through a save instead of silently
// deleting them. Known keys always come from the struct being saved.
func mergeUnknownSettingsKeys(path string, data []byte) []byte {
	existing, err := fsutil.ReadFileLimit(path, maxSettingsBytes)
	if err != nil || len(existing) == 0 {
		return data
	}
	var oldMap map[string]json.RawMessage
	if err := json.Unmarshal(existing, &oldMap); err != nil {
		// saveSettingsAtomicLocked quarantines a corrupt existing file
		// (or refuses the save) before this runs.
		return data
	}
	var newMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &newMap); err != nil {
		return data
	}
	changed := false
	for k, v := range oldMap {
		if _, known := newMap[k]; known || removedSettingsKeys[k] {
			continue
		}
		// A key the struct knows but omits when empty must stay omitted:
		// resurrecting it from the old file would undo clearing it.
		if appSettingsKnownKeys[k] {
			continue
		}
		newMap[k] = v
		changed = true
	}
	if !changed {
		return data
	}
	out, err := json.MarshalIndent(newMap, "", "  ")
	if err != nil {
		return data
	}
	return out
}

var appSettingsKnownKeys = func() map[string]bool {
	m := map[string]bool{}
	t := reflect.TypeOf(AppSettings{})
	for i := 0; i < t.NumField(); i++ {
		name := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			m[name] = true
		}
	}
	return m
}()

// UpdateAppSettings runs a load-mutate-save cycle under the settings lock,
// reading the current snapshot rather than a caller's stale copy, so two
// writers in different lock domains cannot drop each other's fields.
// mutate must not call SaveAppSettings/UpdateAppSettings.
func UpdateAppSettings(exeDir string, mutate func(*AppSettings) error) error {
	settingsSaveMu.Lock()
	defer settingsSaveMu.Unlock()
	s, err := loadSettings(exeDir)
	if err != nil {
		return err
	}
	if err := mutate(&s); err != nil {
		return err
	}
	return saveSettingsAtomicLocked(exeDir, s)
}

func saveSettingsAtomic(exeDir string, s AppSettings) error {
	settingsSaveMu.Lock()
	defer settingsSaveMu.Unlock()
	return saveSettingsAtomicLocked(exeDir, s)
}

func saveSettingsAtomicLocked(exeDir string, s AppSettings) error {
	if dataPathsReadOnly.Load() {
		return fmt.Errorf("settings are read-only in this process (another instance is running)")
	}
	// Shape only: never the defaults pass, which would read every absent JSON key
	// as a default-on setting and turn back on the ones the user switched off.
	normalizeAppSettingsShape(&s)
	path, err := resolveSettingsSavePath(exeDir, s)
	if err != nil {
		return err
	}
	// Never destroy a corrupt settings file by saving over it: move it
	// aside first, and if it cannot be moved, refuse the save. A
	// recovered-defaults snapshot saved over the only (corrupt but
	// hand-repairable) copy was the High7 data-loss path.
	if st, statErr := os.Stat(path); statErr == nil {
		if st.IsDir() {
			return fmt.Errorf("settings path %q is a folder", path)
		}
		if _, readErr := readSettingsFile(path); readErr != nil {
			if _, qErr := QuarantineCorruptSettingsFile(path); qErr != nil {
				return fmt.Errorf("existing settings at %q are unreadable (%v) and could not be moved aside, refusing to overwrite them: %w", path, readErr, qErr)
			}
		}
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = mergeUnknownSettingsKeys(path, data)
	if err := atomicWriteBytes(path, data, 0o600); err != nil {
		return err
	}

	settingsCache.mu.Lock()
	prevPath := settingsCache.path
	settingsCache.exeDir = exeDir
	settingsCache.path = path
	settingsCache.settings = cloneAppSettings(s)
	settingsCache.loaded = true
	settingsCache.mu.Unlock()

	if prevPath != "" && prevPath != path && !settingsfile.IsLegacySettingsPath(prevPath) {
		_ = os.Remove(prevPath)
	}

	return nil
}

func atomicWriteBytes(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	dirPerm := os.FileMode(0o755)
	if perm&0o077 == 0 {
		// A private file in a world-readable folder still leaks its name
		// and, on Windows where chmod is a no-op, its contents through
		// inherited ACLs; the folder gets the same treatment below.
		dirPerm = 0o700
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if perm&0o077 == 0 {
		// Restrict the temp file before the contents land; it inherits
		// the folder ACL, which may be shared.
		_ = hardenPrivatePath(tmpPath)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return err
	}
	if perm != 0 {
		if err := os.Chmod(tmpPath, perm); err != nil {
			cleanup()
			return err
		}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanup()
		return err
	}
	if perm&0o077 == 0 {
		// Unix chmod above does nothing on Windows; restrict the DACL to
		// owner + SYSTEM there. Best effort: the file is already saved,
		// and failing the save over ACLs on exotic filesystems (FAT
		// portable drives) would be worse.
		if err := hardenPrivatePath(path); err != nil {
			log.Printf("settings: could not restrict permissions on %q: %v", path, err)
		}
	}
	return nil
}

// exeDirMu guards the cached exe dir. It replaces a sync.Once that
// ResetPathSingletonsForTest rewrote unsynchronized, racing background
// goroutines (the self-shortcut sync) still resolving paths - the DATA
// RACE go test -race reported in internal/steam.
var (
	exeDirMu       sync.Mutex
	exeDirVal      string
	exeDirErr      error
	exeDirResolved bool
)

// ResetPathSingletonsForTest resets all cached path singletons for the given exe dir.
// Call once per test, before any flow operations. Do not use t.Parallel().
func ResetPathSingletonsForTest(exeDir string) {
	dataPathsReadOnly.Store(false)
	exeDirMu.Lock()
	exeDirVal = exeDir
	exeDirErr = nil
	exeDirResolved = true
	exeDirMu.Unlock()
	settingsCache.mu.Lock()
	settingsCache.exeDir = ""
	settingsCache.path = ""
	settingsCache.loaded = false
	settingsCache.mu.Unlock()
	ResetUserDataPathsForTest(exeDir, PortableUserDataDir(exeDir))
}

// ResolveExeDir returns the directory containing the running executable.
func ResolveExeDir() (string, error) {
	exeDirMu.Lock()
	defer exeDirMu.Unlock()
	if !exeDirResolved {
		exeDirResolved = true
		exe, err := os.Executable()
		if err != nil {
			exeDirErr = err
		} else {
			exeDirVal = filepath.Dir(exe)
		}
	}
	return exeDirVal, exeDirErr
}
