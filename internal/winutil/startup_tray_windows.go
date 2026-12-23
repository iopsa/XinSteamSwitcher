//go:build windows

package winutil

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// RunValueNameStartupTray is the one canonical HKCU Run value used for
// "start with Windows" (-tray). Earlier builds also registered under
// the Wails identifier name and the pre-rename names; those aliases
// are cleaned up (ownership-gated) whenever autostart is synced, so
// exactly one entry - this one - can launch the app at sign-in
// (audit6 High: one canonical name, off really means off).
const RunValueNameStartupTray = "XinSteamSwitcher"

const runKeyStartupTray = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run:` + RunValueNameStartupTray

// LegacyRunValueNameStartupTray is the pre-rename Run value.
const LegacyRunValueNameStartupTray = "TcNoAccSwitcher"

// autostartRunAliases are every non-canonical Run value name a build
// of this app has ever registered under.
var autostartRunAliases = []string{
	"id.xinu.xinsteamswitcher",
	LegacyRunValueNameStartupTray,
	"co.tcno.acc-switcher",
}

// RunCommandTrayArgs is appended after the quoted executable for startup-tray mode.
const RunCommandTrayArgs = "-tray"

// RunAtStartupTrayCommand returns the full Run registry string: "path\to\exe" -tray
func RunAtStartupTrayCommand(exePath string) string {
	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "" {
		return ""
	}
	return fmt.Sprintf(`"%s" `+RunCommandTrayArgs, exePath)
}

func runValueKey(name string) string {
	return `HKCU\Software\Microsoft\Windows\CurrentVersion\Run:` + name
}

// autostartEntryDeletable reports whether a registered command may be
// removed by this copy: it points at this exe, at a target that no
// longer exists, or - only on an explicit settings toggle (force) -
// at another copy of this app. A command pointing at some other
// program that squatted the name is never ours to delete.
func autostartEntryDeletable(cmd, exePath string, force bool) bool {
	if commandOwnedByExe(cmd, exePath) {
		return true
	}
	return force && commandOwnedByExeNames(cmd, "XinSteamSwitcher.exe", "TcNo-Acc-Switcher.exe")
}

// clearRunEntryIfOwned deletes a Run value only when its command is
// owned per the given check. A read failure is reported, not treated
// as "nothing there": turning autostart off used to report success
// while an unreadable entry kept launching the app (audit6).
func clearRunEntryIfOwned(encoded string, owned func(string) bool) error {
	v, _, err := RegistryRead(encoded)
	if err != nil {
		if RegistryDeleteIsNotExist(err) {
			return nil
		}
		return err
	}
	cmd, ok := v.(string)
	if !ok {
		return fmt.Errorf("autostart entry %s is not a string; leaving it alone", encoded)
	}
	if !owned(cmd) {
		return nil
	}
	return RegistryWrite(encoded, "")
}

// ClearLegacyRunEntries removes pre-rename Run values that still point
// at a legacy (or renamed) exe. A value some other program claimed is
// left alone.
func ClearLegacyRunEntries() {
	for _, name := range []string{LegacyRunValueNameStartupTray, "co.tcno.acc-switcher"} {
		_ = clearRunEntryIfOwned(runValueKey(name),
			func(cmd string) bool {
				return commandOwnedByExeNames(cmd, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe")
			})
	}
}

// SetRunAtStartupTray registers or removes the canonical Run entry.
// Enabling writes only the canonical name and removes every alias
// this copy may remove; disabling removes the canonical entry and
// all aliases under the same ownership gate, so no leftover name
// keeps launching the app after the user turned autostart off.
func SetRunAtStartupTray(exePath string, enabled, force bool) error {
	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "" {
		return fmt.Errorf("empty executable path")
	}
	if enabled && !force && RunEntryOwnedByOther(exePath) {
		return nil
	}
	deletable := func(cmd string) bool { return autostartEntryDeletable(cmd, exePath, force) }
	var errs []error
	if enabled {
		// Never overwrite a canonical entry squatted by another
		// program, even on an explicit toggle: report the conflict
		// instead of stealing the name.
		if v, _, err := RegistryRead(runKeyStartupTray); err == nil {
			if cmd, ok := v.(string); ok && strings.TrimSpace(cmd) != "" && !deletable(cmd) {
				return fmt.Errorf("autostart entry %q already points at another program (%s); remove it manually to enable autostart", RunValueNameStartupTray, parseCommandExe(cmd))
			}
		} else if !RegistryDeleteIsNotExist(err) {
			return err
		}
		cmd := RunAtStartupTrayCommand(exePath)
		if err := RegistryWrite(runKeyStartupTray, cmd); err != nil {
			return err
		}
	} else {
		if err := clearRunEntryIfOwned(runKeyStartupTray, deletable); err != nil {
			errs = append(errs, err)
		}
	}
	for _, name := range autostartRunAliases {
		if err := clearRunEntryIfOwned(runValueKey(name), deletable); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// RunEntryOwnedByOther reports whether a Run entry (canonical or any
// alias) already points at a different existing copy, so an
// every-launch sync does not steal autostart from that copy. An
// unreadable entry counts as owned by someone else: guessing
// otherwise could overwrite a registration we could not inspect.
func RunEntryOwnedByOther(exePath string) bool {
	for _, name := range append([]string{RunValueNameStartupTray}, autostartRunAliases...) {
		v, _, err := RegistryRead(runValueKey(name))
		if err != nil {
			if RegistryDeleteIsNotExist(err) {
				continue
			}
			return true
		}
		cmd, ok := v.(string)
		if !ok {
			return true
		}
		if cmd != "" && !commandOwnedByExe(cmd, exePath) {
			return true
		}
	}
	return false
}
