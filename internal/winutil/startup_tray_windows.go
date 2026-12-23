//go:build windows

package winutil

import (
	"fmt"
	"path/filepath"
	"strings"
)

// RunValueNameStartupTray is the HKCU Run value used for "start with Windows" (-tray).
const RunValueNameStartupTray = "XinSteamSwitcher"

const runKeyStartupTray = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run:` + RunValueNameStartupTray

// LegacyRunValueNameStartupTray is the pre-rename Run value. It is cleared
// whenever the new entry is synced so sign-in never launches both apps.
const LegacyRunValueNameStartupTray = "TcNoAccSwitcher"

const legacyRunKeyStartupTray = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run:` + LegacyRunValueNameStartupTray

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

// clearRunEntryIfOwned deletes a Run value only when its command is
// owned per the given check: syncing this copy's autostart-off must not
// delete the entry another copy registered for itself.
func clearRunEntryIfOwned(encoded string, owned func(string) bool) error {
	v, _, err := RegistryRead(encoded)
	if err != nil {
		if RegistryDeleteIsNotExist(err) {
			return nil
		}
		return nil // unreadable: leave it rather than guess
	}
	cmd, _ := v.(string)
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
		_ = clearRunEntryIfOwned(`HKCU\Software\Microsoft\Windows\CurrentVersion\Run:`+name,
			func(cmd string) bool {
				return commandOwnedByExeNames(cmd, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe")
			})
	}
}

// SetRunAtStartupTray registers or removes the current-user Run entry for tray startup.
func SetRunAtStartupTray(exePath string, enabled, force bool) error {
	ClearLegacyRunEntries()
	if enabled && !force && RunEntryOwnedByOther(exePath) {
		return nil
	}
	if !enabled {
		return clearRunEntryIfOwned(runKeyStartupTray, func(cmd string) bool {
			return commandOwnedByExe(cmd, exePath)
		})
	}
	cmd := RunAtStartupTrayCommand(exePath)
	if cmd == "" {
		return fmt.Errorf("empty executable path")
	}
	return RegistryWrite(runKeyStartupTray, cmd)
}

// RunEntryOwnedByOther reports whether a Run entry (ours or the Wails
// identifier name) already points at a different existing copy, so an
// every-launch sync does not steal autostart from that copy.
func RunEntryOwnedByOther(exePath string) bool {
	for _, name := range []string{RunValueNameStartupTray, "id.xinu.xinsteamswitcher"} {
		v, _, err := RegistryRead(`HKCU\Software\Microsoft\Windows\CurrentVersion\Run:` + name)
		if err != nil {
			continue
		}
		cmd, _ := v.(string)
		if cmd != "" && !commandOwnedByExe(cmd, exePath) {
			return true
		}
	}
	return false
}
