package platform

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/winutil"
)

var (
	platformSettingsCacheMu sync.RWMutex
	platformSettingsCache   = map[string]platformSettingsCacheEntry{}

	// platformSettingsFileMu serializes read-modify-write cycles over
	// Settings/<Platform>Settings.json. SteamSettings.json is rewritten both by the
	// merge patch in SavePlatformSettings and by the steam package's typed save, so
	// the lock lives in the lower package for both sides to share it; without it two
	// interleaved cycles silently drop one side's fields.
	platformSettingsFileMu sync.Mutex
)

// LockPlatformSettingsFile acquires the platform settings file lock and returns
// its unlock function. Exported for steam.UpdateSettings; nothing called while
// holding it may re-enter SavePlatformSettings.
func LockPlatformSettingsFile() func() {
	platformSettingsFileMu.Lock()
	return platformSettingsFileMu.Unlock
}

type platformSettingsCacheEntry struct {
	settings PlatformSettings
	err      error
}

// clonePlatformSettings copies the one reference field, so a caller mutating
// AccountNotes cannot poison the cached value (or another caller's copy).
func clonePlatformSettings(s PlatformSettings) PlatformSettings {
	if s.AccountNotes != nil {
		notes := make(map[string]string, len(s.AccountNotes))
		for k, v := range s.AccountNotes {
			notes[k] = v
		}
		s.AccountNotes = notes
	}
	return s
}

// InvalidatePlatformSettingsCache drops the cached Steam settings. The steam
// package rewrites the same file through its typed save; without this, a
// platform-settings reader keeps serving the pre-save snapshot (stale
// RunAsAdmin/TrayAccNumber/AccountNotes) until restart.
func InvalidatePlatformSettingsCache() {
	platformSettingsCacheMu.Lock()
	delete(platformSettingsCache, SteamPlatformName)
	platformSettingsCacheMu.Unlock()
}

func settingsDirUnderExe() (string, error) {
	ud, err := EffectiveUserDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(ud, "Settings"), nil
}

type PlatformSettings struct {
	RunAsAdmin          bool              `json:"RunAsAdmin"`
	TrayAccNumber       int               `json:"TrayAccNumber"`
	ClosingMethod       string            `json:"ClosingMethod"`
	ClosingMethodForced bool              `json:"ClosingMethodForced,omitempty"`
	AutoStart           bool              `json:"AutoStart"`
	ShowShortNotes      bool              `json:"ShowShortNotes"`
	AccountNotes        map[string]string `json:"AccountNotes"`
	LaunchArguments     string            `json:"LaunchArguments,omitempty"`
}

// TrayAccNumber bounds: 0 turns the tray account list off. The settings UI
// declares the same range; the backend clamps too, because the JSON file
// and the Wails binding are both reachable without the input's min/max.
const (
	TrayAccNumberMin = 0
	TrayAccNumberMax = 365
)

// NormalizeTrayAccNumber clamps a tray account count into range.
func NormalizeTrayAccNumber(n int) int {
	if n < TrayAccNumberMin {
		return TrayAccNumberMin
	}
	if n > TrayAccNumberMax {
		return TrayAccNumberMax
	}
	return n
}

func DefaultPlatformSettings() PlatformSettings {
	return PlatformSettings{
		TrayAccNumber:  3,
		ClosingMethod:  "Combined",
		AutoStart:      true,
		ShowShortNotes: true,
		AccountNotes:   map[string]string{},
		RunAsAdmin:     false,
	}
}

// NormalizeClosingMethod normalizes a closing-method value for the current OS (for callers outside this package).
func NormalizeClosingMethod(raw string) string {
	return normalizeClosingMethodForOS(raw)
}

func normalizeClosingMethodForOS(raw string) string {
	m := strings.TrimSpace(raw)
	if strings.EqualFold(m, string(winutil.ClosingCombined)) {
		return string(winutil.ClosingCombined)
	}
	if runtime.GOOS == "windows" {
		if strings.EqualFold(m, string(winutil.ClosingClose)) {
			return string(winutil.ClosingClose)
		}
		if strings.EqualFold(m, string(winutil.ClosingTaskKill)) {
			return string(winutil.ClosingTaskKill)
		}
		if strings.EqualFold(m, string(winutil.ClosingElectron)) {
			return string(winutil.ClosingElectron)
		}
	}
	return string(winutil.ClosingCombined)
}

// DescriptorClosingPolicy returns the default closing method from Platforms.json Extras and whether the user may override it in settings.
func DescriptorClosingPolicy(platformKey string) (defaultMethod string, force bool) {
	exeDir, err := ResolveExeDir()
	if err != nil {
		return string(winutil.ClosingCombined), false
	}
	raw, err := LoadPlatformsJSON(exeDir)
	if err != nil {
		return string(winutil.ClosingCombined), false
	}
	d, err := ParseDescriptor(raw, platformKey)
	if err != nil {
		return string(winutil.ClosingCombined), false
	}
	return normalizeClosingMethodForOS(d.Extras.ClosingMethod), d.Extras.ForceClosingMethod
}

func sanitizePlatformSettingsFilePrefix(platformKey string) string {
	s := strings.TrimSpace(platformKey)
	s = strings.ReplaceAll(s, " ", "")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 32 || strings.ContainsRune(`<>:"/\|?*`, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "Platform"
	}
	return out
}

func platformSettingsJSONPath(platformKey string) (string, error) {
	dir, err := settingsDirUnderExe()
	if err != nil {
		return "", err
	}
	if err := RequireSteamPlatform(platformKey); err != nil {
		return "", err
	}
	return filepath.Join(dir, "SteamSettings.json"), nil
}

func LaunchArgTokens(line string) []string {
	return strings.Fields(strings.TrimSpace(line))
}

func HasLaunchArgToken(line, flag string) bool {
	flag = strings.TrimSpace(flag)
	if flag == "" {
		return false
	}
	for _, t := range LaunchArgTokens(line) {
		if strings.EqualFold(strings.TrimSpace(t), flag) {
			return true
		}
	}
	return false
}

func EnsureLaunchArg(line, flag string) string {
	flag = strings.TrimSpace(flag)
	if flag == "" {
		return strings.TrimSpace(line)
	}
	if HasLaunchArgToken(line, flag) {
		return strings.TrimSpace(line)
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return flag
	}
	return line + " " + flag
}

func loadPlatformSettingsFromDisk(platformKey string) (PlatformSettings, error) {
	defaultClosingMethod, closingForced := DescriptorClosingPolicy(platformKey)
	path, err := platformSettingsJSONPath(platformKey)
	if err != nil {
		return PlatformSettings{}, err
	}
	data, err := fsutil.ReadFileWithRetry(path)
	if err != nil {
		if os.IsNotExist(err) {
			s := DefaultPlatformSettings()
			s.ClosingMethod = defaultClosingMethod
			s.ClosingMethodForced = closingForced
			return s, nil
		}
		return PlatformSettings{}, err
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		if _, qErr := QuarantineCorruptSettingsFile(path); qErr != nil {
			s := DefaultPlatformSettings()
			s.ClosingMethod = defaultClosingMethod
			s.ClosingMethodForced = closingForced
			return s, err
		}
		s := DefaultPlatformSettings()
		s.ClosingMethod = defaultClosingMethod
		s.ClosingMethodForced = closingForced
		return s, nil
	}

	var s PlatformSettings
	if err := json.Unmarshal(data, &s); err != nil {
		if _, qErr := QuarantineCorruptSettingsFile(path); qErr != nil {
			s := DefaultPlatformSettings()
			s.ClosingMethod = defaultClosingMethod
			s.ClosingMethodForced = closingForced
			return s, err
		}
		s := DefaultPlatformSettings()
		s.ClosingMethod = defaultClosingMethod
		s.ClosingMethodForced = closingForced
		return s, nil
	}

	if _, ok := raw["TrayAccNumber"]; !ok && s.TrayAccNumber <= 0 {
		s.TrayAccNumber = 3
	}
	s.TrayAccNumber = NormalizeTrayAccNumber(s.TrayAccNumber)
	if s.AccountNotes == nil {
		s.AccountNotes = map[string]string{}
	}
	s.ClosingMethod = normalizeClosingMethodForOS(s.ClosingMethod)
	if strings.TrimSpace(s.ClosingMethod) == "" {
		s.ClosingMethod = defaultClosingMethod
	}
	if closingForced {
		s.ClosingMethod = defaultClosingMethod
	}
	s.ClosingMethodForced = closingForced
	return s, nil
}

// LoadPlatformSettings reads Settings/<Platform>Settings.json (Steam: SteamSettings.json); only fields on PlatformSettings are unmarshaled.
// Results are cached in memory and invalidated by SavePlatformSettings / resetPlatformJSONToDefaults.
func LoadPlatformSettings(platformKey string) (PlatformSettings, error) {
	if err := RequireSteamPlatform(platformKey); err != nil {
		return PlatformSettings{}, err
	}
	platformKey = SteamPlatformName

	platformSettingsCacheMu.RLock()
	if entry, ok := platformSettingsCache[platformKey]; ok {
		platformSettingsCacheMu.RUnlock()
		return clonePlatformSettings(entry.settings), entry.err
	}
	platformSettingsCacheMu.RUnlock()

	platformSettingsCacheMu.Lock()
	defer platformSettingsCacheMu.Unlock()

	if entry, ok := platformSettingsCache[platformKey]; ok {
		return clonePlatformSettings(entry.settings), entry.err
	}

	s, err := loadPlatformSettingsFromDisk(platformKey)
	// A read failure says nothing about the file's contents: caching it would turn
	// one collision with a concurrent save into a failure on every later switch
	// until restart. Parse errors are stable, so those are still cached.
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) {
		platformSettingsCache[platformKey] = platformSettingsCacheEntry{settings: clonePlatformSettings(s), err: err}
	}
	return s, err
}

// SavePlatformSettings patches the JSON file without removing keys not present on PlatformSettings.
func SavePlatformSettings(platformKey string, s PlatformSettings) error {
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	defer LockPlatformSettingsFile()()
	return savePlatformSettingsLocked(SteamPlatformName, s)
}

// savePlatformSettingsLocked is SavePlatformSettings for callers already
// holding the platform settings file lock.
func savePlatformSettingsLocked(platformKey string, s PlatformSettings) error {
	s.ClosingMethodForced = false
	s.TrayAccNumber = NormalizeTrayAccNumber(s.TrayAccNumber)
	path, err := platformSettingsJSONPath(platformKey)
	if err != nil {
		return err
	}
	if s.AccountNotes == nil {
		s.AccountNotes = map[string]string{}
	}
	existing := map[string]any{}
	if data, err := fsutil.ReadFileWithRetry(path); err == nil && len(data) > 0 {
		if err := json.Unmarshal(data, &existing); err != nil {
			// Never silently overwrite a corrupt file (and every unknown
			// key in it): move it aside first, then write fresh.
			if _, qErr := QuarantineCorruptSettingsFile(path); qErr != nil {
				return err
			}
			existing = map[string]any{}
		}
	}
	patch, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var patchMap map[string]any
	if err := json.Unmarshal(patch, &patchMap); err != nil {
		return err
	}
	delete(existing, "ClosingMethodForced")
	// Game-shortcut settings from older builds load as ignored keys; drop them
	// here so they do not ride along in the file forever.
	delete(existing, "Shortcuts")
	delete(existing, "shortcuts")
	delete(existing, "ShortcutsJson")
	delete(existing, "AlwaysSwapOnShortcut")
	// Leftover fields nothing reads any more; drop rather than carry forever.
	delete(existing, "ShowLastUsed")
	delete(existing, "ProfileImageExpiryDays")
	delete(existing, "PullAccountImagesOnSwitch")
	for k, v := range patchMap {
		if k == "ClosingMethodForced" {
			continue
		}
		existing[k] = v
	}
	// LaunchArguments is omitempty, so clearing it produces no patch key
	// and the merge would resurrect the old value forever.
	if strings.TrimSpace(s.LaunchArguments) == "" {
		delete(existing, "LaunchArguments")
	}
	out, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path, out, 0o644); err != nil {
		return err
	}
	// After the write, not before: a load racing the write reads the old file
	// and caches it, and only an invalidation after the rename clears that.
	InvalidatePlatformSettingsCache()
	return nil
}

// UpdatePlatformSettings runs a load-mutate-save cycle over the platform
// settings file under the shared file lock, reading fresh from disk rather
// than the cache. A caller patching one field (an account note) therefore
// cannot revert fields another writer changed since its snapshot was taken.
//
// mutate must not call SavePlatformSettings or steam.UpdateSettings.
func UpdatePlatformSettings(platformKey string, mutate func(*PlatformSettings) error) error {
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	defer LockPlatformSettingsFile()()
	s, err := loadPlatformSettingsFromDisk(SteamPlatformName)
	if err != nil {
		return err
	}
	if err := mutate(&s); err != nil {
		return err
	}
	return savePlatformSettingsLocked(SteamPlatformName, s)
}

// resetPlatformJSONToDefaults resets Steam settings via SetSteamReset.
func resetPlatformJSONToDefaults(platformKey string) error {
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	if resetSteamSettings == nil {
		return errors.New("steam reset not configured")
	}
	return resetSteamSettings()
}
