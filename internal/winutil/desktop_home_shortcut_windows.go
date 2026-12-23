//go:build windows

package winutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// homeShortcutOwnedByUs reports whether the .lnk at path targets
// one of our exe names. A same-named shortcut the user made to
// something else - including a deleted something else - is not ours
// to count, overwrite, or delete (audit6 Medium).
func homeShortcutOwnedByUs(path string) bool {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return false
	}
	target, _, _, err := ReadLnkShortcut(path)
	if err != nil || strings.TrimSpace(target) == "" {
		return false
	}
	base := filepath.Base(strings.ReplaceAll(target, "/", `\`))
	return strings.EqualFold(base, "XinSteamSwitcher.exe") ||
		strings.EqualFold(base, "TcNo-Acc-Switcher.exe")
}

// homeShortcutTarget returns the shortcut's target, or "".
func homeShortcutTarget(path string) string {
	target, _, _, err := ReadLnkShortcut(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(target)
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
			if homeShortcutOwnedByUs(p) {
				return true
			}
		}
	}
	return false
}

func removeLegacyHomeDesktopShortcut() error {
	var errs []error
	for _, dir := range DesktopSearchDirs() {
		p := filepath.Join(dir, LegacyHomeDesktopShortcutName)
		if homeShortcutOwnedByUs(p) {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// SetHomeDesktopShortcut creates or removes the home shortcut on the user's Desktop.
func SetHomeDesktopShortcut(create bool) error {
	legacyErr := removeLegacyHomeDesktopShortcut()
	if !create {
		// Off reports failure instead of claiming the shortcut is
		// gone while it still sits on the Desktop.
		var errs []error
		if legacyErr != nil {
			errs = append(errs, legacyErr)
		}
		for _, dir := range DesktopSearchDirs() {
			p := filepath.Join(dir, HomeDesktopShortcutName)
			if homeShortcutOwnedByUs(p) {
				if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
					errs = append(errs, err)
				}
			}
		}
		return errors.Join(errs...)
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
	if st, err := os.Lstat(out); err == nil {
		if !st.Mode().IsRegular() || !homeShortcutOwnedByUs(out) {
			return fmt.Errorf("a different shortcut named %q already exists on the Desktop", HomeDesktopShortcutName)
		}
		// Ours by name but pointing at another existing copy:
		// overwriting it would steal that copy's shortcut.
		if target := homeShortcutTarget(out); target != "" &&
			!strings.EqualFold(filepath.Clean(target), self) {
			if _, err := os.Stat(target); err == nil {
				return fmt.Errorf("the Desktop shortcut %q points at another copy (%s); remove it manually to recreate it here", HomeDesktopShortcutName, target)
			}
		}
	}
	workDir := filepath.Dir(self)
	desc := "XinSteamSwitcher — Home"
	icon := self + ",0"
	if err := WriteShortcutLnk(out, self, "", workDir, desc, icon, ShortcutAppUserModelID("home")); err != nil {
		return err
	}
	return legacyErr
}
