package platform

import (
	"encoding/json"

	"XinSteamSwitcher/internal/security"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// backupMu serializes BackupPlatform against RestoreLatestPlatformBackup
	// for the whole operation. mu alone was released before the archive was
	// written or extracted, so a backup and a restore (or two of either)
	// could interleave on the same config/userdata and the same archive
	// name. Held with TryLock: a second operation is refused, not queued
	// behind a restore it would then silently undo.
	backupMu sync.Mutex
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

// withSettingsWrite is the binding-facing settings writer: while the app
// lock is on, settings mutations from the frontend are refused.
func (p *PlatformService) withSettingsWrite(fn func(s *AppSettings) error) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	return p.withSettingsWriteInternal(fn)
}

// withSettingsWriteInternal is for the app's own bookkeeping (window
// placement), which must keep working while locked.
func (p *PlatformService) withSettingsWriteInternal(fn func(s *AppSettings) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	return UpdateAppSettings(exeDir, fn)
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
	// Steam-only: the catalog load already filtered to Steam, so there is
	// no seeding/adoption pass and nothing to persist here.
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

// SettingsBatchUpdate carries the two settings that have no dedicated
// setter. Everything else goes through its own Set* method, which also
// applies that setting's side effects (offline mode, stats, autostart…).
type SettingsBatchUpdate struct {
	ControllerSupportEnabled *bool   `json:"controllerSupportEnabled,omitempty"`
	CommandPaletteHotkey     *string `json:"commandPaletteHotkey,omitempty"`
}

func (p *PlatformService) UpdateSettings(req SettingsBatchUpdate) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	var effects settingsBatchEffects
	if err := UpdateAppSettings(exeDir, func(s *AppSettings) error {
		effects = applySettingsBatchUpdate(s, req)
		return nil
	}); err != nil {
		return err
	}
	if !effects.dirty {
		return nil
	}
	if effects.controllerSupport != nil {
		TriggerControllerSupportChanged(*effects.controllerSupport)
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
