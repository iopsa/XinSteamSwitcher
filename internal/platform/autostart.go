package platform

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/winutil"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const autostartIdentifier = "id.xinu.xinsteamswitcher"

// legacyAutostartIdentifier is the pre-rename identifier. Entries registered
// under it are removed whenever autostart is synced, so sign-in never
// launches both the old and new app.
const legacyAutostartIdentifier = "co.tcno.acc-switcher"

var errAutostartAppUnavailable = errors.New("application is not available")

func SetAutostartPreference(enabled, elevated bool) error {
	// Explicit settings toggle: this copy takes ownership.
	return syncAutostartPreference(application.Get(), enabled, elevated, true)
}

// SyncAutostartPreference reconciles both Windows startup mechanisms with the
// preferences: a plain Run entry, and - when the app should always run as admin -
// a logon scheduled task, which is the only way to start elevated without a UAC
// prompt at every sign-in. Exactly one of the two is left in place.
func SyncAutostartPreference(app *application.App, enabled, elevated bool) error {
	// Every-launch sync: never steal a registration another existing
	// copy made for itself.
	return syncAutostartPreference(app, enabled, elevated, false)
}

func syncAutostartPreference(app *application.App, enabled, elevated, force bool) error {
	removeLegacyAutostartEntries()
	if runtime.GOOS == "windows" {
		return syncWindowsAutostart(app, enabled, elevated, force)
	}
	// Ownership gate (non-Windows): an entry pointing at another
	// existing copy is that copy's registration. An every-launch
	// sync must neither overwrite it nor delete it on "off".
	if !force {
		if other := autostartEntryOwnedByOther(); other {
			return nil
		}
	}
	err := applyWailsAutostart(app, enabled)
	if err == nil {
		if !enabled {
			// Off must really be off: verify the entry is gone,
			// removing a leftover only when it references us.
			if path := autostartEntryPath(); path != "" {
				if _, statErr := os.Lstat(path); statErr == nil {
					removeLegacyAutostartFile(path)
					if _, statErr := os.Lstat(path); statErr == nil {
						return errors.New("autostart entry still exists after disabling")
					}
				}
			}
		}
		return nil
	}
	if errors.Is(err, application.ErrAutostartNotSupported) && !enabled {
		return nil // nothing was ever registered on this platform
	}
	// Enabling on a platform without autostart support used to report
	// success while registering nothing.
	return err
}

// removeLegacyAutostartEntries best-effort clears pre-rename sign-in entries:
// the Windows Run values, the Linux autostart desktop file, and the macOS
// LaunchAgent, all registered under the old identifier/name.
func removeLegacyAutostartEntries() {
	switch runtime.GOOS {
	case "windows":
		// Handled inside the Windows sync, where the ownership
		// gate knows this exe and whether the toggle is explicit.
	case "linux":
		if cfg, err := os.UserConfigDir(); err == nil {
			removeLegacyAutostartFile(filepath.Join(cfg, "autostart", legacyAutostartIdentifier+".desktop"))
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			removeLegacyAutostartFile(filepath.Join(home, "Library", "LaunchAgents", legacyAutostartIdentifier+".plist"))
		}
	}
}

func syncWindowsAutostart(app *application.App, enabled, elevated, force bool) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self = filepath.Clean(self)

	// Every-launch sync never steals or dismantles another copy's
	// registration, whichever mechanism it used.
	if enabled && !force {
		if winutil.RunEntryOwnedByOther(self) {
			return nil
		}
		if owned, err := winutil.StartupTrayTaskOwnedByOther(self); err != nil {
			log.Printf("autostart: cannot check startup task ownership, leaving registrations alone: %v", err)
			return nil
		} else if owned {
			return nil
		}
	}

	wantTask := enabled && elevated
	// Registering the task needs elevation, so it fails on every
	// unelevated run; the Run entry below covers that and the next
	// elevated start reconciles the pair. Removing the task failing is
	// different: when autostart is being turned off (or de-elevated), a
	// leftover task would keep launching the app at sign-in, so that
	// failure must be reported instead of a false success.
	taskErr := winutil.SetStartupTrayTask(self, wantTask, force)
	if taskErr != nil {
		log.Printf("autostart: scheduled task (elevated startup): %v", taskErr)
	}

	// One canonical Run entry, written directly - not through Wails,
	// whose identifier-named entry sat beside the fallback name and
	// survived an "off" that only cleared one of them (audit6 High).
	// A Run entry cannot start elevated, so it stays the fallback
	// when the task could not be registered: a UAC prompt at sign-in
	// beats not starting at all.
	wantRunEntry := enabled && (!wantTask ||
		(taskErr != nil && !errors.Is(taskErr, winutil.ErrAutostartCleanupIncomplete)))
	runErr := winutil.SetRunAtStartupTray(self, wantRunEntry, force)
	if runErr != nil {
		if taskErr != nil && !wantTask {
			return errors.Join(taskErr, runErr)
		}
		return runErr
	}
	if taskErr != nil && !wantTask {
		return taskErr
	}
	if errors.Is(taskErr, winutil.ErrAutostartCleanupIncomplete) {
		return taskErr
	}
	return nil
}

func applyWailsAutostart(app *application.App, enabled bool) error {
	if app == nil {
		return errAutostartAppUnavailable
	}
	if !enabled {
		return app.Autostart.Disable()
	}
	return app.Autostart.EnableWithOptions(application.AutostartOptions{
		Identifier: autostartIdentifier,
		Arguments:  []string{"-tray"},
	})
}

// removeLegacyAutostartFile deletes a pre-rename autostart file only
// when its contents still reference the legacy or renamed app; a file
// some other program placed under that name is left alone.
func removeLegacyAutostartFile(path string) {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return
	}
	data, err := fsutil.ReadFileLimit(path, 64<<10)
	if err != nil {
		return
	}
	// Only a file whose launch command references the legacy/renamed
	// app is ours: a substring anywhere (a comment, a description)
	// used to condemn another program's same-named entry.
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "exec=") || strings.Contains(lower, "<string>") {
			if strings.Contains(line, "TcNo") || strings.Contains(line, "XinSteamSwitcher") ||
				strings.Contains(line, "xinsteamswitcher") {
				_ = os.Remove(path)
				return
			}
		}
	}
}

// autostartEntryPath is where Wails registers this app's sign-in
// entry on Linux/macOS (empty elsewhere).
func autostartEntryPath() string {
	switch runtime.GOOS {
	case "linux":
		if cfg, err := os.UserConfigDir(); err == nil {
			return filepath.Join(cfg, "autostart", autostartIdentifier+".desktop")
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "Library", "LaunchAgents", autostartIdentifier+".plist")
		}
	}
	return ""
}

// autostartEntryOwnedByOther reports whether the registered entry's
// launch command references an existing executable that is not this
// copy. Unreadable entries count as someone else's.
func autostartEntryOwnedByOther() bool {
	path := autostartEntryPath()
	if path == "" {
		return false
	}
	st, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if !st.Mode().IsRegular() {
		return true
	}
	data, err := fsutil.ReadFileLimit(path, 64<<10)
	if err != nil {
		return true
	}
	self, err := os.Executable()
	if err != nil {
		return true
	}
	self = filepath.Clean(self)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		var cmd string
		switch {
		case strings.HasPrefix(lower, "exec="):
			cmd = strings.TrimSpace(line[len("exec="):])
		case strings.Contains(lower, "<string>"):
			cmd = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "<string>"), "</string>"))
		default:
			continue
		}
		fields := strings.Fields(cmd)
		if len(fields) == 0 {
			continue
		}
		target := strings.Trim(fields[0], `"'`)
		if target == "" || strings.EqualFold(filepath.Clean(target), self) {
			continue
		}
		if _, err := os.Stat(target); err == nil {
			return true
		}
	}
	return false
}
