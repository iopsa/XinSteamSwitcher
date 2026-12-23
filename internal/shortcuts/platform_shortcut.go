package shortcuts

import (
	"fmt"
	"os"
	"path/filepath"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/profileimage"
	"XinSteamSwitcher/internal/winutil"
)

// platformSwitcherLnkName returns the .lnk basename for the "open this platform in XinSteamSwitcher" shortcut.
func platformSwitcherLnkName(platformKey string) (string, error) {
	platformKey, err := requireSteam(platformKey)
	if err != nil {
		return "", err
	}
	return "XinSteamSwitcher - " + sanitizeShortcutFileName(platformKey) + " Switcher.lnk", nil
}

// PlatformShortcutExists reports whether the platform switcher .lnk exists on any of the user's
// Desktop folders — a shortcut written before or after a Known Folder Move still counts.
func PlatformShortcutExists(platformKey string) (bool, error) {
	name, err := platformSwitcherLnkName(platformKey)
	if err != nil {
		return false, err
	}
	for _, dir := range winutil.DesktopSearchDirs() {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err == nil {
			if shortcutTargetsOurExe(p) {
				return true, nil
			}
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return false, nil
}

// CreatePlatformShortcut writes a Desktop .lnk targeting this exe; arguments open the platform page in the app.
func CreatePlatformShortcut(platformKey string) (ShortcutResult, error) {
	var err error
	platformKey, err = requireSteam(platformKey)
	if err != nil {
		return ShortcutResult{}, err
	}

	self, err := os.Executable()
	if err != nil {
		return ShortcutResult{}, err
	}
	self = filepath.Clean(self)

	name, err := platformSwitcherLnkName(platformKey)
	if err != nil {
		return ShortcutResult{}, err
	}
	desktop, err := winutil.DesktopWriteDir()
	if err != nil {
		return ShortcutResult{}, err
	}
	outPath := filepath.Join(desktop, name)

	icon := ""
	if root, err := paths.DataRoot(); err == nil {
		cacheDir := filepath.Join(root, "IconCache")
		if err := os.MkdirAll(cacheDir, 0o755); err == nil {
			icoName := profileimage.PlatformFolder(platformKey) + "_platform.ico"
			icoPath := filepath.Join(cacheDir, icoName)
			if err := winutil.BuildPlatformIcon(platformKey, icoPath); err == nil {
				icon = icoPath + ",0"
			}
		}
	}

	workDir := filepath.Dir(self)
	desc := fmt.Sprintf("XinSteamSwitcher - %s", platformKey)
	argv := platformKey
	appID := winutil.ShortcutAppUserModelID("platform", platformKey)
	if shortcutAlreadyMatches(outPath, self, argv, icon) {
		return ShortcutResult{Path: outPath, AlreadyExisted: true}, nil
	}
	if _, err := os.Lstat(outPath); err == nil && !shortcutTargetsOurExe(outPath) {
		return ShortcutResult{}, fmt.Errorf("a different shortcut named %q already exists on the Desktop", name)
	}
	if err := winutil.WriteShortcutLnk(outPath, self, argv, workDir, desc, icon, appID); err != nil {
		return ShortcutResult{}, err
	}
	return ShortcutResult{Path: outPath}, nil
}

// DeletePlatformShortcut removes the platform .lnk from every Desktop folder it may have landed in.
func DeletePlatformShortcut(platformKey string) error {
	name, err := platformSwitcherLnkName(platformKey)
	if err != nil {
		return err
	}
	for _, dir := range winutil.DesktopSearchDirs() {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err == nil && !shortcutTargetsOurExe(p) {
			continue // not ours to delete
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
