package steam

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/accounttags"
	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
)

func init() {
	accounttags.ManagedTagEnabled = func(name string) bool {
		st, err := LoadSettings()
		if err != nil {
			return true
		}
		switch name {
		case accounttags.ManagedTagCS2Cooldown:
			return st.SteamCollectCS2Cooldowns
		case accounttags.ManagedTagCS2Prime, accounttags.ManagedTagCS2NonPrime:
			return st.SteamShowCS2PrimeTag
		}
		return true
	}
}

const settingsFileName = "SteamSettings.json"

// Settings adds Steam-only fields; shared options are embedded from platform.PlatformSettings.
type Settings struct {
	platform.PlatformSettings

	FolderPath string `json:"FolderPath"`

	SteamShowSteamID     bool `json:"Steam_ShowSteamID"`
	SteamShowVAC         bool `json:"Steam_ShowVAC"`
	SteamShowLimited     bool `json:"Steam_ShowLimited"`
	SteamShowLastLogin   bool `json:"Steam_ShowLastLogin"`
	SteamShowAccUsername bool `json:"Steam_ShowAccUsername"`
	SteamTrayAccountName bool `json:"Steam_TrayAccountName"`

	SteamImageExpiryTime int `json:"Steam_ImageExpiryTime"`
	SteamOverrideState   int `json:"Steam_OverrideState"`

	ShowSteamSwitcher bool `json:"ShowSteamSwitcher"`
	CollectInfo       bool `json:"CollectInfo"`

	// HiddenBanStatus lists SteamID64s whose VAC or limited status is not shown,
	// however the global toggles are set. A ban on one account is not something
	// the owner necessarily wants on screen every time they open the switcher.
	HiddenBanStatus []string `json:"Steam_HiddenBanStatus,omitempty"`

	SteamShowMiniProfile    bool `json:"Steam_ShowMiniProfile"`
	SteamShowAvatarFrame    bool `json:"Steam_ShowAvatarFrame"`
	SteamShowSteamGuardLock bool `json:"Steam_ShowSteamGuardLock"`

	// SteamCollectCS2Cooldowns gates reading each vault account's CS2
	// competitive cooldown while the Steam Guard vault happens to be unlocked,
	// and showing it on the account tile.
	SteamCollectCS2Cooldowns bool `json:"Steam_CollectCS2Cooldowns"`

	// SteamShowCS2Rank shows the Premier and Competitive ranks the cooldown sweep
	// already read, for accounts with no CS2 game stats configured. Costs nothing
	// extra: the ranks ride along in the same response as the cooldown.
	SteamShowCS2Rank bool `json:"Steam_ShowCS2Rank"`

	// SteamShowCS2PrimeTag shows a Prime pill on vault accounts.
	//
	// Off by default, unlike its neighbours: Prime is not in the GCPD response the
	// sweep already fetches, so each account costs one additional request to the
	// store's licenses page.
	SteamShowCS2PrimeTag bool `json:"Steam_ShowCS2PrimeTag"`
}

func defaultSettings() Settings {
	ps := platform.DefaultPlatformSettings()
	return Settings{
		PlatformSettings:     ps,
		FolderPath:           defaultFolderPath(),
		SteamShowVAC:         true,
		SteamShowLimited:     true,
		SteamShowLastLogin:   true,
		SteamShowAccUsername: true,
		SteamShowSteamID:     false,
		SteamImageExpiryTime: 7,
		SteamOverrideState:   -1,
		CollectInfo:          true,
		SteamShowMiniProfile: true,
		SteamShowAvatarFrame: true,
		// On by default: the lock is the only place the account list says which
		// accounts the app holds an authenticator for.
		SteamShowSteamGuardLock:  true,
		SteamCollectCS2Cooldowns: true,
		SteamShowCS2Rank:         true,
	}
}

func settingsPath() (string, error) {
	dir, err := paths.SettingsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, settingsFileName), nil
}

// ResetToDefaults overwrites SteamSettings.json with defaults (wired from
// [platform.SetSteamReset]). It takes the shared settings file lock like
// every other writer, and replaces rather than merges so it also recovers
// a corrupt file.
func ResetToDefaults() error {
	defer platform.LockPlatformSettingsFile()()
	return saveSettings(defaultSettings(), true)
}

// LoadSettings reads Settings/SteamSettings.json.
func LoadSettings() (Settings, error) {
	path, err := settingsPath()
	if err != nil {
		return Settings{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultSettings(), nil
		}
		return Settings{}, err
	}

	// Migrate legacy JSON keys into embedded PlatformSettings before unmarshalling.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		if _, qErr := platform.QuarantineCorruptSettingsFile(path); qErr != nil {
			return defaultSettings(), err
		}
		return defaultSettings(), nil
	}
	if _, has := raw["RunAsAdmin"]; !has {
		if v, ok := raw["Steam_Admin"]; ok {
			raw["RunAsAdmin"] = v
		}
		delete(raw, "Steam_Admin")
	}
	if _, has := raw["TrayAccNumber"]; !has {
		if v, ok := raw["Steam_TrayAccNumber"]; ok {
			raw["TrayAccNumber"] = v
		}
		delete(raw, "Steam_TrayAccNumber")
	}
	// Game-shortcut keys from older builds are ignored on load and dropped on
	// save; the shortcut files themselves are left where they are.
	delete(raw, "Shortcuts")
	delete(raw, "shortcuts")
	delete(raw, "ShortcutsJson")
	delete(raw, "AlwaysSwapOnShortcut")
	// Leftover fields nothing reads; ignored here, dropped on save.
	delete(raw, "ShowLastUsed")
	delete(raw, "ProfileImageExpiryDays")
	delete(raw, "PullAccountImagesOnSwitch")
	// Legacy StartSilent bool → LaunchArguments token (-silent); key dropped on save.
	legacySilent := jsonRawMessageBool(raw["StartSilent"])
	delete(raw, "StartSilent")
	delete(raw, "OldUi")
	data2, err := json.Marshal(raw)
	if err != nil {
		return Settings{}, err
	}

	// Onto the defaults, not onto a zero value: a key absent from the file
	// otherwise decodes to false and is then written back, so a settings file
	// older than a flag would silently turn that feature off.
	s := defaultSettings()
	if err := json.Unmarshal(data2, &s); err != nil {
		if _, qErr := platform.QuarantineCorruptSettingsFile(path); qErr != nil {
			return defaultSettings(), err
		}
		return defaultSettings(), nil
	}
	if legacySilent {
		s.LaunchArguments = platform.EnsureLaunchArg(s.LaunchArguments, "-silent")
	}
	// -vgui (old UI) is not honoured by current Steam and its toggle is gone;
	// strip a stored token so it stops being passed on every launch.
	s.LaunchArguments = removeLaunchArgToken(s.LaunchArguments, "-vgui")
	s.FolderPath = NormalizeFolderPath(s.FolderPath)
	if s.AccountNotes == nil {
		s.AccountNotes = map[string]string{}
	}
	// 0 is honoured: profile images expire immediately (refresh every time).
	// Only an absent key gets the 7-day default, via defaultSettings above.
	if s.SteamImageExpiryTime < 0 {
		s.SteamImageExpiryTime = 0
	}
	s.TrayAccNumber = platform.NormalizeTrayAccNumber(s.TrayAccNumber)
	if strings.TrimSpace(s.ClosingMethod) == "" {
		s.ClosingMethod = "Combined"
	}
	s.ClosingMethod = platform.NormalizeClosingMethod(s.ClosingMethod)
	defClose, forceClose := platform.DescriptorClosingPolicy("Steam")
	if strings.TrimSpace(s.ClosingMethod) == "" {
		s.ClosingMethod = defClose
	}
	if forceClose {
		s.ClosingMethod = defClose
	}
	s.ClosingMethodForced = forceClose
	return s, nil
}

// UpdateSettings runs a load-mutate-save cycle over SteamSettings.json while
// holding the shared platform settings file lock, so a writer in another lock
// domain - the launch bridge, platform's merge patch - cannot land
// between the read and the write and lose the fields either side changed.
//
// mutate must not call UpdateSettings or platform.SavePlatformSettings.
func UpdateSettings(mutate func(*Settings) error) error {
	defer platform.LockPlatformSettingsFile()()
	s, err := LoadSettings()
	if err != nil {
		return err
	}
	if err := mutate(&s); err != nil {
		return err
	}
	return saveSettings(s, false)
}

// SaveSettings writes Settings/SteamSettings.json under the shared
// platform settings file lock, merging over the existing file so keys this
// struct does not know survive.
func SaveSettings(s Settings) error {
	defer platform.LockPlatformSettingsFile()()
	return saveSettings(s, false)
}

func saveSettings(s Settings, replace bool) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if s.AccountNotes == nil {
		s.AccountNotes = map[string]string{}
	}
	s.ClosingMethodForced = false
	s.TrayAccNumber = platform.NormalizeTrayAccNumber(s.TrayAccNumber)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if !replace {
		data, err = mergeUnknownSteamSettingsKeys(path, data)
		if err != nil {
			return err
		}
	}
	if err := fsutil.WriteFileAtomic(path, data, 0o644); err != nil {
		return err
	}
	// Same file the platform package caches a slice of: drop that cache or
	// platform readers keep serving the pre-save admin/tray/notes snapshot.
	platform.InvalidatePlatformSettingsCache()
	return nil
}

// removeLaunchArgToken drops every occurrence of flag (case-insensitive).
func removeLaunchArgToken(line, flag string) string {
	kept := make([]string, 0)
	for _, tok := range platform.LaunchArgTokens(line) {
		if !strings.EqualFold(tok, flag) {
			kept = append(kept, tok)
		}
	}
	return strings.Join(kept, " ")
}

// NormalizeFolderPath strips a trailing steam.exe and ensures directory form.
func NormalizeFolderPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(p), ".exe") {
		p = filepath.Dir(p)
	}
	return filepath.Clean(p)
}

// PlatformKey is the folder name under img/profiles.
const PlatformKey = "Steam"
const ProfileFolderSlug = "steam"

func jsonRawMessageBool(m json.RawMessage) bool {
	if len(m) == 0 || string(m) == "null" {
		return false
	}
	var b bool
	if err := json.Unmarshal(m, &b); err != nil {
		return false
	}
	return b
}

// mergeUnknownSteamSettingsKeys preserves keys Settings does not model
// (newer build, hand edit) across a save, except the legacy/removed keys
// LoadSettings migrates or drops. A corrupt existing file is quarantined,
// never silently overwritten.
func mergeUnknownSteamSettingsKeys(path string, data []byte) ([]byte, error) {
	existing, err := os.ReadFile(path)
	if err != nil || len(existing) == 0 {
		return data, nil
	}
	var oldMap map[string]json.RawMessage
	if err := json.Unmarshal(existing, &oldMap); err != nil {
		if _, qErr := platform.QuarantineCorruptSettingsFile(path); qErr != nil {
			return nil, err
		}
		return data, nil
	}
	var newMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &newMap); err != nil {
		return data, nil
	}
	dropped := map[string]bool{
		"Steam_Admin": true, "Steam_TrayAccNumber": true, "StartSilent": true,
		"OldUi": true, "Shortcuts": true, "shortcuts": true,
		"ShortcutsJson": true, "AlwaysSwapOnShortcut": true,
		"ShowLastUsed": true, "ProfileImageExpiryDays": true,
		"PullAccountImagesOnSwitch": true, "ClosingMethodForced": true,
		// omitempty: an absent LaunchArguments means cleared.
		"LaunchArguments": true,
		// omitempty: an absent hidden-ban list means every ban was
		// unhidden. Without this the merge resurrected the old list and
		// unhiding the last account never persisted.
		"Steam_HiddenBanStatus": true,
	}
	changed := false
	for k, v := range oldMap {
		if _, known := newMap[k]; known || dropped[k] {
			continue
		}
		newMap[k] = v
		changed = true
	}
	if !changed {
		return data, nil
	}
	out, err := json.MarshalIndent(newMap, "", "  ")
	if err != nil {
		return data, nil
	}
	return out, nil
}
