package platform

import (
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/appclient"
	"XinSteamSwitcher/internal/screenprivacy"
	"XinSteamSwitcher/internal/stats"
	"XinSteamSwitcher/internal/streamer"
	"XinSteamSwitcher/internal/winutil"
)

func (p *PlatformService) SetLanguage(code string) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.Language = strings.TrimSpace(code)
		if s.Language == "" {
			s.Language = "en-US"
		}
		return nil
	})
}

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
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self = filepath.Clean(self)

	err = p.withSettingsWrite(func(s *AppSettings) error {
		s.ProtocolEnabled = enabled
		return nil
	})
	if err != nil {
		return err
	}

	if enabled {
		return winutil.RegisterProtocol(self)
	}
	_ = winutil.UnregisterProtocol()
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

func (p *PlatformService) SetStartTrayWithWindows(enabled bool) error {
	var elevated bool
	err := p.withSettingsWrite(func(s *AppSettings) error {
		s.StartTrayWithWindows = enabled
		elevated = s.AlwaysRunAsAdmin
		return nil
	})
	if err != nil {
		return err
	}
	return SetAutostartPreference(enabled, elevated)
}

// SetAlwaysRunAsAdmin stores the preference and re-registers Windows startup,
// which has to switch between a Run entry and an elevated logon task. It does not
// elevate the running process; the frontend offers that restart.
func (p *PlatformService) SetAlwaysRunAsAdmin(enabled bool) error {
	var startTray bool
	err := p.withSettingsWrite(func(s *AppSettings) error {
		s.AlwaysRunAsAdmin = enabled
		startTray = s.StartTrayWithWindows
		return nil
	})
	if err != nil {
		return err
	}
	return SetAutostartPreference(startTray, enabled)
}

func (p *PlatformService) SetStartProgramCentered(enabled bool) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.StartProgramCentered = enabled
		return nil
	})
}

func (p *PlatformService) SetStreamerMode(enabled bool) error {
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
	if err := p.withSettingsWrite(func(s *AppSettings) error {
		s.HideFromScreenshots = enabled
		return nil
	}); err != nil {
		return err
	}
	screenprivacy.SetEnabled(enabled)
	return nil
}

func (p *PlatformService) SetAnimationsEnabled(enabled bool) error {
	return p.withSettingsWrite(func(s *AppSettings) error {
		s.AnimationsEnabled = enabled
		return nil
	})
}

func (p *PlatformService) SetDesktopHomeShortcut(create bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return winutil.SetHomeDesktopShortcut(create)
}
