package platform

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/settingsfile"
)

// UserDataDirName is the folder that holds per-user app data (%AppData% for installs, or next to exe for portable).
const UserDataDirName = settingsfile.UserDataDirName

// LegacyUserDataDirName is the pre-rename folder name, recognised only for
// migration/fallback. Legacy data is copied verbatim, never deleted.
const LegacyUserDataDirName = settingsfile.LegacyUserDataDirName

// dataPathsReadOnly marks a process running alongside the singleton
// holder (a list command while the GUI is up): it resolves paths and
// reads, but must not migrate, seed, save settings, or consume installer
// markers racing the running instance.
var dataPathsReadOnly atomic.Bool

// DataPathsReadOnly reports whether this process initialised read-only.
func DataPathsReadOnly() bool { return dataPathsReadOnly.Load() }

var (
	resolvedUserDataMu  sync.RWMutex
	resolvedUserDataDir string
	resolvedExeDir      string
	pathsInitialized    bool
)

// DefaultUserDataDir returns the default install location (%AppData%/XinSteamSwitcher on Windows).
func DefaultUserDataDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, UserDataDirName), nil
}

// PortableUserDataDir returns {exeDir}/XinSteamSwitcher/.
func PortableUserDataDir(exeDir string) string {
	return filepath.Join(filepath.Clean(exeDir), UserDataDirName)
}

// LegacyPortableUserDataDir returns {exeDir}/TcNo Account Switcher/.
func LegacyPortableUserDataDir(exeDir string) string {
	return settingsfile.LegacyPortableUserDataDir(exeDir)
}

// LegacyDefaultUserDataDir returns %AppData%/TcNo Account Switcher.
func LegacyDefaultUserDataDir() (string, error) {
	return settingsfile.LegacyDefaultUserDataDir()
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// dirHasEntries reports whether path is a directory holding anything at all.
// An empty portable folder is only an opt-in marker: it must not shadow a
// populated AppData folder (an installer or a stray mkdir creating the empty
// folder next to the exe used to strand every existing account).
func dirHasEntries(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}

// migrateLegacyUserDataDir copies a pre-rename user-data tree into its
// XinSteamSwitcher counterpart. Files are copied verbatim (the Steam Guard
// vault and its crypto format are untouched), existing destination files are
// never overwritten, WebView caches are skipped like a user-data move, and
// the legacy tree is left in place. If the destination already has new
// settings it is treated as migrated/newer and nothing is copied.
func migrateLegacyUserDataDir(src, dst string) error {
	if !isDir(src) || strings.EqualFold(filepath.Clean(src), filepath.Clean(dst)) {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dst, settingsfile.FileName)); err == nil {
		return nil
	}
	return filepath.WalkDir(src, func(path string, de os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if isUnderSkippedUserData(path, src) {
				return nil
			}
			// Locked non-cache file: abort so the caller keeps using the
			// legacy folder and retries next launch, instead of marking
			// the migration done with files stranded behind.
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		if isUnderSkippedUserData(path, src) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		// The legacy settings file lands under its new name.
		if strings.EqualFold(rel, settingsfile.LegacyFileName) {
			target = filepath.Join(dst, settingsfile.FileName)
		}
		if de.IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			_ = hardenPrivatePath(target)
			return nil
		}
		if !de.Type().IsRegular() {
			return nil // symlinks/devices are not copied; legacy tree remains as fallback
		}
		if _, err := os.Stat(target); err == nil {
			return nil // never overwrite anything already in the new folder
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		info, err := de.Info()
		if err != nil {
			return err
		}
		if err := copyFileVerbatim(path, target, info.Mode().Perm()); err != nil {
			return err
		}
		return nil
	})
}

func copyFileVerbatim(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".xss-migrate-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmpPath) }
	// Owner-only before contents land (Windows ACL inheritance), like
	// copyUserDataFile; the legacy tree holds the same vault.
	_ = hardenPrivatePath(tmpPath)
	if _, err := io.Copy(tmp, in); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if perm != 0 && perm&0o077 == 0 {
		_ = os.Chmod(tmpPath, perm)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// migratedOrLegacy migrates src into dst and returns dst, or src itself when
// migration fails so existing data stays reachable instead of being stranded.
func migratedOrLegacy(src, dst string) string {
	if err := migrateLegacyUserDataDir(src, dst); err != nil {
		log.Printf("user data migration %q -> %q failed, using legacy folder: %v", src, dst, err)
		return src
	}
	return dst
}

func migrateOrLegacyMode(src, dst string, allowMigrate bool) string {
	if !allowMigrate {
		return src
	}
	return migratedOrLegacy(src, dst)
}

// validAbsDataPath reports whether p is a usable absolute folder path for
// user data: non-empty, absolute (a Windows drive path counts even when
// inspected on another OS, e.g. a settings file carried across), and not a
// volume root. A relative or empty stored path used to resolve against
// the process working directory, silently turning whatever folder the
// app was launched from into the user-data folder (vault included).
func validAbsDataPath(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) && !isWindowsDriveAbs(p) {
		return "", false
	}
	p = filepath.Clean(p)
	if p == "." || isVolumeRoot(p) {
		return "", false
	}
	return p, true
}

func isWindowsDriveAbs(p string) bool {
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') &&
		((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z'))
}

// ResolveUserDataDir picks the effective user data folder from settings,
// portable auto-detect, or AppData default. A stored path pointing at a
// legacy default folder (persisted portable/AppData from before the rename)
// is migrated to its XinSteamSwitcher counterpart; any other custom path is
// used exactly as stored and never moved automatically.
func ResolveUserDataDir(exeDir string, s AppSettings) (string, error) {
	return resolveUserDataDirMode(exeDir, s, true)
}

// resolveUserDataDirMode is ResolveUserDataDir with the legacy-folder
// migration copies switchable off, for a process that runs alongside the
// singleton holder (list commands) and must not write anything.
func resolveUserDataDirMode(exeDir string, s AppSettings, allowMigrate bool) (string, error) {
	exeDir = filepath.Clean(exeDir)
	if raw := strings.TrimSpace(s.UserDataPath); raw != "" {
		p, valid := validAbsDataPath(raw)
		if !valid {
			log.Printf("ignoring invalid stored userDataPath %q; using auto-detection", raw)
		} else {
			if strings.EqualFold(p, LegacyPortableUserDataDir(exeDir)) {
				return migrateOrLegacyMode(p, PortableUserDataDir(exeDir), allowMigrate), nil
			}
			if legacy, err := LegacyDefaultUserDataDir(); err == nil && strings.EqualFold(p, filepath.Clean(legacy)) {
				if dst, err := DefaultUserDataDir(); err == nil {
					return migrateOrLegacyMode(p, dst, allowMigrate), nil
				}
			}
			// A stored absolute portable path from before the exe was moved (or
			// from an older build that persisted it) points at a folder that is
			// gone or empty while real data sits next to the current exe or in
			// AppData. Honouring it would start the app on a fresh empty folder
			// and strand that data, so fall through to auto-detection instead.
			if strings.EqualFold(filepath.Base(p), UserDataDirName) && !dirHasEntries(p) &&
				(dirHasEntries(PortableUserDataDir(exeDir)) || appDataHasEntries()) {
				// fall through
			} else {
				return p, nil
			}
		}
	}

	resolvedUserDataMu.RLock()
	cachedDir, cachedExe, initialized := resolvedUserDataDir, resolvedExeDir, pathsInitialized
	resolvedUserDataMu.RUnlock()
	if initialized && cachedExe == exeDir && cachedDir != "" {
		return cachedDir, nil
	}

	// A move that has copied but not yet cleaned up: the old folder is
	// still populated and would win auto-detection, splitting data
	// between the two. The pending marker names the committed folder.
	if pending, found := loadUserDataMovePending(exeDir); found && pending.Committed &&
		!strings.EqualFold(pending.From, pending.To) && dirHasEntries(pending.To) {
		return filepath.Clean(pending.To), nil
	}

	portable := PortableUserDataDir(exeDir)
	legacyPortable := LegacyPortableUserDataDir(exeDir)
	dst, err := DefaultUserDataDir()
	if err != nil {
		return "", err
	}
	legacyDefault, _ := LegacyDefaultUserDataDir()
	// A populated portable folder wins. An empty one is the portable opt-in
	// marker from the README, but only when no populated AppData (new or
	// legacy) folder exists for it to shadow.
	if dirHasEntries(portable) {
		if allowMigrate && isDir(legacyPortable) {
			// Merge anything the rename migration has not carried over yet.
			_ = migrateLegacyUserDataDir(legacyPortable, portable)
		}
		return portable, nil
	}
	if dirHasEntries(legacyPortable) && !dirHasEntries(dst) {
		return migrateOrLegacyMode(legacyPortable, portable, allowMigrate), nil
	}
	if dirHasEntries(dst) || dirHasEntries(legacyDefault) {
		if legacyDefault != "" && isDir(legacyDefault) && !dirHasEntries(dst) {
			return migrateOrLegacyMode(legacyDefault, dst, allowMigrate), nil
		}
		if allowMigrate && legacyDefault != "" && isDir(legacyDefault) {
			_ = migrateLegacyUserDataDir(legacyDefault, dst)
		}
		return dst, nil
	}
	if isDir(portable) {
		return portable, nil
	}
	if isDir(legacyPortable) {
		return migrateOrLegacyMode(legacyPortable, portable, allowMigrate), nil
	}
	return dst, nil
}

// appDataHasEntries reports whether the default (or legacy default) AppData
// user-data folder holds anything.
func appDataHasEntries() bool {
	if dst, err := DefaultUserDataDir(); err == nil && dirHasEntries(dst) {
		return true
	}
	if legacy, err := LegacyDefaultUserDataDir(); err == nil && dirHasEntries(legacy) {
		return true
	}
	return false
}

// ResolveDestinationFromPicker maps a folder-picker selection to the final user data directory path.
func ResolveDestinationFromPicker(picked string) string {
	picked = strings.TrimSpace(picked)
	if picked == "" {
		return ""
	}
	if _, valid := validAbsDataPath(picked); !valid {
		return ""
	}
	picked = filepath.Clean(picked)
	// A picked folder that already is a user-data folder - new or legacy -
	// is used as-is, so existing data is never nested or stranded.
	if strings.EqualFold(filepath.Base(picked), UserDataDirName) ||
		strings.EqualFold(filepath.Base(picked), LegacyUserDataDirName) {
		return picked
	}
	return filepath.Join(picked, UserDataDirName)
}

// InitDataPathsReadOnly resolves paths without writing anything, for a
// process that runs alongside the singleton holder. Settings are parsed
// in memory only (corrupt files yield recovered defaults, unquarantined),
// legacy folders are read where they sit, and no installer markers are
// consumed.
func InitDataPathsReadOnly(exeDir string) error {
	exeDir = filepath.Clean(exeDir)
	dataPathsReadOnly.Store(true)
	s, settingsPath := loadSettingsReadOnly(exeDir)
	dir, err := resolveUserDataDirMode(exeDir, s, false)
	if err != nil {
		return err
	}
	settingsCache.mu.Lock()
	settingsCache.exeDir = exeDir
	settingsCache.path = settingsPath
	settingsCache.settings = cloneAppSettings(s)
	settingsCache.loaded = true
	settingsCache.mu.Unlock()
	resolvedUserDataMu.Lock()
	resolvedUserDataDir = dir
	resolvedExeDir = exeDir
	pathsInitialized = true
	resolvedUserDataMu.Unlock()
	paths.InitDataRoot(dir)
	return nil
}

// InitDataPaths resolves and caches the user data directory. Call once at startup before other path consumers.
func InitDataPaths(exeDir string) error {
	dataPathsReadOnly.Store(false)
	exeDir = filepath.Clean(exeDir)
	s, settingsPath, err := loadSettingsFromDiskAt(exeDir)
	if err != nil {
		return err
	}
	settingsExisted := settingsPath != ""
	// Installer markers are a one-shot seed: a marker or save failure
	// here must never lock startup (audit5 Medium). Markers are only
	// cleared once the seeded settings actually persisted.
	statsChanged, _ := applyStatsInstallerPreference(&s, settingsExisted)
	offlineChanged, _ := applyOfflineInstallerPreference(&s, settingsExisted)
	if statsChanged || offlineChanged {
		if err := saveSettingsAtomic(exeDir, s); err != nil {
			log.Printf("installer preference seed could not be saved, continuing: %v", err)
		} else {
			if statsChanged {
				clearStatsInstallerPreference()
			}
			if offlineChanged {
				clearOfflineInstallerPreference()
			}
		}
	}
	dir, err := ResolveUserDataDir(exeDir, s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// An existing folder (shared custom location, portable folder on a
	// shared drive) keeps its ACL; restrict it so the vault inside is
	// not readable by other local users. Best effort: exotic
	// filesystems without ACLs must not block startup.
	if err := hardenPrivatePath(dir); err != nil {
		log.Printf("user data folder %q permissions could not be restricted: %v", dir, err)
	}

	// Never persist the portable folder as an absolute UserDataPath: the
	// whole point of portable mode is that the folder travels with the exe,
	// and a stored absolute path breaks (and strands the data) the moment
	// the exe moves. Older builds did persist it; clear that value so
	// auto-detection owns the choice again.
	if strings.EqualFold(filepath.Clean(strings.TrimSpace(s.UserDataPath)), PortableUserDataDir(exeDir)) {
		s.UserDataPath = ""
		if err := saveSettingsAtomic(exeDir, s); err != nil {
			return err
		}
	}

	if err := migrateLegacyExeRootFiles(exeDir, dir); err != nil {
		return err
	}

	resolvedUserDataMu.Lock()
	resolvedUserDataDir = dir
	resolvedExeDir = exeDir
	pathsInitialized = true
	resolvedUserDataMu.Unlock()
	paths.InitDataRoot(dir)
	return nil
}

// migrateLegacyExeRootFiles carries over what the C# build left beside the exe.
//
// Statistics.json is the only file that comes across: it holds the install's
// identity. Its Platforms.json and GameStats.json are catalogs frozen at the
// last C# release, and importing either would shadow the newer one this build
// ships, so they are set aside as <name>.old instead - by the installer, or by
// internal/legacyinstall for installs it never ran for. A user who edited one
// can copy their changes across by hand.
func migrateLegacyExeRootFiles(exeDir, userDataDir string) error {
	return liftLegacyFile(
		filepath.Join(exeDir, "Statistics.json"),
		filepath.Join(userDataDir, "Statistics.json"),
	)
}

func liftLegacyFile(src, dst string) error {
	st, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.IsDir() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		_ = os.Remove(src)
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		data, rerr := os.ReadFile(src)
		if rerr != nil {
			return err
		}
		if werr := atomicWriteBytes(dst, data, 0o644); werr != nil {
			return err
		}
		_ = os.Remove(src)
	}
	return nil
}

// EffectiveUserDataDir returns the resolved user data directory set by [InitDataPaths].
func EffectiveUserDataDir() (string, error) {
	if dir, err := paths.DataRoot(); err == nil {
		return dir, nil
	}
	resolvedUserDataMu.RLock()
	defer resolvedUserDataMu.RUnlock()
	if !pathsInitialized || resolvedUserDataDir == "" {
		return "", errors.New("user data paths not initialized")
	}
	return resolvedUserDataDir, nil
}

// UserDataDir returns the resolved user data directory. exeDir is ignored after [InitDataPaths].
func UserDataDir(exeDir string) string {
	dir, err := EffectiveUserDataDir()
	if err == nil {
		return dir
	}
	return PortableUserDataDir(exeDir)
}

// ResetUserDataPathsForTest sets cached paths for tests. Do not use t.Parallel().
func ResetUserDataPathsForTest(exeDir, userDataDir string) {
	resolvedUserDataMu.Lock()
	resolvedExeDir = filepath.Clean(exeDir)
	resolvedUserDataDir = filepath.Clean(userDataDir)
	pathsInitialized = true
	resolvedUserDataMu.Unlock()
	paths.InitDataRoot(userDataDir)
}
