//go:build windows

package winutil

import (
	"os"
	"path/filepath"
)

// HomeDesktopShortcutName is the fixed .lnk basename for the app home shortcut.
const HomeDesktopShortcutName = "XinSteamSwitcher.lnk"

// LegacyHomeDesktopShortcutName is the pre-rename desktop shortcut. It is
// recognised as ours and removed whenever the shortcut is synced, so the
// desktop never carries both.
const LegacyHomeDesktopShortcutName = "TcNo Account Switcher.lnk"

// HomeDesktopShortcutExists reports whether our home shortcut exists on any searched Desktop.
func HomeDesktopShortcutExists() bool {
	for _, name := range []string{HomeDesktopShortcutName, LegacyHomeDesktopShortcutName} {
		for _, dir := range DesktopSearchDirs() {
			if st, err := os.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
				return true
			}
		}
	}
	return false
}

func removeLegacyHomeDesktopShortcut() {
	for _, dir := range DesktopSearchDirs() {
		_ = os.Remove(filepath.Join(dir, LegacyHomeDesktopShortcutName))
	}
}

// SetHomeDesktopShortcut creates or removes the home shortcut on the user's Desktop.
func SetHomeDesktopShortcut(create bool) error {
	removeLegacyHomeDesktopShortcut()
	if !create {
		for _, dir := range DesktopSearchDirs() {
			_ = os.Remove(filepath.Join(dir, HomeDesktopShortcutName))
		}
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self = filepath.Clean(self)
	dir, err := DesktopWriteDir()
	if err != nil {
		return err
	}
	out := filepath.Join(dir, HomeDesktopShortcutName)
	workDir := filepath.Dir(self)
	desc := "XinSteamSwitcher — Home"
	icon := self + ",0"
	return WriteShortcutLnk(out, self, "", workDir, desc, icon, ShortcutAppUserModelID("home"))
}
