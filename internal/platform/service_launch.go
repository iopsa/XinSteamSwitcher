package platform

import (
	"XinSteamSwitcher/internal/security"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/exeicon"
)

func (p *PlatformService) LaunchPlatform(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	p.mu.RLock()
	steamLauncher := launchSteamExe
	p.mu.RUnlock()
	if steamLauncher == nil {
		return errors.New("steam launcher not configured")
	}
	return steamLauncher()
}

func (p *PlatformService) LaunchPlatformAs(platformKey string, admin bool) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := RequireSteamPlatform(platformKey); err != nil {
		return err
	}
	p.mu.RLock()
	steamLauncherAs := launchSteamExeAs
	steamLauncher := launchSteamExe
	p.mu.RUnlock()
	if steamLauncherAs != nil {
		return steamLauncherAs(admin)
	}
	if steamLauncher == nil {
		return errors.New("steam launcher not configured")
	}
	return steamLauncher()
}

func (p *PlatformService) GetPlatformInstallFolder(platformKey string) (string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.getPlatformInstallFolderUnlocked(platformKey)
}

func (p *PlatformService) OpenPlatformFolder(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	p.mu.RLock()
	folder, err := p.getPlatformInstallFolderUnlocked(platformKey)
	p.mu.RUnlock()
	if err != nil {
		return err
	}
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return fmt.Errorf("install location unknown for %s", strings.TrimSpace(platformKey))
	}
	st, err := os.Stat(folder)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("not a directory: %s", folder)
	}
	return OpenPathInFileManager(folder)
}

func (p *PlatformService) getPlatformInstallFolderUnlocked(platformKey string) (string, error) {
	platformKey = strings.TrimSpace(platformKey)
	if err := RequireSteamPlatform(platformKey); err != nil {
		return "", err
	}
	platformKey = SteamPlatformName
	exeDir, err := ResolveExeDir()
	if err != nil {
		return "", err
	}
	settings, err := loadSettings(exeDir)
	if err != nil {
		return "", err
	}
	raw, err := LoadPlatformsJSON(exeDir)
	if err != nil {
		return "", err
	}
	entry, err := parsePlatformEntry(raw, platformKey)
	if err != nil {
		return "", err
	}
	exeName := primaryExeName(entry)

	if strings.EqualFold(platformKey, "Steam") && resolveSteamExePath != nil {
		if ex, ok := resolveSteamExePath(); ok {
			return filepath.Dir(ex), nil
		}
	}

	if saved := strings.TrimSpace(settings.PlatformExePaths[platformKey]); saved != "" {
		if st, err := os.Stat(saved); err == nil && !st.IsDir() {
			return filepath.Dir(saved), nil
		}
	}

	defExisting := entry.ExeLocationDefault.FirstExistingExe()
	if defExisting != "" {
		return filepath.Dir(defExisting), nil
	}

	if found, ok := findExeViaStartMenuShortcuts(entry, exeName); ok {
		return filepath.Dir(found), nil
	}

	// No existing executable anywhere: report not found ("") rather than the
	// default path, which the settings page would show as the current
	// install location of a Steam that is not there.
	return "", nil
}

func (p *PlatformService) ResolvePlatformExeFullPath(platformKey string) (string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.resolvePlatformExeFullPathUnlocked(platformKey)
}

func (p *PlatformService) resolvePlatformExeFullPathUnlocked(platformKey string) (string, error) {
	platformKey = strings.TrimSpace(platformKey)
	if err := RequireSteamPlatform(platformKey); err != nil {
		return "", err
	}
	platformKey = SteamPlatformName
	exeDir, err := ResolveExeDir()
	if err != nil {
		return "", err
	}
	settings, err := loadSettings(exeDir)
	if err != nil {
		return "", err
	}
	if saved := strings.TrimSpace(settings.PlatformExePaths[platformKey]); saved != "" {
		if st, err := os.Stat(saved); err == nil && !st.IsDir() {
			return filepath.Clean(saved), nil
		}
	}
	if strings.EqualFold(platformKey, "Steam") && resolveSteamExePath != nil {
		if ex, ok := resolveSteamExePath(); ok {
			return filepath.Clean(ex), nil
		}
	}
	raw, err := LoadPlatformsJSON(exeDir)
	if err != nil {
		return "", err
	}
	entry, err := parsePlatformEntry(raw, platformKey)
	if err != nil {
		return "", err
	}
	exeName := primaryExeName(entry)
	if exeName == "" {
		return "", errors.New("could not determine executable name")
	}
	folder, err := p.getPlatformInstallFolderUnlocked(platformKey)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(folder) == "" {
		return "", errors.New("install folder unknown")
	}
	return filepath.Join(folder, exeName), nil
}

func (p *PlatformService) GetPlatformExeIcon(platformKey string) (string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	exe, err := p.resolvePlatformExeFullPathUnlocked(platformKey)
	if err != nil || exe == "" {
		return "", nil
	}
	exeDir, err := ResolveExeDir()
	if err != nil {
		return "", nil
	}
	raw, err := LoadPlatformsJSON(exeDir)
	if err == nil {
		entry, err := parsePlatformEntry(raw, platformKey)
		if err == nil {
			d, err := ParseDescriptor(raw, platformKey)
			if err == nil {
				// Store apps start through explorer.exe, whose icon is not theirs.
				if logo, ok := storeAppLogoForArgs(d.ExeExtraArgs, storeAppPackageRoot); ok {
					if www, err := WwwrootDir(); err == nil {
						if u, err := exeicon.EnsureImageCached(platformKey, "storeapp", logo, www); err == nil {
							return u, nil
						}
					}
				}
			}
			if err == nil && d.Extras.SearchStartMenuForIcon {
				if shortcutPath, ok := findStartMenuIconShortcut(entry); ok {
					www, err := WwwrootDir()
					if err == nil {
						if u, err := exeicon.EnsureShortcutCached(platformKey, filepath.Base(exe), shortcutPath, www); err == nil {
							return u, nil
						}
					}
				}
			}
		}
	}
	www, err := WwwrootDir()
	if err != nil {
		return "", nil
	}
	u, err := exeicon.EnsureCached(platformKey, exe, www)
	if err != nil {
		return "", nil
	}
	return u, nil
}

func (p *PlatformService) HasShortcutMainExe(platformKey string) (bool, error) {
	if err := RequireSteamPlatform(platformKey); err != nil {
		return false, err
	}
	return true, nil
}
