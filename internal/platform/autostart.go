package platform

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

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
	err := applyWailsAutostart(app, enabled)
	if err == nil {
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
		winutil.ClearLegacyRunEntries()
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

	// A Run entry cannot start elevated, so it stays the fallback: a UAC prompt
	// at sign-in beats not starting at all.
	wantRunEntry := enabled && (!wantTask || taskErr != nil)
	if wantRunEntry && !force && winutil.RunEntryOwnedByOther(self) {
		// Another copy owns sign-in launch; leave it (and do not add
		// a second entry beside it).
		return nil
	}
	if err := setWindowsRunEntry(app, wantRunEntry, force); err != nil {
		return err
	}
	if taskErr != nil && !wantTask {
		return taskErr
	}
	return nil
}

func setWindowsRunEntry(app *application.App, enabled, force bool) error {
	err := applyWailsAutostart(app, enabled)
	if err == nil {
		return nil
	}
	if errors.Is(err, errAutostartAppUnavailable) || errors.Is(err, application.ErrAutostartNotSupported) {
		return syncWindowsAutostartFallback(enabled, force)
	}
	return err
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

func syncWindowsAutostartFallback(enabled, force bool) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return winutil.SetRunAtStartupTray(filepath.Clean(self), enabled, force)
}

// removeLegacyAutostartFile deletes a pre-rename autostart file only
// when its contents still reference the legacy or renamed app; a file
// some other program placed under that name is left alone.
func removeLegacyAutostartFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	text := string(data)
	if strings.Contains(text, "TcNo") || strings.Contains(text, "XinSteamSwitcher") ||
		strings.Contains(text, "xinsteamswitcher") {
		_ = os.Remove(path)
	}
}
