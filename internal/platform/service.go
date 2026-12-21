package platform

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"XinSteamSwitcher/internal/appclient"
	"XinSteamSwitcher/internal/stats"
)

type platformsFile struct {
	Platforms map[string]json.RawMessage `json:"Platforms"`
	Version   string                     `json:"Version,omitempty"`
}

type PlatformStartup struct {
	HomePlatformOrder     []string                        `json:"homePlatformOrder"`
	AllPlatformNames      []string                        `json:"allPlatformNames"`
	DisabledPlatformNames []string                        `json:"disabledPlatformNames"`
	PlatformsFileMissing  bool                            `json:"platformsFileMissing"`
	PlatformAccountCounts map[string]int                  `json:"platformAccountCounts"`
	PlatformTagCounts     map[string]PlatformTagCountInfo `json:"platformTagCounts"`
	Language              string                          `json:"language"`
	Theme                 string                          `json:"theme,omitempty"`
	CliNavigateHint       string                          `json:"cliNavigateHint,omitempty"`

	OfflineMode              bool   `json:"offlineMode"`
	ProtocolEnabled          bool   `json:"protocolEnabled"`
	ExitToTray               bool   `json:"exitToTray"`
	MinimizeOnSwitch         bool   `json:"minimizeOnSwitch"`
	StartTrayWithWindows     bool   `json:"startTrayWithWindows"`
	AlwaysRunAsAdmin         bool   `json:"alwaysRunAsAdmin"`
	StartProgramCentered     bool   `json:"startProgramCentered"`
	StreamerMode             bool   `json:"streamerMode"`
	AutoStreamerMode         bool   `json:"autoStreamerMode"`
	HideFromScreenshots      bool   `json:"hideFromScreenshots"`
	AnimationsEnabled        bool   `json:"animationsEnabled"`
	ControllerSupportEnabled bool   `json:"controllerSupportEnabled"`
	StatsEnabled             bool   `json:"statsEnabled"`
	CommandPaletteHotkey     string `json:"commandPaletteHotkey"`
	ThemeAccentPreset        string `json:"themeAccentPreset"`
	ThemeAccentCustom        string `json:"themeAccentCustom"`
	AppVersion               string `json:"appVersion"`

	// OS and Capabilities let the UI hide a control because the capability
	// behind it is missing, rather than sniffing the user agent for a platform.
	OS           string         `json:"os"`
	Capabilities OSCapabilities `json:"capabilities"`

	// GameMode reports a gamescope session: one app on screen, no window
	// management, no tray. A property of the session rather than of the build,
	// which is why it sits outside Capabilities.
	GameMode bool `json:"gameMode"`
}

// PlatformTagCountInfo is a per-platform tag statistic (used in startup skeleton hints).
type PlatformTagCountInfo struct {
	TagCount           int `json:"tagCount"`
	TaggedAccountCount int `json:"taggedAccountCount"`
}

type PlatformService struct {
	mu sync.RWMutex
}

func (p *PlatformService) withSettingsRead(fn func(s *AppSettings) error) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	s, err := loadSettings(exeDir)
	if err != nil {
		return err
	}
	return fn(&s)
}

func (p *PlatformService) withSettingsWrite(fn func(s *AppSettings) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	s, err := loadSettings(exeDir)
	if err != nil {
		return err
	}
	if err := fn(&s); err != nil {
		return err
	}
	return saveSettingsAtomic(exeDir, s)
}

// startupSnapshot builds the startup payload. withCounts decides whether the
// per-platform account and tag totals are resolved, which is the only part that
// touches every platform's ids.json.
func (p *PlatformService) startupSnapshot(withCounts bool) (PlatformStartup, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	exeDir, err := ResolveExeDir()
	if err != nil {
		return PlatformStartup{}, err
	}
	settings, err := loadSettings(exeDir)
	if err != nil {
		return PlatformStartup{}, err
	}
	raw, err := LoadPlatformsJSON(exeDir)
	if err != nil {
		if os.IsNotExist(err) {
			return PlatformStartup{
				Language:                 settings.Language,
				Theme:                    sanitizeThemeID(settings.Theme),
				PlatformsFileMissing:     true,
				PlatformAccountCounts:    map[string]int{},
				PlatformTagCounts:        map[string]PlatformTagCountInfo{},
				CliNavigateHint:          ConsumeStartupNavigateHint(),
				OfflineMode:              settings.OfflineMode,
				ProtocolEnabled:          settings.ProtocolEnabled,
				ExitToTray:               settings.ExitToTray,
				MinimizeOnSwitch:         settings.MinimizeOnSwitch,
				StartTrayWithWindows:     settings.StartTrayWithWindows,
				AlwaysRunAsAdmin:         settings.AlwaysRunAsAdmin,
				StartProgramCentered:     settings.StartProgramCentered,
				StreamerMode:             settings.StreamerMode,
				AutoStreamerMode:         settings.AutoStreamerMode,
				HideFromScreenshots:      settings.HideFromScreenshots,
				AnimationsEnabled:        settings.AnimationsEnabled,
				ControllerSupportEnabled: settings.ControllerSupportEnabled,
				StatsEnabled:             settings.StatsEnabled,
				CommandPaletteHotkey:     settings.CommandPaletteHotkey,
				ThemeAccentPreset:        settings.ThemeAccentPreset,
				ThemeAccentCustom:        settings.ThemeAccentCustom,
				AppVersion:               appVersionFromBuildConfig(),
				OS:                       CurrentOS(),
				Capabilities:             Capabilities(),
				GameMode:                 InGamescopeSession(),
			}, nil
		}
		return PlatformStartup{}, err
	}
	if _, err := parsePlatformNames(raw); err != nil {
		return PlatformStartup{}, err
	}
	// Steam-only: the catalog load already filtered to Steam and settings
	// normalization forces order=[Steam], disabled=[], known=[Steam], so
	// there is no seeding/adoption pass and nothing to persist here.
	home := []string{SteamPlatformName}
	disList := []string{}
	nav := ConsumeStartupNavigateHint()
	accountCounts, tagCounts := map[string]int{}, map[string]PlatformTagCountInfo{}
	if withCounts {
		accountCounts, tagCounts = resolveStartupCounts(home, settings.StatsEnabled)
	}
	return PlatformStartup{
		HomePlatformOrder:        home,
		AllPlatformNames:         home,
		DisabledPlatformNames:    disList,
		PlatformsFileMissing:     false,
		PlatformAccountCounts:    accountCounts,
		PlatformTagCounts:        tagCounts,
		Language:                 settings.Language,
		Theme:                    sanitizeThemeID(settings.Theme),
		CliNavigateHint:          nav,
		OfflineMode:              settings.OfflineMode,
		ProtocolEnabled:          settings.ProtocolEnabled,
		ExitToTray:               settings.ExitToTray,
		MinimizeOnSwitch:         settings.MinimizeOnSwitch,
		StartTrayWithWindows:     settings.StartTrayWithWindows,
		AlwaysRunAsAdmin:         settings.AlwaysRunAsAdmin,
		StartProgramCentered:     settings.StartProgramCentered,
		StreamerMode:             settings.StreamerMode,
		AutoStreamerMode:         settings.AutoStreamerMode,
		HideFromScreenshots:      settings.HideFromScreenshots,
		AnimationsEnabled:        settings.AnimationsEnabled,
		ControllerSupportEnabled: settings.ControllerSupportEnabled,
		StatsEnabled:             settings.StatsEnabled,
		CommandPaletteHotkey:     settings.CommandPaletteHotkey,
		ThemeAccentPreset:        settings.ThemeAccentPreset,
		ThemeAccentCustom:        settings.ThemeAccentCustom,
		AppVersion:               appVersionFromBuildConfig(),
		OS:                       CurrentOS(),
		Capabilities:             Capabilities(),
		GameMode:                 InGamescopeSession(),
	}, nil
}

// GetStartup is the full startup payload, including the per-platform account and
// tag totals the home screen paints as skeleton hints.
func (p *PlatformService) GetStartup() (PlatformStartup, error) {
	return p.startupSnapshot(true)
}

// ReadSettings returns the same payload without those counts: resolving them
// reads every platform's ids.json, and callers of ReadSettings each want one
// scalar setting.
func (p *PlatformService) ReadSettings() (PlatformStartup, error) {
	return p.startupSnapshot(false)
}

type SettingsBatchUpdate struct {
	OfflineMode              *bool   `json:"offlineMode,omitempty"`
	ProtocolEnabled          *bool   `json:"protocolEnabled,omitempty"`
	ExitToTray               *bool   `json:"exitToTray,omitempty"`
	MinimizeOnSwitch         *bool   `json:"minimizeOnSwitch,omitempty"`
	StartTrayWithWindows     *bool   `json:"startTrayWithWindows,omitempty"`
	AlwaysRunAsAdmin         *bool   `json:"alwaysRunAsAdmin,omitempty"`
	StartProgramCentered     *bool   `json:"startProgramCentered,omitempty"`
	AnimationsEnabled        *bool   `json:"animationsEnabled,omitempty"`
	ControllerSupportEnabled *bool   `json:"controllerSupportEnabled,omitempty"`
	StatsEnabled             *bool   `json:"statsEnabled,omitempty"`
	Language                 *string `json:"language,omitempty"`
	Theme                    *string `json:"theme,omitempty"`
	ThemeAccentPreset        *string `json:"themeAccentPreset,omitempty"`
	ThemeAccentCustom        *string `json:"themeAccentCustom,omitempty"`
	CommandPaletteHotkey     *string `json:"commandPaletteHotkey,omitempty"`
}

func (p *PlatformService) UpdateSettings(req SettingsBatchUpdate) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	s, err := loadSettings(exeDir)
	if err != nil {
		return err
	}
	effects := applySettingsBatchUpdate(&s, req)
	if !effects.dirty {
		return nil
	}
	if err := saveSettingsAtomic(exeDir, s); err != nil {
		return err
	}
	if effects.statsEnabled != nil {
		stats.SetStatsCollectionEnabled(*effects.statsEnabled)
	}
	if effects.offlineMode != nil {
		appclient.SetOfflineMode(*effects.offlineMode)
	}
	if effects.controllerSupport != nil {
		TriggerControllerSupportChanged(*effects.controllerSupport)
	}
	if effects.autostart {
		if err := SetAutostartPreference(s.StartTrayWithWindows, s.AlwaysRunAsAdmin); err != nil {
			return err
		}
	}
	return nil
}

func sanitizeThemeID(id string) string {
	s := strings.TrimSpace(id)
	if s == "" || strings.EqualFold(s, "default") {
		return ""
	}
	if len(s) > 64 {
		return ""
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			continue
		default:
			return ""
		}
	}
	return s
}

func sanitizeThemeAccentPreset(id string) string {
	s := strings.TrimSpace(id)
	if s == "" {
		return ""
	}
	if strings.EqualFold(s, "custom") {
		return "custom"
	}
	if strings.EqualFold(s, "windows") {
		return "windows"
	}
	if len(s) > 64 {
		return ""
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			continue
		default:
			return ""
		}
	}
	return s
}

func sanitizeHexColor(value string) string {
	s := strings.TrimSpace(value)
	if len(s) != 7 || s[0] != '#' {
		return ""
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
			continue
		default:
			return ""
		}
	}
	return strings.ToLower(s)
}

func resolvePlatformsPath(exeDir string, s AppSettings) string {
	if rel := strings.TrimSpace(s.PlatformsJSONPath); rel != "" {
		if filepath.IsAbs(rel) {
			return filepath.Clean(rel)
		}
		return filepath.Clean(filepath.Join(exeDir, rel))
	}
	return filepath.Join(UserDataDir(exeDir), PlatformsFileName())
}

func parsePlatformNames(raw []byte) ([]string, error) {
	entries, names, err := indexCatalog(raw)
	if err != nil {
		return nil, err
	}
	if entries == nil {
		return nil, errors.New("invalid Platforms.json: missing Platforms")
	}
	// A copy: the cached slice must not be handed to callers that may sort or
	// append to it.
	return append([]string(nil), names...), nil
}
