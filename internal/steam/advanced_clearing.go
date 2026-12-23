package steam

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/swapgate"
	"XinSteamSwitcher/internal/winutil"
)

// AdvancedClearResult is returned to the UI for each clearing action.
type AdvancedClearResult struct {
	Lines []string `json:"lines"`
}

// AdvancedClearingItem describes an action the UI may offer (e.g. registry-only on Windows).
type AdvancedClearingItem struct {
	ID          string `json:"id"`
	Category    string `json:"category"` // "general" | "login"
	WindowsOnly bool   `json:"windowsOnly"`
}

const (
	acCloseSteam       = "close_steam"
	acClearLogs        = "clear_logs"
	acClearDumps       = "clear_dumps"
	acClearHTMLCache   = "clear_htmlcache"
	acClearUILogs      = "clear_ui_logs"
	acClearAppCache    = "clear_appcache"
	acClearHTTPCache   = "clear_httpcache"
	acClearDepotCache  = "clear_depotcache"
	acDeleteConfigVDF  = "delete_config_vdf"
	acDeleteLoginUsers = "delete_loginusers_vdf"
	acClearSSFN        = "clear_ssfn"
	acRegAutoLogin     = "reg_autologinuser"
	acRegLastGame      = "reg_lastgamenameused"
	acRegPseudoUUID    = "reg_pseudouuid"
	acRegRememberPass  = "reg_rememberpassword"
)

const advancedClearingI18nSep = "\x1f"

func advancedClearingI18nLine(key string, vars ...string) string {
	if len(vars) == 0 {
		return "i18n:" + key
	}
	return "i18n:" + key + advancedClearingI18nSep + strings.Join(vars, advancedClearingI18nSep)
}

// AdvancedClearingRegistrySupported is true when HKCU registry edits for Steam are supported.
func (s *SteamService) AdvancedClearingRegistrySupported() bool {
	return runtime.GOOS == "windows"
}

// AdvancedClearingItems lists available actions for building the UI.
func (s *SteamService) AdvancedClearingItems() ([]AdvancedClearingItem, error) {
	if err := security.RequireUnlocked(); err != nil {
		return nil, err
	}
	items := []AdvancedClearingItem{
		{ID: acCloseSteam, Category: "general", WindowsOnly: false},
		{ID: acClearLogs, Category: "general", WindowsOnly: false},
		{ID: acClearDumps, Category: "general", WindowsOnly: false},
		{ID: acClearHTMLCache, Category: "general", WindowsOnly: false},
		{ID: acClearUILogs, Category: "general", WindowsOnly: false},
		{ID: acClearAppCache, Category: "general", WindowsOnly: false},
		{ID: acClearHTTPCache, Category: "general", WindowsOnly: false},
		{ID: acClearDepotCache, Category: "general", WindowsOnly: false},
		{ID: acDeleteLoginUsers, Category: "login", WindowsOnly: false},
		{ID: acClearSSFN, Category: "login", WindowsOnly: false},
		{ID: acDeleteConfigVDF, Category: "login", WindowsOnly: false},
		{ID: acRegAutoLogin, Category: "login", WindowsOnly: true},
		{ID: acRegLastGame, Category: "login", WindowsOnly: true},
		{ID: acRegPseudoUUID, Category: "login", WindowsOnly: true},
		{ID: acRegRememberPass, Category: "login", WindowsOnly: true},
	}
	return items, nil
}

// advancedClearingNeedsSteamStopped reports whether an action must not
// run while Steam is up. Every action except closing Steam itself -
// registry edits included, since Steam rewrites those values on exit.
func advancedClearingNeedsSteamStopped(action string) bool {
	return action != acCloseSteam
}

// RunAdvancedClearingAction performs one advanced-clearing step and returns log lines.
func (s *SteamService) RunAdvancedClearingAction(action string) (AdvancedClearResult, error) {
	// Same lock as swap/forget: clearing login files under a concurrent
	// switch (or vice versa) raced both.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return AdvancedClearResult{}, err
	}
	// The swap gate too: LaunchPlatform bypasses s.mu, and a launch
	// landing mid-clear restarted Steam over half-deleted login files.
	// The launch watch is stopped for the same reason - it relaunched
	// Steam into the middle of a clear that required it stopped.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return AdvancedClearResult{}, gateErr
	}
	defer releaseSwap()
	stopSteamLaunchWatch()
	action = strings.TrimSpace(strings.ToLower(action))
	var lines []string
	appendLine := func(s string) { lines = append(lines, s) }

	root, err := s.steamInstallRoot()
	if err != nil {
		return AdvancedClearResult{}, err
	}
	root = advancedClearingRoot(strings.TrimSpace(root))
	if advancedClearingNeedsSteamStopped(action) {
		// The Steam-running guard covers the registry actions too:
		// Steam rewrites AutoLoginUser/RememberPassword and friends on
		// exit, so clearing them under a running Steam reported success
		// for work it then undid. Only the install-folder check is
		// file-action specific; registry edits do not need the folder.
		if steamIsRunning() {
			return AdvancedClearResult{}, fmt.Errorf("close Steam before clearing its files")
		}
		if !strings.HasPrefix(action, "reg_") {
			if root == "" {
				return AdvancedClearResult{}, fmt.Errorf("steam install folder not found")
			}
			if info, err := os.Stat(root); err != nil || !info.IsDir() {
				// A dead configured path used to report every folder
				// "skipped, missing" and overall success.
				return AdvancedClearResult{}, fmt.Errorf("steam install folder not found: %s", root)
			}
		}
	}
	failures := 0

	switch action {
	case acCloseSteam:
		st, err := LoadSettings()
		if err != nil {
			return AdvancedClearResult{}, err
		}
		method := winutil.ClosingMethod(st.ClosingMethod)
		if err := winutil.ErrIfCannotKill(steamKillNames, method); err != nil {
			return AdvancedClearResult{}, err
		}
		stopSteamLaunchWatch()
		if err := winutil.KillByNameWithOpts(steamKillNames, method, nativeQuitOpts(root)); err != nil {
			appendLine("Warning: " + err.Error())
			return AdvancedClearResult{Lines: lines}, fmt.Errorf("close Steam: %w", err)
		}
		if steamIsRunning() {
			return AdvancedClearResult{Lines: lines}, fmt.Errorf("Steam is still running")
		}
		appendLine(advancedClearingI18nLine("SteamAdvanced_ClosedSteam"))

	case acClearLogs:
		failures += clearDirectoryContents(filepath.Join(root, "logs"), appendLine, "logs")

	case acClearDumps:
		failures += clearDirectoryContents(filepath.Join(root, "dumps"), appendLine, "dumps")

	case acClearHTMLCache:
		p, err := steamLocalHTMLCachePath(root)
		if err != nil {
			return AdvancedClearResult{}, err
		}
		failures += clearDirectoryContents(p, appendLine, "htmlcache")

	case acClearUILogs:
		failures += clearTopLevelGlob(root, []string{"*.log", "*.last"}, appendLine, "UI logs (*.log, *.last)")

	case acClearAppCache:
		failures += clearTopLevelAllFiles(filepath.Join(root, "appcache"), appendLine, "appcache (top-level files only)")

	case acClearHTTPCache:
		failures += clearAllFilesRecursive(filepath.Join(root, "appcache", "httpcache"), appendLine, "appcache\\httpcache")

	case acClearDepotCache:
		failures += clearTopLevelAllFiles(filepath.Join(root, "depotcache"), appendLine, "depotcache")

	case acDeleteConfigVDF:
		failures += tryRemoveFile(filepath.Join(root, "config", "config.vdf"), appendLine, "config\\config.vdf")

	case acDeleteLoginUsers:
		failures += tryRemoveFile(filepath.Join(root, "config", "loginusers.vdf"), appendLine, "config\\loginusers.vdf")

	case acClearSSFN:
		failures += clearSSFNFiles(root, appendLine)

	case acRegAutoLogin:
		failures += tryDeleteSteamRegValue("AutoLoginuser", appendLine)
	case acRegLastGame:
		failures += tryDeleteSteamRegValue("LastGameNameUsed", appendLine)
	case acRegPseudoUUID:
		failures += tryDeleteSteamRegValue("PseudoUUID", appendLine)
	case acRegRememberPass:
		failures += tryDeleteSteamRegValue("RememberPassword", appendLine)

	default:
		return AdvancedClearResult{}, fmt.Errorf("unknown advanced clearing action: %q", action)
	}

	if failures > 0 {
		// The lines say what failed; the error stops the UI reporting
		// the action as done.
		return AdvancedClearResult{Lines: lines}, fmt.Errorf("advanced clearing incomplete: %d item(s) could not be removed", failures)
	}
	return AdvancedClearResult{Lines: lines}, nil
}

// advancedClearingRoot picks the install whose files are cleared. It is
// not accountsRoot: that walks candidates for a loginusers.vdf, so after
// this very screen deleted loginusers.vdf (or Steam was moved to a fresh
// folder that has none yet) the next action cleared the old install the
// walk found instead. The resolved folder wins while it still looks
// like a Steam install; only a dead resolved path falls back to the
// candidate walk.
func advancedClearingRoot(resolved string) string {
	if looksLikeSteamInstall(resolved) {
		return resolved
	}
	if root := accountsRoot(resolved); looksLikeSteamInstall(root) {
		return root
	}
	for _, root := range steamRootCandidatesFn() {
		if looksLikeSteamInstall(root) {
			return root
		}
	}
	return resolved
}

func looksLikeSteamInstall(root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return false
	}
	if LoginUsersFileExists(root) {
		return true
	}
	for _, name := range []string{"steam.exe", "steam", "steam_osx", "config", "userdata"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			return true
		}
	}
	return false
}

// steamLocalHTMLCachePath locates the CEF cache for an already-resolved install
// root.
//
// Only Windows keeps it away from the client's data, under %LocalAppData%.
// Everywhere else it lives inside the root, so a Flatpak or Snap Steam resolves
// to its own cache rather than the native install's. Current Linux clients use
// <root>/config/htmlcache, older ones <root>/htmlcache; when neither exists the
// config path is returned so the "skipped, missing" line names the one to expect.
func steamLocalHTMLCachePath(root string) (string, error) {
	if runtime.GOOS == "windows" {
		la := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if la == "" {
			return "", fmt.Errorf("LOCALAPPDATA is not set")
		}
		return filepath.Join(la, "Steam", "htmlcache"), nil
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("steam install folder is not known")
	}
	inConfig := filepath.Join(root, "config", "htmlcache")
	if st, err := os.Stat(inConfig); err == nil && st.IsDir() {
		return inConfig, nil
	}
	atRoot := filepath.Join(root, "htmlcache")
	if st, err := os.Stat(atRoot); err == nil && st.IsDir() {
		return atRoot, nil
	}
	return inConfig, nil
}

// The clearing helpers return how many items could not be removed.
// Zero with a "skipped, missing" line is a genuine nothing-to-do; a
// failure line with a nil error was a false success.

func clearDirectoryContents(dir string, appendLine func(string), label string) int {
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			appendLine(advancedClearingI18nLine("SteamAdvanced_SkippedFolderMissing", "label", label, "path", dir))
			return 0
		}
		appendLine(advancedClearingI18nLine("SteamAdvanced_ErrorOpening", "label", label, "error", err.Error()))
		return 1
	}
	if !st.IsDir() {
		appendLine(advancedClearingI18nLine("SteamAdvanced_SkippedNotDirectory", "label", label))
		return 1
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		appendLine(advancedClearingI18nLine("SteamAdvanced_ErrorReading", "label", label, "error", err.Error()))
		return 1
	}
	var removed, failures int
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		var removeErr error
		if e.IsDir() {
			removeErr = os.RemoveAll(p)
		} else {
			removeErr = os.Remove(p)
		}
		if removeErr != nil {
			appendLine(advancedClearingI18nLine("SteamAdvanced_CouldNotRemove", "path", p, "error", removeErr.Error()))
			failures++
			continue
		}
		removed++
	}
	if removed == 0 && failures == 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_ClearEmpty", "label", label))
	} else if removed > 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_RemovedFiles", "label", label, "count", fmt.Sprint(removed)))
	}
	return failures
}

func clearTopLevelGlob(root string, patterns []string, appendLine func(string), label string) int {
	var n, failures int
	for _, pat := range patterns {
		matches, err := filepath.Glob(filepath.Join(root, pat))
		if err != nil {
			appendLine(fmt.Sprintf("Glob error for %s: %v", pat, err))
			failures++
			continue
		}
		for _, p := range matches {
			st, err := os.Stat(p)
			if err != nil {
				if !os.IsNotExist(err) {
					failures++
				}
				continue
			}
			if st.IsDir() {
				continue
			}
			if err := os.Remove(p); err != nil {
				appendLine(advancedClearingI18nLine("SteamAdvanced_CouldNotRemove", "path", p, "error", err.Error()))
				failures++
				continue
			}
			n++
		}
	}
	if n == 0 && failures == 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_NoFiles", "label", label))
	} else if n > 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_RemovedFiles", "label", label, "count", fmt.Sprint(n)))
	}
	return failures
}

func clearTopLevelAllFiles(dir string, appendLine func(string), label string) int {
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			appendLine(advancedClearingI18nLine("SteamAdvanced_SkippedFolderMissing", "label", label, "path", dir))
			return 0
		}
		appendLine(advancedClearingI18nLine("SteamAdvanced_ErrorOpening", "label", label, "error", err.Error()))
		return 1
	}
	if !st.IsDir() {
		appendLine(advancedClearingI18nLine("SteamAdvanced_SkippedNotDirectory", "label", label))
		return 1
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		appendLine(advancedClearingI18nLine("SteamAdvanced_ErrorReading", "label", label, "error", err.Error()))
		return 1
	}
	var n, failures int
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if err := os.Remove(p); err != nil {
			appendLine(advancedClearingI18nLine("SteamAdvanced_CouldNotRemove", "path", p, "error", err.Error()))
			failures++
			continue
		}
		n++
	}
	if n == 0 && failures == 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_NoFiles", "label", label))
	} else if n > 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_RemovedFiles", "label", label, "count", fmt.Sprint(n)))
	}
	return failures
}

func clearAllFilesRecursive(dir string, appendLine func(string), label string) int {
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			appendLine(advancedClearingI18nLine("SteamAdvanced_SkippedFolderMissing", "label", label, "path", dir))
			return 0
		}
		appendLine(advancedClearingI18nLine("SteamAdvanced_ErrorOpening", "label", label, "error", err.Error()))
		return 1
	}
	if !st.IsDir() {
		appendLine(advancedClearingI18nLine("SteamAdvanced_SkippedNotDirectory", "label", label))
		return 1
	}
	var n, failures int
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if err := os.Remove(path); err != nil {
			appendLine(advancedClearingI18nLine("SteamAdvanced_CouldNotRemove", "path", path, "error", err.Error()))
			failures++
			return nil
		}
		n++
		return nil
	})
	if err != nil {
		appendLine(fmt.Sprintf("Walk error in %s: %v", label, err))
		failures++
	}
	if n == 0 && failures == 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_NoFiles", "label", label))
	} else if n > 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_RemovedFiles", "label", label, "count", fmt.Sprint(n)))
	}
	return failures
}

func tryRemoveFile(path string, appendLine func(string), label string) int {
	err := os.Remove(path)
	if err != nil {
		if os.IsNotExist(err) {
			appendLine(fmt.Sprintf("%s: file not found (nothing to do).", label))
			return 0
		}
		appendLine(advancedClearingI18nLine("SteamAdvanced_CouldNotRemove", "path", label, "error", err.Error()))
		return 1
	}
	appendLine(advancedClearingI18nLine("SteamAdvanced_Removed", "label", label))
	return 0
}

func clearSSFNFiles(root string, appendLine func(string)) int {
	matches, err := filepath.Glob(filepath.Join(root, "ssfn*"))
	if err != nil {
		appendLine(fmt.Sprintf("Glob ssfn*: %v", err))
		return 1
	}
	var n, failures int
	for _, p := range matches {
		st, err := os.Stat(p)
		if err != nil {
			if !os.IsNotExist(err) {
				failures++
			}
			continue
		}
		if st.IsDir() {
			continue
		}
		if err := os.Remove(p); err != nil {
			appendLine(advancedClearingI18nLine("SteamAdvanced_CouldNotRemove", "path", p, "error", err.Error()))
			failures++
			continue
		}
		n++
	}
	if n == 0 && failures == 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_NoSsfnFiles"))
	} else if n > 0 {
		appendLine(advancedClearingI18nLine("SteamAdvanced_RemovedFiles", "label", "SSFN files", "count", fmt.Sprint(n)))
	}
	return failures
}

func tryDeleteSteamRegValue(valueName string, appendLine func(string)) int {
	if runtime.GOOS != "windows" {
		appendLine("Registry actions are only available on Windows.")
		return 1
	}
	encoded := "HKCU\\Software\\Valve\\Steam:" + valueName
	err := winutil.RegistryDelete(encoded)
	if err != nil {
		if winutil.RegistryDeleteIsNotExist(err) {
			appendLine(fmt.Sprintf("Registry value %s was not set (nothing to do).", valueName))
			return 0
		}
		appendLine(fmt.Sprintf("Could not delete registry value %s: %v", valueName, err))
		return 1
	}
	appendLine(fmt.Sprintf("Deleted registry value: %s", valueName))
	return 0
}
