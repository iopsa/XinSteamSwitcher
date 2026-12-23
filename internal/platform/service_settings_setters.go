package platform

import (
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/appclient"
	"XinSteamSwitcher/internal/screenprivacy"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/stats"
	"XinSteamSwitcher/internal/streamer"
	"XinSteamSwitcher/internal/winutil"
)

func (p *PlatformService) SetTheme(themeID string) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		nextTheme := sanitizeThemeID(themeID)
		if s.Theme != nextTheme {
			s.ThemeAccentPreset = ""
			s.ThemeAccentCustom = ""
		}
		s.Theme = nextTheme
		return nil
	})
}

func (p *PlatformService) SetThemeAccentPreset(preset string) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.ThemeAccentPreset = sanitizeThemeAccentPreset(preset)
		return nil
	})
}

func (p *PlatformService) SetThemeAccentCustom(color string) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.ThemeAccentCustom = sanitizeHexColor(color)
		return nil
	})
}

func (p *PlatformService) SetPlatformExePath(platformKey, exePath string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	platformKey = SteamPlatformName
	return p.withSettingsWrite(func(s *AppSettings) error {
		if s.PlatformExePaths == nil {
			s.PlatformExePaths = map[string]string{}
		}
		exePath = strings.TrimSpace(exePath)
		if exePath == "" {
			delete(s.PlatformExePaths, platformKey)
		} else {
			s.PlatformExePaths[platformKey] = exePath
		}
		return nil
	})
}

func (p *PlatformService) SetProtocolEnabled(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self = filepath.Clean(self)

	// Side effect first, setting second (same rule as autostart): saving
	// first left the toggle claiming ON when registration had failed.
	// If the save then fails, roll the registration back.
	var previous bool
	if err := p.withSettingsRead(func(s *AppSettings) error {
		previous = s.ProtocolEnabled
		return nil
	}); err != nil {
		return err
	}
	apply := func(on bool) error {
		if on {
			return winutil.RegisterProtocol(self)
		}
		return winutil.UnregisterProtocol(self)
	}
	if err := apply(enabled); err != nil {
		return err
	}
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.ProtocolEnabled = enabled
		return nil
	}); err != nil {
		_ = apply(previous)
		return err
	}
	return nil
}

func (p *PlatformService) SetStatsEnabled(enabled bool) error {
	err := p.withSettingsWrite(func(s *AppSettings) error {
		s.StatsEnabled = enabled
		return nil
	})
	if err != nil {
		return err
	}
	stats.SetStatsCollectionEnabled(enabled)
	return nil
}

func (p *PlatformService) SetOfflineMode(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	err := p.withSettingsWrite(func(s *AppSettings) error {
		s.OfflineMode = enabled
		return nil
	})
	if err != nil {
		return err
	}
	appclient.SetOfflineMode(enabled)
	return nil
}

func (p *PlatformService) SetExitToTray(enabled bool) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.ExitToTray = enabled
		return nil
	})
}

func (p *PlatformService) SetMinimizeOnSwitch(enabled bool) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.MinimizeOnSwitch = enabled
		return nil
	})
}

// setAutostartPreference is a seam for tests.
var setAutostartPreference = SetAutostartPreference

func (p *PlatformService) SetStartTrayWithWindows(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	var previous, elevated bool
	if err := p.withSettingsRead(func(s *AppSettings) error {
		previous, elevated = s.StartTrayWithWindows, s.AlwaysRunAsAdmin
		return nil
	}); err != nil {
		return err
	}
	// Side effect first, setting second: saving first left the setting
	// claiming autostart was on/off when registration had failed. If the
	// save then fails, roll the registration back to match the setting.
	if err := setAutostartPreference(enabled, elevated); err != nil {
		return err
	}
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.StartTrayWithWindows = enabled
		return nil
	}); err != nil {
		_ = setAutostartPreference(previous, elevated)
		return err
	}
	return nil
}

// SetAlwaysRunAsAdmin stores the preference and re-registers Windows startup,
// which has to switch between a Run entry and an elevated logon task. It does not
// elevate the running process; the frontend offers that restart.
func (p *PlatformService) SetAlwaysRunAsAdmin(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	var startTray, previous bool
	if err := p.withSettingsRead(func(s *AppSettings) error {
		startTray, previous = s.StartTrayWithWindows, s.AlwaysRunAsAdmin
		return nil
	}); err != nil {
		return err
	}
	if err := setAutostartPreference(startTray, enabled); err != nil {
		return err
	}
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.AlwaysRunAsAdmin = enabled
		return nil
	}); err != nil {
		_ = setAutostartPreference(startTray, previous)
		return err
	}
	return nil
}

func (p *PlatformService) SetStartProgramCentered(enabled bool) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.StartProgramCentered = enabled
		return nil
	})
}

func (p *PlatformService) SetStreamerMode(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.StreamerMode = enabled
		return nil
	}); err != nil {
		return err
	}
	streamer.SetManual(enabled)
	return nil
}

func (p *PlatformService) SetAutoStreamerMode(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.AutoStreamerMode = enabled
		return nil
	}); err != nil {
		return err
	}
	streamer.SetAutoEnabled(enabled)
	return nil
}

func (p *PlatformService) SetHideFromScreenshots(enabled bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.HideFromScreenshots = enabled
		return nil
	}); err != nil {
		return err
	}
	screenprivacy.SetEnabled(enabled)
	return nil
}

func (p *PlatformService) SetDesktopHomeShortcut(create bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return winutil.SetHomeDesktopShortcut(create)
}
