package steam

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"XinSteamSwitcher/internal/actionlog"
	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/stats"
	"XinSteamSwitcher/internal/swapgate"
	"XinSteamSwitcher/internal/tray"
	"XinSteamSwitcher/internal/winutil"
)

// steamKillNames are the client processes a switch closes, gracefully
// first and by force if they linger. The Steam Client Service is
// deliberately not one of them: stopping it needs administrator rights,
// it does not own loginusers.vdf, and leaving it running is how Steam's
// own account switching works. Listing it made every unelevated switch
// fail with "stop service Steam Client Service: Access is denied" after
// Steam had already begun shutting down.
var steamKillNames = []string{
	"steam.exe",
	"steamwebhelper.exe",
	"GameOverlayUI.exe",
}

const steamOfflineLaunchArg = "-offline"

// SwapToAccount: empty steamID64 clears AutoLoginUser (Add New). personaState -1 uses Steam_OverrideState; < -1 skips localconfig persona edit. extraLaunchArgs append after settings argv.
func SwapToAccount(steamID64 string, personaState int, extraLaunchArgs []string) (err error) {
	// One swap at a time across GUI, tray and forwarded CLI, and none once a
	// quit has begun: the quit waits on this gate instead of killing the
	// process between closing Steam and relaunching it.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return gateErr
	}
	defer releaseSwap()
	attempt := actionlog.BeginSwitch("Steam", steamID64)
	attempt.Account(steamDiagnosticIDs(steamID64, "", "")...)
	result := "incomplete"
	defer func() { attempt.Finish(result, err) }()
	attempt.Next("require_unlocked")
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			platform.EmitActionBarStatusI18n("Status_FailedLog")
			return
		}
		platform.EmitActionBarStatus("")
	}()
	platform.EmitActionBarStatusI18n("Status_Init")

	attempt.Next("load_settings")
	st, err := LoadSettings()
	if err != nil {
		return err
	}
	attempt.Note(map[string]any{
		"flow": "steam_client_switch", "auto_start": st.AutoStart,
		"offline": steamOfflineModeEnabled(st), "closing_method": st.ClosingMethod,
		"run_as_admin": st.RunAsAdmin, "app_elevated": winutil.IsProcessElevated(),
		"show_account_chooser": st.ShowSteamSwitcher, "extra_argument_count": len(extraLaunchArgs),
	})
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return err
	}
	app, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return err
	}
	attempt.Next("resolve_install")
	root, err := ResolveInstallFolder(exeDir, st, app, raw)
	if err != nil {
		return err
	}
	// The root the account list was built from, not just the configured one: a
	// swap has to write the same loginusers.vdf the listed accounts were read
	// out of, or it would create a second one beside a Steam nobody runs.
	root = accountsRoot(root)
	if root == "" {
		return fmt.Errorf("steam install folder not found")
	}
	attempt.Note(map[string]any{"steam_root": root, "steam_process_observed_before": steamIsRunning()})
	recordSteamSwitchState(attempt, root, steamID64, false)

	if tr := strings.TrimSpace(steamID64); tr != "" && len(extraLaunchArgs) == 0 {
		if users, readErr := ParseLoginUsers(LoginUsersPath(root)); readErr == nil {
			if shouldSkipMatchingAccount(ActiveSessionSteamID64(users), tr, steamIsRunning()) {
				result = "skipped_matching_account_markers"
				return nil
			}
		}
	}

	// Before anything is closed: a switch that cannot produce a login name has
	// nothing to write, and finding that out after the kill left the user with
	// Steam restarted and no account selected.
	attempt.Next("preflight_target")
	if err := preflightSwitchTarget(root, strings.TrimSpace(steamID64)); err != nil {
		return err
	}
	pS := personaState
	if pS == -1 {
		pS = st.SteamOverrideState
	}
	gameMode := platform.InGamescopeSession()
	attempt.Note(map[string]any{"game_mode": gameMode})
	// Everything below closes Steam, and in Game Mode this process is inside
	// Steam's tree and dies with it - before any of the writing happens. The
	// helper is outside that tree and finishes the job.
	if shouldHandOffSwitch(gameMode, runningAsSwitchHelper()) {
		attempt.Next("handoff_helper")
		err = handOffSwitch(root, steamID64, pS, extraLaunchArgs)
		if err == nil {
			result = "handed_off_to_helper"
		}
		return err
	}

	attempt.Next("close_steam")
	platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatform", "Steam")
	if err := winutil.ErrIfCannotKill(steamKillNames, winutil.ClosingMethod(st.ClosingMethod)); err != nil {
		platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatformFailed", "Steam")
		return err
	}
	stopSteamLaunchWatch()
	if closeErr := winutil.KillByNameWithOpts(steamKillNames, winutil.ClosingMethod(st.ClosingMethod), nativeQuitOpts(root)); closeErr != nil {
		// A Steam that did not close still owns loginusers.vdf and will
		// rewrite it on exit. Writing under it and launching a second
		// instance reported success while the old account stayed active.
		attempt.Warning("close_steam", closeErr)
		steamLog().Warn("kill steam processes", slog.Any("err", closeErr))
		platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatformFailed", "Steam")
		return fmt.Errorf("close Steam before switching: %w", closeErr)
	}
	attempt.Note(map[string]any{"steam_process_observed_after_close": steamIsRunning()})
	if steamIsRunning() {
		// KillByName already confirms every target image exited; this is
		// the last guard before loginusers.vdf changes hands, in case
		// Steam relaunched itself during the close. Writing under a
		// live Steam would be undone on its exit.
		platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatformFailed", "Steam")
		return fmt.Errorf("close Steam before switching: steam.exe is still running")
	}

	attempt.Next("update_login")
	platform.EmitActionBarStatusI18n("Status_ActionBar_UpdatingSteamLogin")
	if err := writeLoginUsersAndAutoLogin(root, steamID64, steamOfflineModeEnabled(st)); err != nil {
		return err
	}
	attempt.Next("verify_login_file")
	recordSteamSwitchState(attempt, root, steamID64, true)

	attempt.Next("update_preferences")
	// Preference failures are not warnings to swallow: the switch used to
	// report success with the persona/chooser unchanged. They are
	// collected and returned after the launch, so Steam still comes back
	// up on the new account instead of staying closed over a preference.
	var preferenceErrs []error
	if preferenceErr := setShowSteamSwitcher(root, st.ShowSteamSwitcher); preferenceErr != nil {
		attempt.Warning("account_chooser_setting", preferenceErr)
		steamLog().Warn("config.vdf AlwaysShowUserChooser", slog.Any("err", preferenceErr))
		preferenceErrs = append(preferenceErrs, fmt.Errorf("account chooser setting: %w", preferenceErr))
	}
	if pS >= 0 && strings.TrimSpace(steamID64) != "" {
		platform.EmitActionBarStatusI18n("Status_ActionBar_UpdatingSteamPersona")
		platform.EmitActionBarStatusI18nVars("Status_UpdatingFile", map[string]string{"file": "localconfig.vdf"})
		if personaErr := setPersonaStateLocalConfig(root, steamID64, pS); personaErr != nil {
			attempt.Warning("persona_setting", personaErr)
			steamLog().Warn("localconfig ePersonaState", slog.Any("err", personaErr))
			preferenceErrs = append(preferenceErrs, fmt.Errorf("persona state: %w", personaErr))
		}
	}

	// MRU and stats are recorded only once the switch has actually
	// landed (below): recording them here counted switches whose launch
	// then failed, and a stats failure aborted before Steam relaunched.
	recordSwitch := func() {
		attempt.Next("record_switch")
		RecordTrayRecentAfterSwap(steamID64)
		if err := stats.IncrementSwitches("Steam"); err != nil {
			steamLog().Warn("switch stats", slog.Any("err", err))
		}
	}

	if !startsSteamAfterSwap(st.AutoStart, gameMode) {
		attempt.Note(map[string]any{"launch": "skipped_auto_start_disabled"})
		recordSwitch()
		result = "settings_applied_launch_disabled"
		tray.MaybeHideMainWindow()
		if len(preferenceErrs) > 0 {
			return errors.Join(preferenceErrs...)
		}
		return nil
	}

	attempt.Next("launch_steam")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", "Steam")
	args := buildSteamArgs(st, extraLaunchArgs)
	exe := SteamExePath(root)
	opts := winutil.StartOpts{
		Admin:         st.RunAsAdmin,
		HideWindow:    false,
		WorkingDir:    root,
		AsDesktopUser: winutil.IsProcessElevated() && !st.RunAsAdmin,
	}
	attempt.Note(map[string]any{"executable": exe, "argument_count": len(args), "as_desktop_user": opts.AsDesktopUser})
	if err := launchSteamVerified(exe, args, opts); err != nil {
		return err
	}
	watchSteamLaunch(exe, args, opts)
	recordSwitch()
	attempt.Note(map[string]any{"steam_process_observed_after_launch": steamIsRunning()})
	result = "launch_verified_login_unverified"
	tray.MaybeHideMainWindow()
	if len(preferenceErrs) > 0 {
		return errors.Join(preferenceErrs...)
	}
	return nil
}

// shouldSkipMatchingAccount reports whether a switch to the already-active
// account is a no-op. It is only one while Steam is running: with Steam
// closed, clicking the active account is a retry that must launch it, and
// returning success without launching was a false success.
func shouldSkipMatchingAccount(activeID64, targetID64 string, steamRunning bool) bool {
	activeID64 = strings.TrimSpace(activeID64)
	targetID64 = strings.TrimSpace(targetID64)
	return steamRunning && activeID64 != "" && targetID64 != "" &&
		strings.EqualFold(activeID64, targetID64)
}

func LaunchSteamOnly(extraLaunchArgs []string) error {
	// Same gate as a swap: LaunchPlatform reaches here without the service
	// mutex, and launching Steam mid-swap raced its close/write/relaunch.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return gateErr
	}
	defer releaseSwap()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer platform.EmitActionBarStatus("")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", "Steam")

	st, err := LoadSettings()
	if err != nil {
		return err
	}
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return err
	}
	app, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return err
	}
	root, err := ResolveInstallFolder(exeDir, st, app, raw)
	if err != nil {
		return err
	}
	if root == "" {
		return fmt.Errorf("steam install folder not found")
	}
	syncManualOfflineMode(root, st, extraLaunchArgs)
	args := buildSteamArgs(st, extraLaunchArgs)
	exe := SteamExePath(root)
	opts := winutil.StartOpts{
		Admin:         st.RunAsAdmin,
		HideWindow:    false,
		WorkingDir:    root,
		AsDesktopUser: winutil.IsProcessElevated() && !st.RunAsAdmin,
	}
	return winutil.Start(exe, args, opts)
}

func LaunchSteamOnlyAs(forceAdmin bool, extraLaunchArgs []string) error {
	// Same gate as a swap: LaunchPlatform reaches here without the service
	// mutex, and launching Steam mid-swap raced its close/write/relaunch.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return gateErr
	}
	defer releaseSwap()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer platform.EmitActionBarStatus("")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", "Steam")

	st, err := LoadSettings()
	if err != nil {
		return err
	}
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return err
	}
	app, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return err
	}
	root, err := ResolveInstallFolder(exeDir, st, app, raw)
	if err != nil {
		return err
	}
	if root == "" {
		return fmt.Errorf("steam install folder not found")
	}
	syncManualOfflineMode(root, st, extraLaunchArgs)
	args := buildSteamArgs(st, extraLaunchArgs)
	exe := SteamExePath(root)
	admin := st.RunAsAdmin
	if forceAdmin {
		admin = true
	}
	opts := winutil.StartOpts{
		Admin:         admin,
		HideWindow:    false,
		WorkingDir:    root,
		AsDesktopUser: winutil.IsProcessElevated() && !admin,
	}
	return winutil.Start(exe, args, opts)
}

func buildSteamArgs(st Settings, extraLaunchArgs []string) []string {
	args := append([]string{}, platform.LaunchArgTokens(st.LaunchArguments)...)
	if len(extraLaunchArgs) > 0 {
		args = append(args, extraLaunchArgs...)
	}
	return args
}

func steamOfflineModeEnabled(st Settings) bool {
	return platform.HasLaunchArgToken(st.LaunchArguments, steamOfflineLaunchArg)
}

// syncManualOfflineMode mirrors the -offline flag into loginusers.vdf for a
// manual launch, the way a switch does for its target. Passing -offline
// alone left WantsOfflineMode at whatever the last switch set, so Steam
// could come up online (or stay offline) against the toggle. Only the
// active account is touched, only while Steam is not running (a running
// Steam owns the file and would overwrite it on exit), and only on change.
func syncManualOfflineMode(steamRoot string, st Settings, extraLaunchArgs []string) {
	if steamIsRunning() {
		return
	}
	offline := steamOfflineModeEnabled(st) ||
		platform.HasLaunchArgToken(strings.Join(extraLaunchArgs, " "), steamOfflineLaunchArg)
	loginPath := LoginUsersPath(accountsRoot(steamRoot))
	users, err := ParseLoginUsers(loginPath)
	if err != nil {
		return
	}
	active := ActiveSessionSteamID64(users)
	if active == "" {
		return
	}
	want, skip := "0", "0"
	if offline {
		want, skip = "1", "1"
	}
	changed := false
	for i := range users {
		if strings.TrimSpace(users[i].SteamID64) != active {
			continue
		}
		if users[i].WantsOffline != want || users[i].SkipOfflineWarn != skip {
			users[i].WantsOffline = want
			users[i].SkipOfflineWarn = skip
			changed = true
		}
	}
	if !changed {
		return
	}
	out := KeyValueToText(LoginUsersToKeyValue(users))
	if err := fsutil.WriteFileAtomic(loginPath, out, 0o644); err != nil {
		steamLog().Warn("manual launch offline sync", slog.Any("err", err))
	}
}

func writeLoginUsersAndAutoLogin(steamRoot, selectedID64 string, offlineMode bool) error {
	loginPath := LoginUsersPath(steamRoot)
	selected := strings.TrimSpace(selectedID64)

	users, err := ParseLoginUsers(loginPath)
	if err != nil {
		// A file Steam or a cleaning tool deleted is the case the account store
		// exists for: start from nothing and re-create the target row below.
		// Any other read failure may mean a file that is there but unreadable,
		// and overwriting that would destroy the user's remaining accounts.
		if !os.IsNotExist(err) {
			return err
		}
		users = nil
	}

	// A switch target Steam has never seen - a Steam Guard login-only account,
	// or one whose row was wiped - is re-created from the switcher's own store,
	// so the flag pass and the AutoLoginUser handoff below have a row to act on.
	if selected != "" && !hasLoginUser(users, selected) {
		u, ok := knownAccountAsLoginUser(selected)
		if !ok {
			return fmt.Errorf("steam account %s is unknown to Steam and to the switcher", selected)
		}
		// A row with neither name is junk: AutoLoginUser is the login name, so
		// Steam cannot preselect it, and ParseLoginUsers drops nameless rows on
		// the next read anyway. Leave Steam's file alone and let the cleared
		// AutoLoginUser below put Steam on its account chooser instead.
		if strings.TrimSpace(u.AccountName) == "" && strings.TrimSpace(u.PersonaName) == "" {
			steamLog().Warn("stored Steam account has no login or persona name; Steam will open its account chooser",
				slog.String("steamId", tailSteamID(selected)))
		} else {
			steamLog().Info("re-creating a loginusers.vdf row from the account store",
				slog.String("steamId", tailSteamID(selected)))
			users = append(users, u)
		}
	}

	var autoUser string
	for i := range users {
		u := &users[i]
		u.MostRecent = "0"
		u.AutoLogin = "0"
		u.RememberPassword = "0"
		if selected == "" {
			continue
		}
		if strings.TrimSpace(u.SteamID64) == selected {
			u.MostRecent = "1"
			u.AutoLogin = "1"
			u.RememberPassword = "1"
			if offlineMode {
				u.WantsOffline = "1"
				u.SkipOfflineWarn = "1"
			} else {
				u.WantsOffline = "0"
				u.SkipOfflineWarn = "0"
			}
			autoUser = u.AccountName
		}
	}

	if data, err := os.ReadFile(loginPath); err == nil && len(data) > 0 {
		_ = fsutil.WriteFileAtomic(strings.TrimSuffix(loginPath, ".vdf")+".vdf_last", data, 0o644)
	}

	kv := LoginUsersToKeyValue(users)
	out := KeyValueToText(kv)
	platform.EmitActionBarStatusI18nVars("Status_UpdatingFile", map[string]string{"file": "loginusers.vdf"})
	if err := fsutil.WriteFileAtomic(loginPath, out, 0o644); err != nil {
		return err
	}

	return writeAutoLogin(steamRoot, autoUser)
}

func hasLoginUser(users []LoginUser, steamID64 string) bool {
	for _, u := range users {
		if strings.TrimSpace(u.SteamID64) == steamID64 {
			return true
		}
	}
	return false
}

func RemoveSteamAccountFromVDF(steamRoot, steamID64 string) error {
	loginPath := LoginUsersPath(steamRoot)
	steamID64 = strings.TrimSpace(steamID64)
	users, err := ParseLoginUsers(loginPath)
	if err != nil {
		// Nothing to remove from a file that is not there. Forgetting the
		// account still has to clear the store and the caches.
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	kept := make([]LoginUser, 0, len(users))
	removed := false
	for _, u := range users {
		if strings.TrimSpace(u.SteamID64) == steamID64 {
			removed = true
			continue
		}
		kept = append(kept, u)
	}
	if !removed {
		// Rewriting would churn the .vdf_last backup and re-serialise every
		// surviving row to no effect.
		return nil
	}
	if data, err := os.ReadFile(loginPath); err == nil && len(data) > 0 {
		_ = fsutil.WriteFileAtomic(strings.TrimSuffix(loginPath, ".vdf")+".vdf_last", data, 0o644)
	}
	kv := LoginUsersToKeyValue(kept)
	out := KeyValueToText(kv)
	return fsutil.WriteFileAtomic(loginPath, out, 0o644)
}
