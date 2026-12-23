package platform

import (
	"archive/zip"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/winutil"
)

var (
	// ErrBackupRestoreBusy reports a backup/restore already in flight.
	ErrBackupRestoreBusy = errors.New("a backup or restore is already in progress")
	// ErrBackupEmpty reports a backup with nothing to archive, or an
	// archive with nothing to restore. Either used to report success.
	ErrBackupEmpty = errors.New("backup contains no files")
	// ErrSteamRunningForRestore reports Steam owning the files a restore
	// would overwrite.
	ErrSteamRunningForRestore = errors.New("Steam is running; close Steam before restoring a backup")
)

// steamRunningForRestore is a seam for tests.
var steamRunningForRestore = func(exeNames []string) (bool, error) {
	return winutil.ProcessImageRunning(exeNames)
}

func (p *PlatformService) tryBackupLock() (func(), error) {
	if !p.backupMu.TryLock() {
		return nil, ErrBackupRestoreBusy
	}
	return p.backupMu.Unlock, nil
}

type BackupResult struct {
	ArchivePath  string `json:"archivePath"`
	Files        int    `json:"files"`
	Bytes        int64  `json:"bytes"`
	RestoredFrom string `json:"restoredFrom,omitempty"`
	// SafetyBackupPath is the archive of the pre-restore config/userdata a
	// restore wrote before overwriting anything.
	SafetyBackupPath string `json:"safetyBackupPath,omitempty"`
	// Skipped lists paths a backup/restore deliberately did not touch
	// (symlinks/junctions, unreadable entries): the result is partial
	// and Warning says so, instead of the whole operation failing or
	// silently claiming completeness (audit5 Medium).
	Skipped []string `json:"skipped,omitempty"`
	Warning string   `json:"warning,omitempty"`
}

type backupMapping struct {
	sourcePath string
	archiveRel string
}

func (p *PlatformService) HasPlatformBackupFolders(platformKey string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	d, err := p.loadDescriptorUnlocked(platformKey)
	if err != nil {
		return false, err
	}
	for src := range d.Extras.BackupFolders {
		if strings.TrimSpace(src) != "" {
			return true, nil
		}
	}
	return false, nil
}

func (p *PlatformService) BackupPlatform(platformKey string, everything bool) (BackupResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return BackupResult{}, err
	}
	platformKey = SteamPlatformName
	unlock, err := p.tryBackupLock()
	if err != nil {
		return BackupResult{}, err
	}
	defer unlock()
	p.mu.Lock()
	d, err := p.loadDescriptorUnlocked(platformKey)
	if err != nil {
		p.mu.Unlock()
		return BackupResult{}, err
	}
	folder, err := p.getPlatformInstallFolderUnlocked(platformKey)
	p.mu.Unlock()
	if err != nil {
		return BackupResult{}, err
	}
	if strings.TrimSpace(folder) == "" {
		return BackupResult{}, fmt.Errorf("%s install location not found", platformKey)
	}

	mappings, err := resolveBackupMappings(d, PathTokenContext{PlatformFolder: folder})
	if err != nil {
		return BackupResult{}, err
	}
	if len(mappings) == 0 {
		return BackupResult{}, errors.New("no backup folders configured")
	}

	backupDir, err := platformBackupDir(platformKey)
	if err != nil {
		return BackupResult{}, err
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return BackupResult{}, err
	}
	_ = hardenPrivatePath(backupDir)
	now := time.Now()
	archive := filepath.Join(
		backupDir,
		fmt.Sprintf("Backup_%s_%s_%d.zip", safeBackupPlatformName(platformKey), now.Format("2006-01-02_15-04-05"), now.UnixNano()),
	)
	// Steam rewrites config/userdata while it runs; archiving underneath
	// it captures a torn, half-written state that only looks like a
	// backup. Refuse while it runs, and discard the archive if it
	// started mid-backup.
	if err := requireSteamStoppedForRestore(d); err != nil {
		return BackupResult{}, err
	}
	files, bytesWritten, skipped, err := writeBackupArchiveReport(archive, mappings, d.Extras.BackupFileTypesInclude, d.Extras.BackupFileTypesIgnore, everything)
	if err != nil {
		return BackupResult{}, err
	}
	if err := requireSteamStoppedForRestore(d); err != nil {
		_ = os.Remove(archive)
		return BackupResult{}, fmt.Errorf("Steam started during backup; partial archive discarded: %w", err)
	}
	prunePlatformBackups(backupDir, safeBackupPlatformName(platformKey), platformBackupRetention, archive)
	result := BackupResult{
		ArchivePath: archive,
		Files:       files,
		Bytes:       bytesWritten,
		Skipped:     skipped,
	}
	if len(skipped) > 0 {
		result.Warning = fmt.Sprintf("Partial backup: %d path(s) were skipped (symlink/junction or unreadable) and are not in the archive.", len(skipped))
	}
	return result, nil
}

const platformBackupRetention = 20

// prunePlatformBackups keeps the newest keep regular Backup archives
// (by the timestamp in the filename, not mtime: copying an old archive
// back must not make it "newest"). Best effort.
func prunePlatformBackups(backupDir, safePlatform string, keep int, keepPath string) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	prefix := "Backup_" + safePlatform + "_"
	type candidate struct {
		path string
		when time.Time
	}
	var candidates []candidate
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) ||
			!strings.HasSuffix(strings.ToLower(entry.Name()), ".zip") {
			continue
		}
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{
			filepath.Join(backupDir, entry.Name()),
			backupArchiveTime(entry.Name(), fi.ModTime()),
		})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].when.After(candidates[j].when) })
	kept := 0
	for _, c := range candidates {
		if keepPath != "" && strings.EqualFold(c.path, keepPath) {
			continue
		}
		kept++
		if kept > keep {
			_ = os.Remove(c.path)
		}
	}
}

// backupArchiveTime extracts the creation time embedded in a backup
// filename (Backup_<platform>_2006-01-02_15-04-05_<unixnano>.zip, same
// for SafetyBackup_), falling back to the file mtime for foreign names.
func backupArchiveTime(name string, mod time.Time) time.Time {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	parts := strings.Split(base, "_")
	if len(parts) >= 4 {
		if t, err := time.ParseInLocation("2006-01-02_15-04-05",
			parts[len(parts)-3]+"_"+parts[len(parts)-2], time.Local); err == nil {
			// Same-second archives order by the UnixNano suffix:
			// second precision alone made "latest" (and pruning)
			// pick whichever same-second file the directory
			// listing happened to return first (audit6 Medium).
			if nano, nerr := strconv.ParseInt(parts[len(parts)-1], 10, 64); nerr == nil && nano > 0 {
				t = t.Add(time.Duration(nano % int64(time.Second)))
			}
			return t
		}
	}
	return mod
}

func (p *PlatformService) OpenPlatformBackupFolder(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = SteamPlatformName
	p.mu.Lock()
	_, err := p.loadDescriptorUnlocked(platformKey)
	p.mu.Unlock()
	if err != nil {
		return err
	}
	backupDir, err := platformBackupDir(platformKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return err
	}
	_ = hardenPrivatePath(backupDir)
	return OpenPathInFileManager(backupDir)
}

// LatestPlatformBackupArchive names the archive RestoreLatestPlatformBackup
// would restore, so the UI can ask for confirmation naming that exact file
// instead of overwriting config/userdata sight unseen.
func (p *PlatformService) LatestPlatformBackupArchive(platformKey string) (string, error) {
	if err := security.RequireUnlocked(); err != nil {
		return "", err
	}
	platformKey = SteamPlatformName
	p.mu.Lock()
	_, err := p.loadDescriptorUnlocked(platformKey)
	p.mu.Unlock()
	if err != nil {
		return "", err
	}
	backupDir, err := platformBackupDir(platformKey)
	if err != nil {
		return "", err
	}
	return latestBackupZip(backupDir, safeBackupPlatformName(platformKey))
}

func (p *PlatformService) RestoreLatestPlatformBackup(platformKey string) (BackupResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return BackupResult{}, err
	}
	platformKey = SteamPlatformName
	unlock, err := p.tryBackupLock()
	if err != nil {
		return BackupResult{}, err
	}
	defer unlock()
	p.mu.Lock()
	d, err := p.loadDescriptorUnlocked(platformKey)
	if err != nil {
		p.mu.Unlock()
		return BackupResult{}, err
	}
	folder, err := p.getPlatformInstallFolderUnlocked(platformKey)
	p.mu.Unlock()
	if err != nil {
		return BackupResult{}, err
	}
	if strings.TrimSpace(folder) == "" {
		return BackupResult{}, fmt.Errorf("%s install location not found", platformKey)
	}

	mappings, err := resolveBackupMappings(d, PathTokenContext{PlatformFolder: folder})
	if err != nil {
		return BackupResult{}, err
	}
	if len(mappings) == 0 {
		return BackupResult{}, errors.New("no backup folders configured")
	}

	backupDir, err := platformBackupDir(platformKey)
	if err != nil {
		return BackupResult{}, err
	}
	archive, err := latestBackupZip(backupDir, safeBackupPlatformName(platformKey))
	if err != nil {
		return BackupResult{}, err
	}

	_ = hardenPrivatePath(backupDir)
	restoreRoot, err := os.MkdirTemp(backupDir, "restore-*")
	if err != nil {
		return BackupResult{}, err
	}
	defer func() { _ = os.RemoveAll(restoreRoot) }()
	// Extracted Steam config/userdata inherits the backup folder ACL;
	// restrict the temp root (inheritable on Windows) before extraction.
	_ = hardenPrivatePath(restoreRoot)

	// Steam owns config/userdata while it runs and rewrites them on exit,
	// so a restore underneath it is silently undone (or half-applied).
	// Refuse before touching anything; checked again just before the
	// overwrite, since extraction and the safety backup take a while.
	if err := requireSteamStoppedForRestore(d); err != nil {
		return BackupResult{}, err
	}
	files, bytesWritten, err := extractZipSafely(archive, restoreRoot)
	if err != nil {
		return BackupResult{}, err
	}
	if files == 0 || countMappedRestoreFiles(restoreRoot, mappings) == 0 {
		return BackupResult{}, fmt.Errorf("%w: %s", ErrBackupEmpty, archive)
	}
	// Safety backup of the current config/userdata before anything is
	// overwritten. Everything, not just the backup file types: a restore
	// replaces whatever the archive holds. The distinct prefix keeps it out
	// of latestBackupZip, so the next restore does not silently pick the
	// pre-restore state. If this fails, nothing has been overwritten yet.
	safetyArchive := filepath.Join(
		backupDir,
		fmt.Sprintf("SafetyBackup_%s_%s_%d.zip", safeBackupPlatformName(platformKey),
			time.Now().Format("2006-01-02_15-04-05"), time.Now().UnixNano()),
	)
	_, _, safetySkipped, err := writeSafetyBackupArchiveReport(safetyArchive, mappings)
	if err == nil && len(safetySkipped) > 0 {
		// A partial safety snapshot cannot roll back what it missed:
		// restoring over (or pruning) an unsnapshotted file would lose
		// it for good if the restore then failed. Abort before
		// anything is overwritten (audit6 High).
		err = fmt.Errorf("safety backup is partial (%d path(s) skipped, first: %s)", len(safetySkipped), safetySkipped[0])
	}
	if err != nil {
		// Repeated failed restores each left a full safety snapshot;
		// retention applies on failure paths too, not only success.
		pruneSafetyBackups(backupDir, safeBackupPlatformName(platformKey), safetyBackupRetention)
		return BackupResult{}, fmt.Errorf("safety backup before restore failed, nothing was overwritten: %w", err)
	}
	// Prune on every exit from here, not just success: repeated failed
	// restores each left a full safety snapshot behind, growing without
	// bound. Retention keeps the newest few including this one, so the
	// rollback below still has its archive.
	defer pruneSafetyBackups(backupDir, safeBackupPlatformName(platformKey), safetyBackupRetention)
	if err := requireSteamStoppedForRestore(d); err != nil {
		pruneSafetyBackups(backupDir, safeBackupPlatformName(platformKey), safetyBackupRetention)
		return BackupResult{}, err
	}
	guard := func() error { return requireSteamStoppedForRestore(d) }
	restoreSkipped, err := restoreExtractedBackupReport(restoreRoot, mappings, d.Extras.BackupFileTypesInclude, d.Extras.BackupFileTypesIgnore, false, guard)
	if err != nil {
		// A half-applied restore is worse than none: put the pre-restore
		// state back from the safety archive before reporting failure.
		if rbErr := rollbackRestorePreserving(safetyArchive, backupDir, mappings, safetySkipped); rbErr != nil {
			// Keep this safety archive for manual recovery; prune only
			// older ones beyond retention.
			pruneSafetyBackupsKeeping(backupDir, safeBackupPlatformName(platformKey), safetyBackupRetention, safetyArchive)
			return BackupResult{}, fmt.Errorf("restore failed (%w) and rolling back from %s also failed: %v", err, safetyArchive, rbErr)
		}
		pruneSafetyBackups(backupDir, safeBackupPlatformName(platformKey), safetyBackupRetention)
		return BackupResult{}, fmt.Errorf("restore failed and was rolled back from %s: %w", safetyArchive, err)
	}

	skipped := restoreSkipped
	result := BackupResult{
		ArchivePath:      archive,
		Files:            files,
		Bytes:            bytesWritten,
		RestoredFrom:     archive,
		SafetyBackupPath: safetyArchive,
		Skipped:          skipped,
	}
	if len(skipped) > 0 {
		result.Warning = fmt.Sprintf("Partial restore: %d path(s) were skipped (symlink/junction or unreadable) and were left as they were. The pre-restore safety backup is at %s.", len(skipped), safetyArchive)
	}
	return result, nil
}

const safetyBackupRetention = 3

// pruneSafetyBackups deletes all but the newest keep SafetyBackup archives
// for the platform. Best effort: a file that cannot be removed is left.
func pruneSafetyBackups(backupDir, safePlatform string, keep int) {
	pruneSafetyBackupsKeeping(backupDir, safePlatform, keep, "")
}

// pruneSafetyBackupsKeeping is pruneSafetyBackups with one archive that
// must survive regardless of age (the safety snapshot a failed rollback
// left for manual recovery).
func pruneSafetyBackupsKeeping(backupDir, safePlatform string, keep int, keepPath string) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	prefix := "SafetyBackup_" + safePlatform + "_"
	type candidate struct {
		path string
		mod  time.Time
	}
	var candidates []candidate
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) ||
			!strings.HasSuffix(strings.ToLower(entry.Name()), ".zip") {
			continue
		}
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{filepath.Join(backupDir, entry.Name()), backupArchiveTime(entry.Name(), fi.ModTime())})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].mod.After(candidates[j].mod) })
	kept := 0
	for _, c := range candidates {
		if keepPath != "" && strings.EqualFold(c.path, keepPath) {
			continue
		}
		kept++
		if kept > keep {
			_ = os.Remove(c.path)
		}
	}
}

func resolveBackupMappings(d Descriptor, ctx PathTokenContext) ([]backupMapping, error) {
	if len(d.Extras.BackupFolders) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(d.Extras.BackupFolders))
	for src := range d.Extras.BackupFolders {
		keys = append(keys, src)
	}
	sort.Strings(keys)

	out := make([]backupMapping, 0, len(keys))
	for _, src := range keys {
		sourcePath, err := resolveBackupSourcePath(src, ctx)
		if err != nil {
			return nil, err
		}
		archiveRel, err := sanitizeBackupRelativePath(d.Extras.BackupFolders[src], sourcePath)
		if err != nil {
			return nil, err
		}
		out = append(out, backupMapping{sourcePath: sourcePath, archiveRel: archiveRel})
	}
	// Overlapping mappings corrupt both directions: backup archives the
	// same files twice under two names, restore prunes one mapping's
	// files as the other's stale entries. Reject duplicates and nesting
	// in either the source or the archive namespace.
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if pathWithin(out[i].sourcePath, out[j].sourcePath) || pathWithin(out[j].sourcePath, out[i].sourcePath) {
				return nil, fmt.Errorf("backup folders overlap: %s and %s", out[i].sourcePath, out[j].sourcePath)
			}
			if pathWithin(out[i].archiveRel, out[j].archiveRel) || pathWithin(out[j].archiveRel, out[i].archiveRel) {
				return nil, fmt.Errorf("backup archive folders overlap: %s and %s", out[i].archiveRel, out[j].archiveRel)
			}
		}
	}
	return out, nil
}

func resolveBackupSourcePath(raw string, ctx PathTokenContext) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty backup source path")
	}
	expanded := ExpandPathTokens(raw, ctx)
	if hasPlaceholderToken(expanded) {
		return "", fmt.Errorf("backup source path has unresolved placeholder: %s", raw)
	}
	expanded = filepath.Clean(strings.TrimSpace(expanded))
	if expanded == "" || expanded == "." || isVolumeRoot(expanded) {
		return "", fmt.Errorf("unsafe backup source path resolves to root: %s", raw)
	}
	return expanded, nil
}

func sanitizeBackupRelativePath(rel, sourcePath string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		rel = filepath.Base(sourcePath)
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("backup relative path must not be absolute: %s", rel)
	}
	if err := validateArchiveComponents(filepath.ToSlash(rel)); err != nil {
		return "", err
	}
	rel = filepath.Clean(filepath.FromSlash(rel))
	if rel == "." || strings.HasPrefix(rel, "..") || strings.Contains(rel, ":") {
		return "", fmt.Errorf("unsafe backup relative path: %s", rel)
	}
	return rel, nil
}

func shouldIncludeBackupFile(path string, includeSet, ignoreSet map[string]struct{}, everything bool) bool {
	if everything {
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	if len(includeSet) > 0 {
		_, ok := includeSet[ext]
		return ok
	}
	if len(ignoreSet) > 0 {
		_, skip := ignoreSet[ext]
		return !skip
	}
	return true
}

func normalizeExtensionSet(exts []string) map[string]struct{} {
	out := make(map[string]struct{}, len(exts))
	for _, ext := range exts {
		ext = strings.TrimSpace(strings.ToLower(ext))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		out[ext] = struct{}{}
	}
	return out
}

// writeBackupArchive archives every mapping. A configured source that is
// missing, or a result with no files, is an error and leaves no archive
// behind: an empty zip used to become the latest restore candidate and
// "restore" nothing successfully.
func writeBackupArchive(archivePath string, mappings []backupMapping, include, ignore []string, everything bool) (int, int64, error) {
	files, n, _, err := writeBackupArchiveReport(archivePath, mappings, include, ignore, everything)
	return files, n, err
}

func writeBackupArchiveReport(archivePath string, mappings []backupMapping, include, ignore []string, everything bool) (int, int64, []string, error) {
	return writeBackupArchiveMode(archivePath, mappings, include, ignore, everything, false)
}

// writeSafetyBackupArchive is the pre-restore snapshot. Sources that do not
// exist yet (a fresh install) and an empty result are legitimate there:
// rollback reads absence as "remove what the restore created".
func writeSafetyBackupArchive(archivePath string, mappings []backupMapping) (int, int64, error) {
	files, n, _, err := writeSafetyBackupArchiveReport(archivePath, mappings)
	return files, n, err
}

func writeSafetyBackupArchiveReport(archivePath string, mappings []backupMapping) (int, int64, []string, error) {
	return writeBackupArchiveMode(archivePath, mappings, nil, nil, true, true)
}

func writeBackupArchiveMode(archivePath string, mappings []backupMapping, include, ignore []string, everything, allowMissing bool) (int, int64, []string, error) {
	// Written beside the destination under a name latestBackupZip never
	// matches, then renamed: a concurrent reader cannot pick a partial
	// archive, and a failed backup leaves the previous latest untouched.
	tmpPath := fmt.Sprintf("%s.tmp-%d", archivePath, time.Now().UnixNano())
	// 0o600 + DACL hardening: a backup holds Steam config/userdata, and
	// Unix modes alone do not restrict anything on Windows.
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, 0, nil, err
	}
	_ = hardenPrivatePath(tmpPath)
	complete := false
	defer func() {
		_ = f.Close()
		if !complete {
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(f)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return newDeflateBestWriter(w)
	})

	includeSet := normalizeExtensionSet(include)
	ignoreSet := normalizeExtensionSet(ignore)
	files := 0
	var bytesWritten int64
	var skipped []string

	for _, m := range mappings {
		if lst, lerr := os.Lstat(m.sourcePath); lerr == nil && lst.Mode()&os.ModeSymlink != 0 {
			skipped = append(skipped, m.sourcePath)
			continue
		}
		st, err := os.Stat(m.sourcePath)
		if err != nil {
			if os.IsNotExist(err) && allowMissing {
				continue
			}
			_ = zw.Close()
			if os.IsNotExist(err) {
				return 0, 0, nil, fmt.Errorf("backup source does not exist: %s", m.sourcePath)
			}
			return 0, 0, nil, err
		}

		if !st.IsDir() {
			if !shouldIncludeBackupFile(m.sourcePath, includeSet, ignoreSet, everything) {
				continue
			}
			n, err := addFileToZip(zw, m.sourcePath, m.archiveRel)
			if err != nil {
				if errors.Is(err, errBackupEntrySkipped) {
					skipped = append(skipped, m.sourcePath)
					continue
				}
				_ = zw.Close()
				return 0, 0, nil, err
			}
			files++
			bytesWritten += n
			continue
		}

		err = filepath.WalkDir(m.sourcePath, func(path string, de os.DirEntry, walkErr error) error {
			if walkErr != nil {
				// Unreadable entry/subtree: skip it and report the
				// backup as partial instead of failing outright.
				skipped = append(skipped, path)
				return nil
			}
			if de.IsDir() {
				return nil
			}
			if de.Type()&os.ModeSymlink != 0 || !de.Type().IsRegular() {
				// Never follow a symlink/junction out of the backup
				// tree; skip and report it.
				skipped = append(skipped, path)
				return nil
			}
			if !shouldIncludeBackupFile(path, includeSet, ignoreSet, everything) {
				return nil
			}
			rel, err := filepath.Rel(m.sourcePath, path)
			if err != nil {
				return err
			}
			zipPath := filepath.Join(m.archiveRel, rel)
			n, err := addFileToZip(zw, path, zipPath)
			if err != nil {
				if errors.Is(err, errBackupEntrySkipped) {
					skipped = append(skipped, path)
					return nil
				}
				return err
			}
			files++
			bytesWritten += n
			return nil
		})
		if err != nil {
			_ = zw.Close()
			return 0, 0, nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return 0, 0, nil, err
	}
	if files == 0 && !allowMissing {
		return 0, 0, skipped, ErrBackupEmpty
	}
	if err := f.Sync(); err != nil {
		return 0, 0, nil, err
	}
	if err := f.Close(); err != nil {
		return 0, 0, nil, err
	}
	if err := os.Rename(tmpPath, archivePath); err != nil {
		return 0, 0, nil, err
	}
	complete = true
	_ = hardenPrivatePath(archivePath)
	return files, bytesWritten, skipped, nil
}

func requireSteamStoppedForRestore(d Descriptor) error {
	names := d.ExesToEnd
	if len(names) == 0 {
		names = []string{"steam.exe", "steam", "steam_osx"}
	}
	running, err := steamRunningForRestore(names)
	if err != nil {
		return fmt.Errorf("cannot tell whether Steam is running, refusing to restore: %w", err)
	}
	if running {
		return ErrSteamRunningForRestore
	}
	return nil
}

// countMappedRestoreFiles counts extracted files that land inside a mapping;
// an archive of unrelated entries restores nothing and must not succeed.
func countMappedRestoreFiles(restoreRoot string, mappings []backupMapping) int {
	count := 0
	for _, m := range mappings {
		from := filepath.Join(restoreRoot, filepath.FromSlash(m.archiveRel))
		st, err := os.Stat(from)
		if err != nil {
			continue
		}
		if !st.IsDir() {
			count++
			continue
		}
		_ = filepath.WalkDir(from, func(_ string, de os.DirEntry, err error) error {
			if err == nil && !de.IsDir() {
				count++
			}
			return nil
		})
	}
	return count
}

// rollbackRestore re-applies the safety archive with full-mirror semantics:
// files the failed restore created go away, files it overwrote or pruned
// come back. A mapping absent from the safety archive did not exist before
// the restore, so its target is removed.
func rollbackRestore(safetyArchive, backupDir string, mappings []backupMapping) error {
	return rollbackRestorePreserving(safetyArchive, backupDir, mappings, nil)
}

// rollbackRestorePreserving is rollbackRestore that never prunes or
// removes a path the safety snapshot did not capture (preserve holds
// absolute target paths): mirroring an incomplete snapshot used to
// delete exactly the files it had failed to snapshot (audit6 High).
func rollbackRestorePreserving(safetyArchive, backupDir string, mappings []backupMapping, preserve []string) error {
	root, err := os.MkdirTemp(backupDir, "rollback-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(root) }()
	_ = hardenPrivatePath(root)
	if _, _, err := extractZipSafely(safetyArchive, root); err != nil {
		return err
	}
	preserveSet := make(map[string]struct{}, len(preserve))
	for _, path := range preserve {
		preserveSet[strings.ToLower(filepath.Clean(path))] = struct{}{}
	}
	for _, m := range mappings {
		from := filepath.Join(root, filepath.FromSlash(m.archiveRel))
		if _, err := os.Stat(from); os.IsNotExist(err) {
			if _, keep := preserveSet[strings.ToLower(filepath.Clean(m.sourcePath))]; keep {
				continue
			}
			if err := ValidateDeleteTargetPath(m.sourcePath); err != nil {
				return err
			}
			if err := os.RemoveAll(m.sourcePath); err != nil {
				return err
			}
		}
	}
	// An empty safety archive is a successful rollback to "nothing was
	// there": the removals above already did the work, and the mirror
	// pass reporting ErrBackupEmpty must not turn that into a failure.
	if _, err := restoreExtractedBackupPreserving(root, mappings, nil, nil, true, nil, preserveSet); err != nil &&
		!errors.Is(err, ErrBackupEmpty) {
		return err
	}
	return nil
}

func newDeflateBestWriter(w io.Writer) (io.WriteCloser, error) {
	return flate.NewWriter(w, flate.BestCompression)
}

// errBackupEntrySkipped marks a source that could not be read: the
// entry is left out of the archive entirely and reported partial,
// never written as a truncated entry under a valid-looking header.
var errBackupEntrySkipped = errors.New("backup entry skipped")

func addFileToZip(zw *zip.Writer, srcPath, archivePath string) (int64, error) {
	archivePath = filepath.ToSlash(filepath.Clean(archivePath))
	if strings.HasPrefix(archivePath, "/") || strings.HasPrefix(archivePath, "../") || archivePath == "." {
		return 0, fmt.Errorf("unsafe archive entry path: %s", archivePath)
	}
	if err := validateArchiveComponents(archivePath); err != nil {
		return 0, err
	}
	// Open and spool the source BEFORE any zip header exists
	// (audit6 High): CreateHeader used to run first, so an open/copy
	// failure left a partial entry in the archive while the caller
	// counted the file as merely "skipped" - a restore then applied
	// the truncated file as if it were the backup. The spool is a
	// temp file, not memory: config/userdata files can be large.
	in, err := os.Open(srcPath)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", errBackupEntrySkipped, err)
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return 0, fmt.Errorf("%w: %s is not a regular file", errBackupEntrySkipped, srcPath)
	}
	spool, err := os.CreateTemp("", "xss-backup-entry-*")
	if err != nil {
		return 0, err
	}
	spoolPath := spool.Name()
	defer os.Remove(spoolPath)
	if err := hardenPrivatePath(spoolPath); err != nil {
		_ = spool.Close()
		return 0, err
	}
	n, err := io.Copy(spool, in)
	if err != nil {
		_ = spool.Close()
		return 0, fmt.Errorf("%w: %v", errBackupEntrySkipped, err)
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		_ = spool.Close()
		return 0, err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		_ = spool.Close()
		return 0, err
	}
	hdr.Name = archivePath
	hdr.Method = zip.Deflate
	hdr.UncompressedSize64 = uint64(n)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		_ = spool.Close()
		return 0, err
	}
	written, err := io.Copy(w, spool)
	_ = spool.Close()
	if err != nil || written != n {
		// The header is already in the archive; a failure here can
		// only be answered by discarding the whole archive, which
		// the caller does for any non-skip error.
		if err == nil {
			err = io.ErrShortWrite
		}
		return 0, err
	}
	return n, nil
}

func latestBackupZip(backupDir, safePlatform string) (string, error) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return "", err
	}
	prefix := "Backup_" + safePlatform + "_"
	type candidate struct {
		path string
		when time.Time
		name string
	}
	var candidates []candidate
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".zip") || !strings.HasPrefix(name, prefix) {
			continue
		}
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{
			filepath.Join(backupDir, name), backupArchiveTime(name, fi.ModTime()), name,
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].when.Equal(candidates[j].when) {
			return candidates[i].when.After(candidates[j].when)
		}
		return candidates[i].name > candidates[j].name
	})
	// Newest first, but a corrupt archive is not a restore candidate:
	// it used to shadow the last good backup, and the restore then
	// failed (or worse, half-applied) instead of using the older
	// intact archive (audit6 Medium). Verification reads each entry
	// so a bad CRC is caught here, not mid-restore.
	for _, c := range candidates {
		if zipArchiveUsable(c.path) {
			return c.path, nil
		}
	}
	return "", errors.New("no backup archive found")
}

// zipArchiveUsable reports whether the archive holds at least one
// regular file entry and every entry passes the same shape checks
// extraction applies (safe names, no duplicates, size limits) with a
// readable, CRC-valid body.
func zipArchiveUsable(zipPath string) bool {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return false
	}
	defer zr.Close()
	if len(zr.File) > maxZipEntries {
		return false
	}
	seen := make(map[string]struct{}, len(zr.File))
	files := 0
	var total uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.FileInfo().Mode().IsRegular() || f.UncompressedSize64 > maxZipFileBytes {
			return false
		}
		total += f.UncompressedSize64
		if total > maxZipTotalBytes {
			return false
		}
		if err := validateArchiveComponents(f.Name); err != nil {
			return false
		}
		key := strings.ToLower(filepath.Clean(filepath.FromSlash(f.Name)))
		if _, dup := seen[key]; dup {
			return false
		}
		seen[key] = struct{}{}
		rc, err := f.Open()
		if err != nil {
			return false
		}
		_, copyErr := io.Copy(io.Discard, io.LimitReader(rc, maxZipFileBytes+1))
		_ = rc.Close()
		if copyErr != nil {
			return false
		}
		files++
	}
	return files > 0
}

func zipHasFiles(zipPath string) bool { return zipArchiveUsable(zipPath) }

// copyRestoreFileAtomic streams one extracted file onto its target
// via a temp file in the target folder (the extracted file can be
// far too large to ReadFile whole).
func copyRestoreFileAtomic(from, target string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if st, err := in.Stat(); err != nil {
		return err
	} else if !st.Mode().IsRegular() {
		return fmt.Errorf("restore source is not a regular file: %s", from)
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "restore-")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmpPath) }
	if err := hardenPrivatePath(tmpPath); err != nil {
		cleanup()
		return err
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
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// Extraction limits: a backup archive is config/userdata, so anything
// beyond these is a zip bomb or a wrong file, not a restore candidate.
const (
	maxZipEntries    = 100_000
	maxZipFileBytes  = 2 << 30 // 2 GiB per entry
	maxZipTotalBytes = 4 << 30 // 4 GiB total uncompressed
	maxZipRatio      = 200     // uncompressed:compressed, for large entries
)

func extractZipSafely(zipPath, destDir string) (int, int64, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, 0, err
	}
	defer zr.Close()
	if len(zr.File) > maxZipEntries {
		return 0, 0, fmt.Errorf("archive has too many entries (%d > %d)", len(zr.File), maxZipEntries)
	}

	files := 0
	var bytesWritten int64
	seen := make(map[string]struct{}, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !f.FileInfo().Mode().IsRegular() {
			return 0, 0, fmt.Errorf("archive entry is not a regular file: %s", f.Name)
		}
		if f.UncompressedSize64 > maxZipFileBytes {
			return 0, 0, fmt.Errorf("archive entry too large: %s (%d bytes)", f.Name, f.UncompressedSize64)
		}
		if f.UncompressedSize64 > 10<<20 && f.CompressedSize64 > 0 &&
			f.UncompressedSize64/f.CompressedSize64 > maxZipRatio {
			return 0, 0, fmt.Errorf("archive entry compression ratio too high (possible zip bomb): %s", f.Name)
		}
		// Duplicate entries (case-insensitive, like the Windows target)
		// would let a later entry silently replace an earlier one.
		key := strings.ToLower(filepath.Clean(filepath.FromSlash(f.Name)))
		key = strings.TrimRight(key, ". ")
		if _, dup := seen[key]; dup {
			return 0, 0, fmt.Errorf("archive contains duplicate entry: %s", f.Name)
		}
		seen[key] = struct{}{}
		outPath, err := safeJoinZipPath(destDir, f.Name)
		if err != nil {
			return 0, 0, err
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
			return 0, 0, err
		}
		_ = hardenPrivatePath(filepath.Dir(outPath))
		rc, err := f.Open()
		if err != nil {
			return 0, 0, err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			_ = rc.Close()
			return 0, 0, err
		}
		// LimitReader as well as the header checks: headers can lie.
		remaining := int64(maxZipTotalBytes) - bytesWritten
		n, err := io.Copy(out, io.LimitReader(rc, remaining+1))
		_ = out.Close()
		_ = rc.Close()
		if err != nil {
			return 0, 0, err
		}
		if n > remaining {
			return 0, 0, fmt.Errorf("archive uncompressed size exceeds %d bytes", int64(maxZipTotalBytes))
		}
		files++
		bytesWritten += n
	}
	return files, bytesWritten, nil
}

// validateArchiveComponents rejects path components Windows would
// silently rewrite: trailing dots/spaces are stripped by Win32, so
// "config.vdf." and "config.vdf" are the same file there while looking
// distinct to the duplicate-entry check, and "foo./../bar" traverses
// differently than it reads. Reserved device names (CON, NUL, COM1...)
// likewise do not name regular files on Windows.
func validateArchiveComponents(slashPath string) error {
	if strings.Contains(slashPath, `\`) {
		// Zip entries use forward slashes; a backslash is a separator
		// only on Windows, where it would bypass the checks below.
		return fmt.Errorf("archive entry %q contains a backslash", slashPath)
	}
	for _, comp := range strings.Split(slashPath, "/") {
		if comp == "" || comp == "." || comp == ".." {
			return fmt.Errorf("unsafe archive entry component %q in %q", comp, slashPath)
		}
		if strings.HasSuffix(comp, ".") || strings.HasSuffix(comp, " ") {
			return fmt.Errorf("archive entry component %q ends with a dot or space, which Windows strips", comp)
		}
		if strings.Contains(comp, ":") {
			return fmt.Errorf("archive entry component %q contains a colon (alternate data stream)", comp)
		}
		stem := comp
		if dot := strings.Index(comp, "."); dot >= 0 {
			stem = comp[:dot]
		}
		switch strings.ToUpper(stem) {
		case "CON", "PRN", "AUX", "NUL",
			"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
			"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
			return fmt.Errorf("archive entry component %q is a reserved Windows device name", comp)
		}
	}
	return nil
}

func safeJoinZipPath(baseDir, archiveName string) (string, error) {
	// No TrimSpace: a trailing space is exactly the Windows aliasing
	// validateArchiveComponents exists to reject.
	raw := archiveName
	if err := validateArchiveComponents(raw); err != nil {
		return "", err
	}
	archiveName = filepath.FromSlash(raw)
	if archiveName == "" {
		return "", errors.New("empty archive entry")
	}
	clean := filepath.Clean(archiveName)
	if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.Contains(clean, ":") {
		return "", fmt.Errorf("unsafe archive entry: %s", archiveName)
	}
	target := filepath.Join(baseDir, clean)
	baseClean := filepath.Clean(baseDir) + string(filepath.Separator)
	targetClean := filepath.Clean(target)
	if targetClean != filepath.Clean(baseDir) && !strings.HasPrefix(targetClean, baseClean) {
		return "", fmt.Errorf("unsafe archive entry path: %s", archiveName)
	}
	return targetClean, nil
}

// restoreExtractedBackup applies an extracted archive to the mapping
// targets. Directory mappings mirror within the backup's file types: a
// target file of a backed-up type that the archive does not hold is stale
// (an account the backup predates) and is removed, while files outside the
// backup's scope are left alone. everything mirrors every file, which is
// what rollback from the safety archive needs. A mapping absent from the
// archive is skipped, never pruned.
func restoreExtractedBackup(restoreRoot string, mappings []backupMapping, include, ignore []string, everything bool, guard func() error) error {
	_, err := restoreExtractedBackupReport(restoreRoot, mappings, include, ignore, everything, guard)
	return err
}

// restoreExtractedBackupReport additionally returns paths skipped
// because they are symlinks/junctions or could not be removed: those
// are left untouched and the restore is partial, not failed outright.
func restoreExtractedBackupReport(restoreRoot string, mappings []backupMapping, include, ignore []string, everything bool, guard func() error) ([]string, error) {
	return restoreExtractedBackupPreserving(restoreRoot, mappings, include, ignore, everything, guard, nil)
}

// restoreExtractedBackupPreserving additionally never prunes a target
// path in preserve (lower-cased absolute paths the safety snapshot
// missed, so rollback must leave them exactly as they are).
func restoreExtractedBackupPreserving(restoreRoot string, mappings []backupMapping, include, ignore []string, everything bool, guard func() error, preserve map[string]struct{}) ([]string, error) {
	includeSet := normalizeExtensionSet(include)
	ignoreSet := normalizeExtensionSet(ignore)
	applied := 0
	var skipped []string
	for _, m := range mappings {
		// Steam starting mid-restore would rewrite files under the
		// overwrite and on exit; stop before the next mapping so the
		// caller can roll back.
		if guard != nil {
			if err := guard(); err != nil {
				return skipped, err
			}
		}
		from := filepath.Join(restoreRoot, filepath.FromSlash(m.archiveRel))
		st, err := os.Stat(from)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return skipped, err
		}
		if err := ValidateDeleteTargetPath(m.sourcePath); err != nil {
			return skipped, err
		}
		if !st.IsDir() {
			if lst, lerr := os.Lstat(m.sourcePath); lerr == nil && lst.Mode()&os.ModeSymlink != 0 {
				skipped = append(skipped, m.sourcePath)
				continue
			}
			if err := os.MkdirAll(filepath.Dir(m.sourcePath), 0o700); err != nil {
				return skipped, err
			}
			if err := copyRestoreFileAtomic(from, m.sourcePath); err != nil {
				return skipped, err
			}
			applied++
			if guard != nil {
				if err := guard(); err != nil {
					return skipped, err
				}
			}
			continue
		}
		extracted := map[string]struct{}{}
		err = filepath.WalkDir(from, func(path string, de os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if de.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(from, path)
			if err != nil {
				return err
			}
			// Case-insensitive: on Windows CONFIG.VDF and config.vdf
			// are the same file, so a case-sensitive set marked the
			// just-restored file stale and the prune deleted it.
			extracted[strings.ToLower(filepath.Clean(rel))] = struct{}{}
			return nil
		})
		if err != nil {
			return skipped, err
		}
		copySkipped, err := fsutil.CopyDirReport(from, m.sourcePath)
		skipped = append(skipped, copySkipped...)
		if err != nil {
			return skipped, err
		}
		if n := len(extracted) - len(copySkipped); n > 0 {
			applied += n
		}
		// Re-check before the destructive prune, and again after the
		// mapping (below): checking only before each mapping left the
		// last mapping - often the largest - unguarded while it copied
		// and deleted, so Steam starting then was never noticed.
		if guard != nil {
			if err := guard(); err != nil {
				return skipped, err
			}
		}
		if _, err := os.Stat(m.sourcePath); err != nil {
			continue
		}
		var stale []string
		err = filepath.WalkDir(m.sourcePath, func(path string, de os.DirEntry, walkErr error) error {
			if walkErr != nil {
				skipped = append(skipped, path)
				return nil
			}
			if de.IsDir() {
				return nil
			}
			if de.Type()&os.ModeSymlink != 0 {
				// A junction/symlink in the target is never pruned or
				// followed; it stays, and the restore is partial.
				skipped = append(skipped, path)
				return nil
			}
			rel, err := filepath.Rel(m.sourcePath, path)
			if err != nil {
				return err
			}
			if _, ok := extracted[strings.ToLower(filepath.Clean(rel))]; ok {
				return nil
			}
			if _, keep := preserve[strings.ToLower(filepath.Clean(path))]; keep {
				return nil
			}
			if shouldIncludeBackupFile(path, includeSet, ignoreSet, everything) {
				stale = append(stale, path)
			}
			return nil
		})
		if err != nil {
			return skipped, err
		}
		for _, path := range stale {
			if err := os.Remove(path); err != nil {
				skipped = append(skipped, path)
			}
		}
		if guard != nil {
			if err := guard(); err != nil {
				return skipped, err
			}
		}
	}
	if applied == 0 {
		return skipped, ErrBackupEmpty
	}
	return skipped, nil
}

func platformBackupDir(platformKey string) (string, error) {
	ud, err := EffectiveUserDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(ud, "Backups", safeBackupPlatformName(platformKey)), nil
}

func safeBackupPlatformName(platformKey string) string {
	return sanitizePlatformSettingsFilePrefix(platformKey)
}

// loadDescriptorUnlocked reads the Steam descriptor from the catalog.
// Callers must hold p.mu (the name is the reminder).
func (p *PlatformService) loadDescriptorUnlocked(platformKey string) (Descriptor, error) {
	platformKey = strings.TrimSpace(platformKey)
	if err := RequireSteamPlatform(platformKey); err != nil {
		return Descriptor{}, err
	}
	platformKey = SteamPlatformName
	exeDir, err := ResolveExeDir()
	if err != nil {
		return Descriptor{}, err
	}
	raw, err := LoadPlatformsJSON(exeDir)
	if err != nil {
		return Descriptor{}, err
	}
	return ParseDescriptor(raw, platformKey)
}

// ValidateDeleteTargetPath refuses a delete/overwrite target that is empty,
// "." or a volume root.
func ValidateDeleteTargetPath(path string) error {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == "." || isVolumeRoot(path) {
		return errors.New("unsafe delete target resolves to root")
	}
	return nil
}

// hasPlaceholderToken reports whether path still contains an unresolved
// %PLACEHOLDER% token.
func hasPlaceholderToken(path string) bool {
	start := strings.Index(path, "%")
	if start < 0 {
		return false
	}
	return strings.Contains(path[start+1:], "%")
}

func isVolumeRoot(path string) bool {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return path == string(filepath.Separator)
	}
	rest := strings.TrimPrefix(path, vol)
	return rest == "" || rest == string(filepath.Separator)
}
