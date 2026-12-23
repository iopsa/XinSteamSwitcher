//go:build windows

package winutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// homeShortcutOwnedByUs reports whether the .lnk at path targets one
// of our exe names (or a target that no longer exists). A same-named
// shortcut the user made to something else is not ours to count,
// overwrite, or delete (audit5 Medium: shortcut ownership).
func homeShortcutOwnedByUs(path string) bool {
	target, _, _, err := ReadLnkShortcut(path)
	if err != nil || strings.TrimSpace(target) == "" {
		// Unreadable/empty: only treat as ours when it does not exist
		// as a regular file at all.
		_, statErr := os.Stat(path)
		return os.IsNotExist(statErr)
	}
	base := filepath.Base(strings.ReplaceAll(target, "/", `\`))
	if strings.EqualFold(base, "XinSteamSwitcher.exe") ||
		strings.EqualFold(base, "TcNo-Acc-Switcher.exe") {
		return true
	}
	_, statErr := os.Stat(target)
	return os.IsNotExist(statErr)
}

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
			p := filepath.Join(dir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && homeShortcutOwnedByUs(p) {
				return true
			}
		}
	}
	return false
}

func removeLegacyHomeDesktopShortcut() {
	for _, dir := range DesktopSearchDirs() {
		p := filepath.Join(dir, LegacyHomeDesktopShortcutName)
		if homeShortcutOwnedByUs(p) {
			_ = os.Remove(p)
		}
	}
}

// SetHomeDesktopShortcut creates or removes the home shortcut on the user's Desktop.
func SetHomeDesktopShortcut(create bool) error {
	removeLegacyHomeDesktopShortcut()
	if !create {
		for _, dir := range DesktopSearchDirs() {
			p := filepath.Join(dir, HomeDesktopShortcutName)
			if homeShortcutOwnedByUs(p) {
				_ = os.Remove(p)
			}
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
	if st, err := os.Stat(out); err == nil && !st.IsDir() && !homeShortcutOwnedByUs(out) {
		return fmt.Errorf("a different shortcut named %q already exists on the Desktop", HomeDesktopShortcutName)
	}
	workDir := filepath.Dir(self)
	desc := "XinSteamSwitcher — Home"
	icon := self + ",0"
	return WriteShortcutLnk(out, self, "", workDir, desc, icon, ShortcutAppUserModelID("home"))
}
