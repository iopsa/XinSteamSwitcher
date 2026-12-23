package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"XinSteamSwitcher/internal/crashlog"
	"XinSteamSwitcher/internal/settingsfile"
	"XinSteamSwitcher/internal/winutil"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	UserDataMoveProgressEvent     = "userdata-move-progress"
	userDataMovePendingFileName   = "userdata-move.pending.json"
	userDataMoveRemoveMaxAttempts = 12
)

// UserDataMoveProgressPayload reports copy progress to the frontend overlay.
type UserDataMoveProgressPayload struct {
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

type userDataMovePending struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Top-level user data folders skipped while WebView is running (recreated at the new location).
var userDataSkipTopDirs = []string{
	"WebViewCache",
	"EBWebView",
}

// GetUserDataLocation returns the current resolved user data directory path.
func GetUserDataLocation() (string, error) {
	return EffectiveUserDataDir()
}

// GetPortableUserDataLocation returns the portable user data path next to the executable.
func GetPortableUserDataLocation() (string, error) {
	exeDir, err := ResolveExeDir()
	if err != nil {
		return "", err
	}
	return PortableUserDataDir(exeDir), nil
}

// GetDefaultUserDataLocation returns the default AppData user data path.
func GetDefaultUserDataLocation() (string, error) {
	return DefaultUserDataDir()
}

// pathWithin reports whether child is parent itself or nested under it
// (case-insensitive, matching Windows path semantics).
func pathWithin(child, parent string) bool {
	child = filepath.Clean(child)
	parent = filepath.Clean(parent)
	if strings.EqualFold(child, parent) {
		return true
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// validateUserDataMove rejects moves that would copy a tree into itself,
// delete the destination while cleaning up the source, or aim the cleanup
// RemoveAll at a folder that is not a user-data folder. It runs before
// anything is created, copied or deleted.
func validateUserDataMove(current, dest, exeDir string) error {
	current = filepath.Clean(strings.TrimSpace(current))
	dest = filepath.Clean(strings.TrimSpace(dest))
	if dest == "" || dest == "." || !filepath.IsAbs(dest) {
		return errors.New("destination must be an absolute folder path")
	}
	if err := ValidateDeleteTargetPath(dest); err != nil {
		return fmt.Errorf("unsafe destination: %w", err)
	}
	if st, err := os.Stat(current); err != nil {
		return fmt.Errorf("current user data folder is not readable: %w", err)
	} else if !st.IsDir() {
		return errors.New("current user data location is not a folder")
	}
	if pathWithin(dest, current) {
		return errors.New("destination is inside the current user data folder")
	}
	if pathWithin(current, dest) {
		return errors.New("destination contains the current user data folder; moving would delete the destination during cleanup")
	}
	if exeDir != "" && pathWithin(filepath.Clean(exeDir), dest) && !settingsfile.IsDefaultUserDataDir(dest, exeDir) {
		// Copying user data over the install folder (or an ancestor of it)
		// mixes data with program files; the portable folder next to the
		// exe is the one sanctioned neighbour and is a default dir.
		if !strings.EqualFold(dest, PortableUserDataDir(exeDir)) {
			return errors.New("destination contains the application folder")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.EqualFold(dest, filepath.Clean(home)) {
		return errors.New("destination is the home folder itself; pick a folder inside it")
	}
	// A non-empty destination that is not already a user-data folder would
	// have unrelated files merged into (and later RemoveAll-ed as) user
	// data. Existing user data (settings file present) and a folder holding
	// only recreatable caches are fine.
	if entries, err := os.ReadDir(dest); err == nil && len(entries) > 0 {
		if _, err := os.Stat(filepath.Join(dest, settingsfile.FileName)); err != nil {
			onlyCaches := true
			for _, e := range entries {
				skippable := false
				for _, skip := range userDataSkipTopDirs {
					if strings.EqualFold(e.Name(), skip) {
						skippable = true
					}
				}
				if !skippable {
					onlyCaches = false
				}
			}
			if !onlyCaches {
				return errors.New("destination folder is not empty and is not an existing XinSteamSwitcher data folder")
			}
		}
	}
	return nil
}

// looksLikeUserDataDir is the last gate before RemoveAll on the old folder:
// it must be a XinSteamSwitcher (or legacy) data folder, or hold our
// settings file. A tampered pending file or CLI flag naming e.g. Documents
// must never turn cleanup into a recursive delete of unrelated files.
func looksLikeUserDataDir(path string) bool {
	base := filepath.Base(filepath.Clean(path))
	if strings.EqualFold(base, UserDataDirName) || strings.EqualFold(base, LegacyUserDataDirName) {
		return true
	}
	if _, err := os.Stat(filepath.Join(path, settingsfile.FileName)); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(path, settingsfile.LegacyFileName)); err == nil {
		return true
	}
	return false
}

// MoveUserDataPortable moves user data next to the executable (portable mode).
func MoveUserDataPortable() error {
	dest, err := GetPortableUserDataLocation()
	if err != nil {
		return err
	}
	return moveUserDataToResolved(dest)
}

// MoveUserDataAppData moves user data to the default AppData location.
func MoveUserDataAppData() error {
	dest, err := DefaultUserDataDir()
	if err != nil {
		return err
	}
	return moveUserDataToResolved(dest)
}

// MoveUserDataTo copies user data to the destination selected in the folder picker.
func MoveUserDataTo(picked string) error {
	dest := ResolveDestinationFromPicker(picked)
	if dest == "" {
		return errors.New("empty destination")
	}
	return moveUserDataToResolved(dest)
}

// FinalizeUserDataMove merges any remaining files from the old folder, then removes it.
// Call after the previous process instance has exited (singleton acquired).
func FinalizeUserDataMove(exeDir, from, to string) {
	from = filepath.Clean(strings.TrimSpace(from))
	to = filepath.Clean(strings.TrimSpace(to))
	if from == "" || from == "." || to == "" || to == "." || strings.EqualFold(from, to) {
		return
	}
	if st, err := os.Stat(from); err != nil || !st.IsDir() {
		clearUserDataMovePending(exeDir)
		return
	}
	if pathWithin(to, from) || pathWithin(from, to) {
		log.Printf("userdata move finalize: refusing nested move %q -> %q", from, to)
		clearUserDataMovePending(exeDir)
		return
	}
	if !looksLikeUserDataDir(from) {
		log.Printf("userdata move finalize: %q does not look like a user data folder; leaving it alone", from)
		clearUserDataMovePending(exeDir)
		return
	}
	destIsCustom := !settingsfile.IsDefaultUserDataDir(to, exeDir)
	if err := copyUserDataTree(from, to, destIsCustom, nil); err != nil {
		// Keep the old folder (and the pending marker) when the merge did
		// not complete: deleting it here would destroy the only copy of
		// whatever failed to copy. The next launch retries.
		log.Printf("userdata move finalize copy: %v (old folder kept)", err)
		return
	}
	// The move is committed: a stored absolute path naming a default
	// folder (written so the restart landed here while the old folder
	// still existed) can go back to auto-detection. The pending marker
	// keeps steering resolution here until the old folder is removed.
	if settingsfile.IsDefaultUserDataDir(to, exeDir) {
		if s, err := loadSettings(exeDir); err == nil &&
			strings.EqualFold(filepath.Clean(strings.TrimSpace(s.UserDataPath)), to) {
			s.UserDataPath = ""
			if err := saveSettingsAtomic(exeDir, s); err != nil {
				log.Printf("userdata move finalize: clearing stored path: %v", err)
			}
		}
	}
	go removeOldUserDataDirAfterExit(exeDir, from)
}

// RunUserDataMoveCleanup resolves pending cleanup from CLI flags or the sidecar file, then finalizes.
func RunUserDataMoveCleanup(exeDir, cliFrom, cliTo string) {
	from, to, ok := resolveUserDataMoveCleanup(exeDir, cliFrom, cliTo)
	if !ok {
		return
	}
	FinalizeUserDataMove(exeDir, from, to)
}

func resolveUserDataMoveCleanup(exeDir, cliFrom, cliTo string) (from, to string, ok bool) {
	cliFrom = strings.TrimSpace(cliFrom)
	cliTo = strings.TrimSpace(cliTo)
	if cliFrom != "" {
		return filepath.Clean(cliFrom), filepath.Clean(cliTo), true
	}
	pending, found := loadUserDataMovePending(exeDir)
	if !found {
		return "", "", false
	}
	return pending.From, pending.To, true
}

func writeUserDataMovePending(exeDir, from, to string) error {
	exeDir = filepath.Clean(exeDir)
	from = filepath.Clean(strings.TrimSpace(from))
	to = filepath.Clean(strings.TrimSpace(to))
	if from == "" || to == "" {
		return errors.New("empty userdata move pending paths")
	}
	payload, err := json.Marshal(userDataMovePending{From: from, To: to})
	if err != nil {
		return err
	}
	path := filepath.Join(exeDir, userDataMovePendingFileName)
	tmp, err := os.CreateTemp(exeDir, "udmove-pending-")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func loadUserDataMovePending(exeDir string) (userDataMovePending, bool) {
	path := filepath.Join(filepath.Clean(exeDir), userDataMovePendingFileName)
	b, err := os.ReadFile(path)
	if err != nil {
		return userDataMovePending{}, false
	}
	var p userDataMovePending
	if err := json.Unmarshal(b, &p); err != nil {
		return userDataMovePending{}, false
	}
	p.From = filepath.Clean(strings.TrimSpace(p.From))
	p.To = filepath.Clean(strings.TrimSpace(p.To))
	if p.From == "" {
		return userDataMovePending{}, false
	}
	return p, true
}

func clearUserDataMovePending(exeDir string) {
	path := filepath.Join(filepath.Clean(exeDir), userDataMovePendingFileName)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.Printf("userdata move pending remove: %v", err)
	}
}

func removeOldUserDataDirAfterExit(exeDir, from string) {
	defer crashlog.Capture()
	delays := []time.Duration{
		250 * time.Millisecond,
		500 * time.Millisecond,
		750 * time.Millisecond,
		1 * time.Second,
		1500 * time.Millisecond,
		2 * time.Second,
		3 * time.Second,
		5 * time.Second,
	}
	for attempt := 0; attempt < userDataMoveRemoveMaxAttempts; attempt++ {
		if attempt > 0 {
			delay := delays[min(attempt-1, len(delays)-1)]
			time.Sleep(delay)
		}
		if err := removeUserDataDir(from); err != nil {
			log.Printf("userdata move remove attempt %d: %v", attempt+1, err)
			continue
		}
		clearUserDataMovePending(exeDir)
		return
	}
	log.Printf("userdata move remove: gave up deleting %s; will retry on next launch", from)
}

func removeUserDataDir(path string) error {
	if err := ValidateDeleteTargetPath(path); err != nil {
		return err
	}
	if !looksLikeUserDataDir(path) {
		return fmt.Errorf("refusing to remove %q: not a user data folder", path)
	}
	if st, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	} else if !st.IsDir() {
		return os.Remove(path)
	}
	return os.RemoveAll(path)
}

func moveUserDataToResolved(dest string) error {
	current, err := EffectiveUserDataDir()
	if err != nil {
		return err
	}
	dest = filepath.Clean(dest)
	current = filepath.Clean(current)
	if strings.EqualFold(dest, current) {
		return errors.New("destination is the same as the current user data location")
	}
	exeDir, err := ResolveExeDir()
	if err != nil {
		return err
	}
	// Validate source and destination before creating or copying anything:
	// a destination nested in the source used to be created first and then
	// copied into itself.
	if err := validateUserDataMove(current, dest, exeDir); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return fmt.Errorf("create destination: %w", err)
	}
	total, err := countUserDataCopyFiles(current)
	if err != nil {
		return err
	}
	destIsCustom := !settingsfile.IsDefaultUserDataDir(dest, exeDir)
	emitUserDataMoveProgress("copying", 0, total)
	if err := copyUserDataTree(current, dest, destIsCustom, func(done int) {
		emitUserDataMoveProgress("copying", done, total)
	}); err != nil {
		return err
	}
	settings, err := loadSettings(exeDir)
	if err != nil {
		return err
	}
	previousPath := settings.UserDataPath
	// Pending marker first, then the settings switch: if either fails the
	// app keeps running against the old folder with settings still naming
	// it, instead of split-brain (settings naming the new folder while
	// this process keeps writing to the old one).
	if err := writeUserDataMovePending(exeDir, current, dest); err != nil {
		return err
	}
	// Portable is stored as "no path" so the folder can travel with the
	// exe; the pending marker steers auto-detection to it until the old
	// folder is gone. Other destinations keep their absolute path.
	if strings.EqualFold(dest, PortableUserDataDir(exeDir)) {
		settings.UserDataPath = ""
	} else {
		settings.UserDataPath = dest
	}
	if err := saveSettingsAtomic(exeDir, settings); err != nil {
		clearUserDataMovePending(exeDir)
		return err
	}
	if destIsCustom {
		_ = os.Remove(filepath.Join(dest, settingsfile.FileName))
	}
	emitUserDataMoveProgress("restarting", total, total)
	if err := winutil.RestartSelf([]string{
		"--userdata-move-from=" + current,
		"--userdata-move-to=" + dest,
		"--toast=i18n:Toast_DataLocationSuccess",
	}); err != nil {
		// Roll the settings switch back so this still-running process and
		// the next launch agree on the old folder.
		settings.UserDataPath = previousPath
		if rbErr := saveSettingsAtomic(exeDir, settings); rbErr != nil {
			log.Printf("userdata move: restart failed (%v) and settings rollback failed: %v", err, rbErr)
		}
		clearUserDataMovePending(exeDir)
		return err
	}
	os.Exit(0)
	return nil
}

func emitUserDataMoveProgress(phase string, done, total int) {
	a := application.Get()
	if a == nil {
		return
	}
	_ = a.Event.Emit(UserDataMoveProgressEvent, UserDataMoveProgressPayload{
		Phase: phase,
		Done:  done,
		Total: total,
	})
}

func countUserDataCopyFiles(src string) (int, error) {
	n := 0
	err := filepath.WalkDir(src, func(path string, de os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if isUnderSkippedUserData(path, src) {
				return nil
			}
			return walkErr
		}
		if isUnderSkippedUserData(path, src) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !de.IsDir() {
			n++
		}
		return nil
	})
	return n, err
}

type userDataCopyProgressFn func(done int)

func copyUserDataTree(src, dst string, skipSettingsFile bool, onProgress userDataCopyProgressFn) error {
	done := 0
	return filepath.WalkDir(src, func(path string, de os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if isUnderSkippedUserData(path, src) {
				return nil
			}
			if isSkippableCopyErr(walkErr) {
				return nil
			}
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipSettingsFile && strings.EqualFold(filepath.Base(rel), settingsfile.FileName) {
			return nil
		}
		if isUnderSkippedUserData(path, src) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if de.IsDir() {
			if st, err := os.Lstat(target); err == nil && st.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("destination contains a symlinked folder: %s", target)
			}
			return os.MkdirAll(target, 0o755)
		}
		if de.Type()&os.ModeSymlink != 0 {
			return nil // symlinks are not carried across; the old folder keeps them until cleanup
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := copyUserDataFile(path, target); err != nil {
			if isSkippableCopyErr(err) {
				return nil
			}
			return err
		}
		done++
		if onProgress != nil {
			onProgress(done)
		}
		return nil
	})
}

func isUnderSkippedUserData(path, src string) bool {
	rel, err := filepath.Rel(src, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 0 {
		return false
	}
	top := parts[0]
	for _, skip := range userDataSkipTopDirs {
		if strings.EqualFold(top, skip) {
			return true
		}
	}
	return false
}

func isSkippableCopyErr(err error) bool {
	if err == nil {
		return false
	}
	if isSkippableCopyErrPlatform(err) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "being used by another process") ||
		strings.Contains(s, "the process cannot access the file") ||
		strings.Contains(s, "resource busy")
}

func copyUserDataFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "udcopy-")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := io.Copy(tmp, in); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		cleanup()
		return err
	}
	return nil
}
