package shortcuts

import (
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/winutil"
)

// Service exposes the desktop shortcuts the app still creates: one per Steam
// account (swap to it) and one that opens the Steam switcher page. Game
// shortcuts are gone with the game-reading menu.
type Service struct{}

func NewService() *Service {
	return &Service{}
}

func (s *Service) CreateAccountShortcut(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin string) (ShortcutResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return ShortcutResult{}, err
	}
	return CreateAccountShortcut(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin)
}

func (s *Service) ResolveAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin string) string {
	if security.AppLocked() {
		return ""
	}
	return ResolvedAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin)
}

func (s *Service) CreatePlatformShortcut(platformKey string) (ShortcutResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return ShortcutResult{}, err
	}
	return CreatePlatformShortcut(platformKey)
}

func (s *Service) DeletePlatformShortcut(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	return DeletePlatformShortcut(platformKey)
}

func (s *Service) PlatformShortcutExists(platformKey string) (bool, error) {
	if err := security.RequireUnlocked(); err != nil {
		return false, err
	}
	return PlatformShortcutExists(platformKey)
}

func (s *Service) ReportSVGRenderResult(id, pngBase64, errMsg string) {
	winutil.DeliverSVGRenderResult(id, pngBase64, errMsg)
}
