package platform

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/settingsfile"
)

// UserDataDirName is the folder that holds per-user app data (%AppData% for installs, or next to exe for portable).
const UserDataDirName = settingsfile.UserDataDirName

// LegacyUserDataDirName is the pre-rename folder name, recognised only for
// migration/fallback. Legacy data is copied verbatim, never deleted.
const LegacyUserDataDirName = settingsfile.LegacyUserDataDirName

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
			if isUnderSkippedUserData(path, src) || isSkippableCopyErr(walkErr) {
				return nil
			}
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
			return os.MkdirAll(target, 0o755)
		}
		if !de.Type().IsRegular() {
			return nil // symlinks/devices are not copied; legacy tree remains as fallback
		}
		if _, err := os.Stat(target); err == nil {
			return nil // never overwrite anything already in the new folder
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		info, err := de.Info()
		if err != nil {
			return err
		}
		if err := copyFileVerbatim(path, target, info.Mode().Perm()); err != nil {
			if isSkippableCopyErr(err) {
				return nil
			}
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
	if perm != 0 {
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

// ResolveUserDataDir picks the effective user data folder from settings,
// portable auto-detect, or AppData default. A stored path pointing at a
// legacy default folder (persisted portable/AppData from before the rename)
// is migrated to its XinSteamSwitcher counterpart; any other custom path is
// used exactly as stored and never moved automatically.
func ResolveUserDataDir(exeDir string, s AppSettings) (string, error) {
	exeDir = filepath.Clean(exeDir)
	if p := strings.TrimSpace(s.UserDataPath); p != "" {
		p = filepath.Clean(p)
		if strings.EqualFold(p, LegacyPortableUserDataDir(exeDir)) {
			return migratedOrLegacy(p, PortableUserDataDir(exeDir)), nil
		}
		if legacy, err := LegacyDefaultUserDataDir(); err == nil && strings.EqualFold(p, filepath.Clean(legacy)) {
			if dst, err := DefaultUserDataDir(); err == nil {
				return migratedOrLegacy(p, dst), nil
			}
		}
		return p, nil
	}

	resolvedUserDataMu.RLock()
	cachedDir, cachedExe, initialized := resolvedUserDataDir, resolvedExeDir, pathsInitialized
	resolvedUserDataMu.RUnlock()
	if initialized && cachedExe == exeDir && cachedDir != "" {
		return cachedDir, nil
	}

	portable := PortableUserDataDir(exeDir)
	legacyPortable := LegacyPortableUserDataDir(exeDir)
	if isDir(portable) {
		if isDir(legacyPortable) {
			// Merge anything the rename migration has not carried over yet.
			_ = migrateLegacyUserDataDir(legacyPortable, portable)
		}
		return portable, nil
	}
	if isDir(legacyPortable) {
		return migratedOrLegacy(legacyPortable, portable), nil
	}
	dst, err := DefaultUserDataDir()
	if err != nil {
		return "", err
	}
	if legacy, err := LegacyDefaultUserDataDir(); err == nil && isDir(legacy) {
		return migratedOrLegacy(legacy, dst), nil
	}
	return dst, nil
}

// ResolveDestinationFromPicker maps a folder-picker selection to the final user data directory path.
func ResolveDestinationFromPicker(picked string) string {
	picked = strings.TrimSpace(picked)
	if picked == "" {
		return ""
	}
	picked = filepath.Clean(picked)
	if picked == "." || picked == string(filepath.Separator) {
		return ""
	}
	// A picked folder that already is a user-data folder - new or legacy -
	// is used as-is, so existing data is never nested or stranded.
	if strings.EqualFold(filepath.Base(picked), UserDataDirName) ||
		strings.EqualFold(filepath.Base(picked), LegacyUserDataDirName) {
		return picked
	}
	return filepath.Join(picked, UserDataDirName)
}

// InitDataPaths resolves and caches the user data directory. Call once at startup before other path consumers.
func InitDataPaths(exeDir string) error {
	exeDir = filepath.Clean(exeDir)
	s, err := loadSettingsFromDisk(exeDir)
	if err != nil {
		return err
	}
	if changed, err := applyStatsInstallerPreference(&s); err != nil {
		return err
	} else if changed {
		if err := saveSettingsAtomic(exeDir, s); err != nil {
			return err
		}
		clearStatsInstallerPreference()
	}
	dir, err := ResolveUserDataDir(exeDir, s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	persistPortable := strings.TrimSpace(s.UserDataPath) == "" && dir == PortableUserDataDir(exeDir)
	if persistPortable {
		s.UserDataPath = dir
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
