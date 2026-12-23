package platform

import (
	"crypto/sha256"
	"encoding/hex"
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
	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/settingsfile"
	"XinSteamSwitcher/internal/swapgate"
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

// userDataMoveManifestEntry records one file the initial copy carried
// across, with the source hash/size/mtime at copy time. Finalize uses
// it to tell "never copied" from "copied, then deliberately deleted in
// the new folder": the latter must not be resurrected from the old
// folder (audit5 High8). A source file whose hash changed after the
// copy is new data and still comes across.
type userDataMoveManifestEntry struct {
	Rel         string `json:"rel"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	ModUnixNano int64  `json:"modUnixNano,omitempty"`
	// CopiedUnixNano is when the initial copy landed at the
	// destination. Finalize compares it with the destination file's
	// mtime to tell a corrupted copy (mtime still the copy time,
	// hash no longer matches) from newer data the app wrote after
	// the move (mtime later, hash legitimately different).
	CopiedUnixNano int64 `json:"copiedUnixNano,omitempty"`
}

type userDataMovePending struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Version 2 markers carry Committed/Manifest. A version-0 marker
	// (written by older builds after the copy) is committed by
	// definition and has no manifest: finalize keeps the old
	// copy-missing behaviour for it rather than risk losing files.
	Version   int                         `json:"version,omitempty"`
	Committed bool                        `json:"committed,omitempty"`
	Complete  bool                        `json:"complete,omitempty"`
	Manifest  []userDataMoveManifestEntry `json:"manifest,omitempty"`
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
	if _, valid := validAbsDataPath(dest); !valid {
		return errors.New("destination must be an absolute folder path")
	}
	if _, valid := validAbsDataPath(current); !valid {
		return errors.New("current user data location must be an absolute folder path")
	}
	if err := ValidateDeleteTargetPath(dest); err != nil {
		return fmt.Errorf("unsafe destination: %w", err)
	}
	if st, err := os.Stat(current); err != nil {
		return fmt.Errorf("current user data folder is not readable: %w", err)
	} else if !st.IsDir() {
		return errors.New("current user data location is not a folder")
	}
	// Canonicalised: a junction/symlink/short-name alias of the current
	// folder (or of a folder containing it) must not slip past.
	if canonicalPathWithin(dest, current) {
		return errors.New("destination is inside the current user data folder")
	}
	if canonicalPathWithin(current, dest) {
		return errors.New("destination contains the current user data folder; moving would delete the destination during cleanup")
	}
	if exeDir != "" && canonicalPathWithin(filepath.Clean(exeDir), dest) && !settingsfile.IsDefaultUserDataDir(dest, exeDir) {
		// Copying user data over the install folder (or an ancestor of it)
		// mixes data with program files; the portable folder next to the
		// exe is the one sanctioned neighbour and is a default dir.
		if !strings.EqualFold(dest, PortableUserDataDir(exeDir)) {
			return errors.New("destination contains the application folder")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.EqualFold(canonicalForCompare(dest), canonicalForCompare(home)) {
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
			if !onlyCaches && !destIsPartialMoveCopy(current, dest, exeDir) {
				return errors.New("destination folder is not empty and is not an existing XinSteamSwitcher data folder")
			}
		}
	}
	return nil
}

// destIsPartialMoveCopy reports whether dest holds only the remains of
// an earlier failed move from current: a pending marker naming this
// pair, or files whose relative paths all exist in current (plus move
// backups/caches). Without it a failed move could never be retried to
// the same destination - the partial copy itself made the destination
// "not empty and not a data folder" (audit5 Medium). Files the copy
// would overwrite are still snapshotted by backupOverwrittenDestFiles.
func destIsPartialMoveCopy(current, dest, exeDir string) bool {
	if pending, found := loadUserDataMovePending(exeDir); found &&
		strings.EqualFold(pending.From, current) && strings.EqualFold(pending.To, dest) {
		return true
	}
	partial := false
	err := filepath.WalkDir(dest, func(path string, de os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dest, path)
		if err != nil || rel == "." {
			return err
		}
		if isUnderSkippedUserData(path, dest) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if de.Type()&os.ModeSymlink != 0 {
			return errors.New("symlink in destination")
		}
		if de.IsDir() {
			return nil
		}
		if _, err := os.Stat(filepath.Join(current, rel)); err != nil {
			return errors.New("unrelated file in destination")
		}
		partial = true
		return nil
	})
	return err == nil && partial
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
	var validFrom, validTo bool
	from, validFrom = validAbsDataPath(from)
	to, validTo = validAbsDataPath(to)
	if !validFrom || !validTo || strings.EqualFold(canonicalForCompare(from), canonicalForCompare(to)) {
		return
	}
	if st, err := os.Lstat(from); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		// A symlinked old folder is never merged from or deleted:
		// its target may be a folder the move never owned.
		if err == nil {
			log.Printf("userdata move finalize: %q is not a plain folder; leaving it alone", from)
			return
		}
		clearUserDataMovePending(exeDir)
		return
	}
	if canonicalPathWithin(to, from) || canonicalPathWithin(from, to) {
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
	manifest := map[string]userDataMoveManifestEntry{}
	pendingMatches := false
	if pending, found := loadUserDataMovePending(exeDir); found &&
		strings.EqualFold(pending.From, from) && strings.EqualFold(pending.To, to) {
		pendingMatches = true
		for _, entry := range pending.Manifest {
			manifest[strings.ToLower(entry.Rel)] = entry
		}
	}
	// The destination gets the same scrutiny as the source
	// (audit6 Medium): CLI flags alone used to aim the merge - and
	// then the old folder's deletion - at any absolute folder,
	// including Documents or the install folder. A legitimate
	// destination is the pending marker's committed folder, a
	// default location, or a folder that already holds user data.
	if err := validateFinalizeDestination(exeDir, to, pendingMatches); err != nil {
		log.Printf("userdata move finalize: refusing destination %q: %v (old folder kept)", to, err)
		return
	}
	recorded := make([]userDataMoveManifestEntry, 0, len(manifest))
	for _, entry := range manifest {
		recorded = append(recorded, entry)
	}
	// Missing-files-only merge, never an overwrite: the initial copy
	// already carried everything across atomically before the restart,
	// so a file that exists at the destination is either that copy or
	// newer data the app has written since (vault, settings). A failed
	// finalize retried on the next launch used to copy the old folder
	// over that newer data and then delete the old folder, silently
	// rolling the user back. Files only the old folder has (written
	// after the initial copy) still come across.
	if err := copyUserDataTreeOpts(from, to, userDataCopyOptions{
		skipSettingsFile: destIsCustom,
		overwrite:        false,
		finalize:         true,
		manifest:         manifest,
		record: func(entry userDataMoveManifestEntry) {
			recorded = append(recorded, entry)
		},
	}); err != nil {
		// Keep the old folder (and the pending marker) when the merge did
		// not complete: deleting it here would destroy the only copy of
		// whatever failed to copy. The next launch retries.
		log.Printf("userdata move finalize copy: %v (old folder kept)", err)
		return
	}
	// The old folder is deleted only after a complete manifest is
	// persisted: if this write fails, both folders and the pending
	// marker stay, and the next launch retries finalize instead of
	// deleting the only copy of whatever the merge missed.
	if err := writeUserDataMovePendingFull(exeDir, userDataMovePending{
		From: from, To: to, Version: 2, Committed: true, Complete: true, Manifest: recorded,
	}); err != nil {
		log.Printf("userdata move finalize: could not persist complete manifest, old folder kept: %v", err)
		return
	}
	// The move is committed: a stored absolute path naming a default
	// folder (written so the restart landed here while the old folder
	// still existed) can go back to auto-detection. The pending marker
	// keeps steering resolution here until the old folder is removed.
	if settingsfile.IsDefaultUserDataDir(to, exeDir) {
		err := UpdateAppSettings(exeDir, func(s *AppSettings) error {
			if strings.EqualFold(filepath.Clean(strings.TrimSpace(s.UserDataPath)), to) {
				s.UserDataPath = ""
			}
			return nil
		})
		if err != nil {
			log.Printf("userdata move finalize: clearing stored path: %v", err)
		}
	}
	go removeOldUserDataDirAfterExit(exeDir, from)
}

func validateFinalizeDestination(exeDir, to string, pendingMatches bool) error {
	if err := ValidateDeleteTargetPath(to); err != nil {
		return err
	}
	st, err := os.Lstat(to)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return errors.New("destination is not a plain folder")
	}
	if home, err := os.UserHomeDir(); err == nil &&
		strings.EqualFold(canonicalForCompare(to), canonicalForCompare(home)) {
		return errors.New("destination is the home folder itself")
	}
	if exeDir != "" && canonicalPathWithin(filepath.Clean(exeDir), to) &&
		!strings.EqualFold(to, PortableUserDataDir(exeDir)) {
		return errors.New("destination contains the application folder")
	}
	if pendingMatches || settingsfile.IsDefaultUserDataDir(to, exeDir) || looksLikeUserDataDir(to) {
		return nil
	}
	// A custom destination holds no settings file (it lives in the
	// bootstrap folder), so recognise it by the data it carries.
	for _, marker := range []string{"Authenticators", "SteamGuard", "AccountBrowser", "Backups", "Statistics.json"} {
		if _, err := os.Stat(filepath.Join(to, marker)); err == nil {
			return nil
		}
	}
	return errors.New("destination does not look like a user data folder and no pending move names it")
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
		from, validFrom := validAbsDataPath(cliFrom)
		to, validTo := validAbsDataPath(cliTo)
		if !validFrom || !validTo {
			return "", "", false
		}
		return from, to, true
	}
	pending, found := loadUserDataMovePending(exeDir)
	if !found || !pending.Committed {
		// An uncommitted marker is a failed initial copy kept for
		// retry to the same destination, not a move to finalize.
		return "", "", false
	}
	return pending.From, pending.To, true
}

// userDataMovePendingPath is where the pending-move marker lives: the
// per-user bootstrap folder, never beside the exe (not writable for an
// unelevated Program Files install) and never inside a user-data folder
// (the old folder is deleted when the move finalizes).
func userDataMovePendingPath() (string, error) {
	dir, err := settingsfile.BootstrapDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, userDataMovePendingFileName), nil
}

func writeUserDataMovePending(exeDir, from, to string) error {
	return writeUserDataMovePendingFull(exeDir, userDataMovePending{
		From: from, To: to, Version: 2, Committed: true,
	})
}

func writeUserDataMovePendingFull(exeDir string, pending userDataMovePending) error {
	var validFrom, validTo bool
	pending.From, validFrom = validAbsDataPath(pending.From)
	pending.To, validTo = validAbsDataPath(pending.To)
	if !validFrom || !validTo {
		return errors.New("userdata move pending paths must be absolute")
	}
	if pending.Version == 0 {
		pending.Version = 2
	}
	payload, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	path, err := userDataMovePendingPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = hardenPrivatePath(dir)
	tmp, err := os.CreateTemp(dir, "udmove-pending-")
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
	_ = hardenPrivatePath(path)
	// The bootstrap marker supersedes any legacy exe-dir marker.
	_ = os.Remove(filepath.Join(filepath.Clean(exeDir), userDataMovePendingFileName))
	return nil
}

func loadUserDataMovePending(exeDir string) (userDataMovePending, bool) {
	var b []byte
	var err error
	if path, pathErr := userDataMovePendingPath(); pathErr == nil {
		b, err = fsutil.ReadFileLimit(path, 64<<20)
	}
	if len(b) == 0 {
		// Legacy location beside the exe, written by older builds.
		b, err = fsutil.ReadFileLimit(filepath.Join(filepath.Clean(exeDir), userDataMovePendingFileName), 64<<20)
	}
	if err != nil {
		return userDataMovePending{}, false
	}
	var p userDataMovePending
	if err := json.Unmarshal(b, &p); err != nil {
		return userDataMovePending{}, false
	}
	// filepath.Clean("") is ".", which used to pass the empty check and
	// resolve user data to the process working directory.
	from, validFrom := validAbsDataPath(p.From)
	to, validTo := validAbsDataPath(p.To)
	if !validFrom || !validTo {
		return userDataMovePending{}, false
	}
	p.From, p.To = from, to
	if p.Version == 0 {
		p.Committed = true
	}
	return p, true
}

func clearUserDataMovePending(exeDir string) {
	var paths []string
	if path, err := userDataMovePendingPath(); err == nil {
		paths = append(paths, path)
	}
	paths = append(paths, filepath.Join(filepath.Clean(exeDir), userDataMovePendingFileName))
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("userdata move pending remove: %v", err)
		}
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
	// The move copies the data folder and restarts the process: a swap
	// running through either wrote settings and account files into a
	// folder being copied, or was cut in half by the restart. Claim the
	// gate for the whole move; released only on a failure path, since
	// success exits.
	releaseSwap, gateErr := swapgate.Begin()
	if gateErr != nil {
		return gateErr
	}
	defer releaseSwap()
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
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return fmt.Errorf("create destination: %w", err)
	}
	// An existing destination folder keeps its ACL: on a shared folder
	// the copied vault would be readable by every local user. Restrict
	// the root (inheritable on Windows) before anything lands in it.
	if err := hardenPrivatePath(dest); err != nil {
		log.Printf("userdata move: could not restrict destination permissions on %q: %v", dest, err)
	}
	if _, err := backupOverwrittenDestFiles(current, dest); err != nil {
		return err
	}
	total, err := countUserDataCopyFiles(current)
	if err != nil {
		return err
	}
	destIsCustom := !settingsfile.IsDefaultUserDataDir(dest, exeDir)
	// Resume manifest from an earlier failed attempt to this same
	// destination: files it already carried across (and that are
	// unchanged) are not copied again.
	resume := map[string]userDataMoveManifestEntry{}
	if pending, found := loadUserDataMovePending(exeDir); found && !pending.Committed &&
		strings.EqualFold(pending.From, current) && strings.EqualFold(pending.To, dest) {
		for _, entry := range pending.Manifest {
			resume[strings.ToLower(entry.Rel)] = entry
		}
	}
	var recorded []userDataMoveManifestEntry
	emitUserDataMoveProgress("copying", 0, total)
	if err := copyUserDataTreeOpts(current, dest, userDataCopyOptions{
		skipSettingsFile: destIsCustom,
		overwrite:        true,
		manifest:         resume,
		resume:           len(resume) > 0,
		onProgress: func(done int) {
			emitUserDataMoveProgress("copying", done, total)
		},
		record: func(entry userDataMoveManifestEntry) {
			recorded = append(recorded, entry)
		},
	}); err != nil {
		// Keep an uncommitted manifest so retrying to the same
		// destination resumes instead of being rejected for the
		// partial copy it left behind. Resolution/finalize ignore
		// uncommitted markers, so the app keeps using the old folder.
		if wErr := writeUserDataMovePendingFull(exeDir, userDataMovePending{
			From: current, To: dest, Version: 2, Committed: false, Manifest: recorded,
		}); wErr != nil {
			log.Printf("userdata move: could not record partial-copy manifest: %v", wErr)
		}
		return err
	}
	var previousPath string
	if s, err := loadSettings(exeDir); err == nil {
		previousPath = s.UserDataPath
	}
	// Pending marker first, then the settings switch: if either fails the
	// app keeps running against the old folder with settings still naming
	// it, instead of split-brain (settings naming the new folder while
	// this process keeps writing to the old one).
	if err := writeUserDataMovePendingFull(exeDir, userDataMovePending{
		From: current, To: dest, Version: 2, Committed: true, Manifest: recorded,
	}); err != nil {
		return err
	}
	// Portable is stored as "no path" so the folder can travel with the
	// exe; the pending marker steers auto-detection to it until the old
	// folder is gone. Other destinations keep their absolute path.
	// Load-mutate-save under the settings lock: a snapshot taken before
	// the (long) copy would drop fields another writer changed meanwhile.
	if err := UpdateAppSettings(exeDir, func(settings *AppSettings) error {
		previousPath = settings.UserDataPath
		if strings.EqualFold(dest, PortableUserDataDir(exeDir)) {
			settings.UserDataPath = ""
		} else {
			settings.UserDataPath = dest
		}
		return nil
	}); err != nil {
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
		rbErr := UpdateAppSettings(exeDir, func(settings *AppSettings) error {
			settings.UserDataPath = previousPath
			return nil
		})
		if rbErr != nil {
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
	return copyUserDataTreeMode(src, dst, skipSettingsFile, true, onProgress)
}

// copyUserDataTreeMode copies the tree; with overwrite=false existing
// destination files are left untouched (finalize merge, see
// FinalizeUserDataMove).
func copyUserDataTreeMode(src, dst string, skipSettingsFile, overwrite bool, onProgress userDataCopyProgressFn) error {
	return copyUserDataTreeOpts(src, dst, userDataCopyOptions{
		skipSettingsFile: skipSettingsFile, overwrite: overwrite, onProgress: onProgress,
	})
}

type userDataCopyOptions struct {
	skipSettingsFile bool
	overwrite        bool
	onProgress       userDataCopyProgressFn
	// manifest holds entries from the initial copy (finalize) or a
	// failed attempt (resume). record, when set, is called for every
	// file this pass carries across or confirms already carried.
	manifest map[string]userDataMoveManifestEntry
	record   func(userDataMoveManifestEntry)
	finalize bool
	resume   bool
}

func copyUserDataTreeOpts(src, dst string, opts userDataCopyOptions) error {
	done := 0
	return filepath.WalkDir(src, func(path string, de os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if isUnderSkippedUserData(path, src) {
				return nil
			}
			// A locked/unreadable non-cache file aborts the move: skipping
			// it silently and then deleting the old folder destroyed the
			// only copy. Only the recreatable WebView caches may be left.
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		// Only the top-level settings file is skipped for a custom
		// destination (it lives in the bootstrap folder there); a
		// nested file that happens to share the name is user data and
		// must move with everything else (audit5 Low).
		if opts.skipSettingsFile && strings.EqualFold(rel, settingsfile.FileName) {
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
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			// 0o700 is meaningless on Windows: set the owner-only DACL
			// so a shared destination folder cannot expose the copy.
			_ = hardenPrivatePath(target)
			return nil
		}
		if de.Type()&os.ModeSymlink != 0 {
			// Not carried across, and cleanup deletes the old folder:
			// abort rather than silently dropping the link (or, for a
			// junction, the only pointer to its target).
			return fmt.Errorf("user data contains a symlink that cannot be moved automatically: %s (remove it or move the data manually)", path)
		}
		if !de.Type().IsRegular() {
			// FIFO/device/socket: opening can block forever, and
			// cleanup would delete the old folder regardless.
			return fmt.Errorf("user data contains a non-regular file that cannot be moved automatically: %s", path)
		}
		relKey := strings.ToLower(filepath.ToSlash(rel))
		if !opts.overwrite {
			if tst, err := os.Lstat(target); err == nil {
				// An existing destination only counts when it is a
				// plain readable file (audit6 High): a symlink,
				// folder or FIFO at the target used to satisfy
				// "already copied", after which finalize deleted
				// the old folder - the only real copy.
				if tst.Mode()&os.ModeSymlink != 0 || !tst.Mode().IsRegular() {
					return fmt.Errorf("destination %s is not a plain file; old folder kept", target)
				}
				if opts.finalize {
					if entry, ok := opts.manifest[relKey]; ok {
						srcSize, srcHash, herr := hashUserDataFile(path)
						if herr == nil && srcSize == entry.Size && srcHash == entry.SHA256 {
							dstSize, dstHash, derr := hashUserDataFile(target)
							if derr != nil {
								return fmt.Errorf("verify destination %s: %w (old folder kept)", target, derr)
							}
							if dstSize != entry.Size || dstHash != entry.SHA256 {
								// Hash mismatch with the copy-time
								// mtime is a corrupted copy: fall
								// through and re-copy from the old
								// folder. A later mtime is newer
								// data written after the move and
								// must not be rolled back. Legacy
								// manifests carry no copy time, so
								// they keep the newer-data reading.
								if entry.CopiedUnixNano > 0 &&
									tst.ModTime().UnixNano() <= entry.CopiedUnixNano+int64(2*time.Second) {
									goto copyFile
								}
							}
						}
					}
				}
				done++
				if opts.onProgress != nil {
					opts.onProgress(done)
				}
				return nil
			}
			// Finalize, destination missing: if the manifest proves
			// this exact source content was already copied across,
			// its absence is a deliberate deletion in the new folder
			// - do not resurrect it. Changed source content is new
			// data written after the copy and still comes across.
			if opts.finalize {
				if entry, ok := opts.manifest[relKey]; ok {
					size, hash, herr := hashUserDataFile(path)
					if herr == nil && size == entry.Size && hash == entry.SHA256 {
						done++
						if opts.onProgress != nil {
							opts.onProgress(done)
						}
						return nil
					}
				}
			}
		}
		if opts.resume {
			if entry, ok := opts.manifest[relKey]; ok {
				// Verify the destination's contents, not just its
				// size (audit6 High): a same-size corrupted or
				// swapped target resumed as "already copied" and
				// the old folder was then deleted.
				if tst, err := os.Lstat(target); err == nil && tst.Mode().IsRegular() && tst.Size() == entry.Size {
					if dstSize, dstHash, derr := hashUserDataFile(target); derr == nil &&
						dstSize == entry.Size && dstHash == entry.SHA256 {
						if size, hash, herr := hashUserDataFile(path); herr == nil &&
							size == entry.Size && hash == entry.SHA256 {
							if opts.record != nil {
								opts.record(entry)
							}
							done++
							if opts.onProgress != nil {
								opts.onProgress(done)
							}
							return nil
						}
					}
				}
			}
		}
	copyFile:
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		size, hash, err := copyUserDataFileHashed(path, target)
		if err != nil {
			return fmt.Errorf("copy %s: %w (move aborted, old folder kept)", path, err)
		}
		if opts.record != nil {
			entry := userDataMoveManifestEntry{
				Rel: filepath.ToSlash(rel), Size: size, SHA256: hash,
				CopiedUnixNano: time.Now().UnixNano(),
			}
			if info, ierr := de.Info(); ierr == nil {
				entry.ModUnixNano = info.ModTime().UnixNano()
			}
			opts.record(entry)
		}
		done++
		if opts.onProgress != nil {
			opts.onProgress(done)
		}
		return nil
	})
}

func hashUserDataFile(path string) (int64, string, error) {
	if st, err := os.Lstat(path); err != nil {
		return 0, "", err
	} else if !st.Mode().IsRegular() {
		return 0, "", fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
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
	// Snapshots of a previous move's overwritten destination files stay
	// where they are; carrying them along would nest a backup per move.
	if strings.HasPrefix(strings.ToLower(top), userDataMoveBackupPrefix) {
		return true
	}
	if len(parts) == 1 && strings.EqualFold(top, userDataMovePendingFileName) {
		return true
	}
	return false
}

const userDataMoveBackupPrefix = ".xss-move-backup-"

// backupOverwrittenDestFiles snapshots every destination file the copy is
// about to overwrite into dest/.xss-move-backup-<timestamp>/, preserving
// relative paths. Moving onto an existing data folder used to overwrite it
// with no confirmation and no way back. A failure aborts the move before
// anything is overwritten. Returns the backup folder, or "" when nothing
// would be overwritten.
func backupOverwrittenDestFiles(src, dest string) (string, error) {
	var rels []string
	err := filepath.WalkDir(dest, func(path string, de os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dest, path)
		if err != nil || rel == "." {
			return err
		}
		if isUnderSkippedUserData(path, dest) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if de.IsDir() || !de.Type().IsRegular() {
			return nil
		}
		if st, err := os.Stat(filepath.Join(src, rel)); err == nil && !st.IsDir() {
			// Identical to the source (a resumed partial copy): nothing
			// is about to be lost, so no snapshot is needed.
			if _, srcHash, herr := hashUserDataFile(filepath.Join(src, rel)); herr == nil {
				if _, dstHash, derr := hashUserDataFile(path); derr == nil && srcHash == dstHash {
					return nil
				}
			}
			rels = append(rels, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(rels) == 0 {
		return "", nil
	}
	backupDir := filepath.Join(dest, userDataMoveBackupPrefix+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", err
	}
	_ = hardenPrivatePath(backupDir)
	for _, rel := range rels {
		target := filepath.Join(backupDir, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		_ = hardenPrivatePath(filepath.Dir(target))
		if err := copyUserDataFile(filepath.Join(dest, rel), target); err != nil {
			return "", fmt.Errorf("back up destination file %s before overwrite: %w", rel, err)
		}
	}
	log.Printf("userdata move: %d existing destination file(s) backed up to %s", len(rels), backupDir)
	return backupDir, nil
}

func copyUserDataFile(src, dst string) error {
	_, _, err := copyUserDataFileHashed(src, dst)
	return err
}

// copyUserDataFileHashed copies and returns the size/SHA-256 of the
// bytes copied, for the move manifest.
func copyUserDataFileHashed(src, dst string) (int64, string, error) {
	if st, err := os.Lstat(src); err != nil {
		return 0, "", err
	} else if !st.Mode().IsRegular() {
		return 0, "", fmt.Errorf("%s is not a regular file", src)
	}
	if st, err := os.Lstat(dst); err == nil && st.IsDir() {
		return 0, "", fmt.Errorf("destination %s is a folder", dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return 0, "", err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "udcopy-")
	if err != nil {
		return 0, "", err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	// Restrict before the contents land: the temp file inherits the
	// destination folder's ACL, which on a shared folder would expose
	// the vault copy to other local users, and the rename keeps it.
	if err := hardenPrivatePath(tmpPath); err != nil {
		cleanup()
		return 0, "", fmt.Errorf("restrict permissions on %q: %w", tmpPath, err)
	}
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), in)
	if err != nil {
		cleanup()
		return 0, "", err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return 0, "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return 0, "", err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		cleanup()
		return 0, "", err
	}
	// Verify what actually landed at the destination before the
	// caller records it as copied (and eventually deletes the old
	// folder): the stream hash only proves what was read.
	dstSize, dstHash, err := hashUserDataFile(dst)
	if err != nil {
		return 0, "", fmt.Errorf("verify copied file %s: %w", dst, err)
	}
	if dstSize != size || dstHash != hex.EncodeToString(h.Sum(nil)) {
		return 0, "", fmt.Errorf("copied file %s does not match the source (destination corrupted or swapped)", dst)
	}
	return size, dstHash, nil
}
