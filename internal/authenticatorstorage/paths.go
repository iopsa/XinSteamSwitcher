package authenticatorstorage

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"XinSteamSwitcher/internal/steamguard/securefile"
)

const (
	started   = ".authenticator-migration-started"
	completed = ".authenticator-migration-complete"
)

var migrationMu sync.Mutex
var resolved = map[string]bool{}

func ValidatePath(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("authenticator storage path must be absolute")
	}
	for current := filepath.Clean(path); ; current = filepath.Dir(current) {
		linked, err := securefile.IsReparsePoint(current)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if linked {
			return errors.New("authenticator storage path contains a link")
		}
		if filepath.Dir(current) == current {
			return nil
		}
	}
}

var (
	markerComplete = []byte("complete\n")
	markerCopying  = []byte("copying\n")
)

func Directory(root, legacy, name string) (string, error) {
	if !(legacy == "SteamGuard" && name == "Authenticators" || legacy == "SteamBrowser" && name == "AccountBrowser") {
		return "", errors.New("unknown authenticator directory")
	}
	migrationMu.Lock()
	defer migrationMu.Unlock()
	source, target := filepath.Join(root, legacy), filepath.Join(root, name)
	witness := filepath.Join(root, ".authenticator-storage-"+name)
	if err := ValidatePath(witness); err != nil {
		return "", err
	}
	choice, choiceErr := os.ReadFile(witness)
	if choiceErr != nil && !os.IsNotExist(choiceErr) {
		return "", choiceErr
	}
	if choiceErr == nil && bytes.Equal(choice, markerComplete) {
		resolved[target] = true
	}
	if resolved[target] && !legacyVaultStranded(source, target) {
		if err := ValidatePath(target); err != nil {
			return "", err
		}
		return target, nil
	}
	// A witness or an earlier resolution in this process is not proof the
	// legacy data was carried over: both were also written when the target
	// merely existed (a registrations.json created before the legacy vault
	// was noticed), which stranded the old vault permanently. When the
	// legacy folder holds a vault and the target does not, fall through
	// and merge the missing files in below.
	for _, path := range []string{source, target} {
		if err := ValidatePath(path); err != nil {
			return "", err
		}
	}
	old, err := os.Stat(source)
	if os.IsNotExist(err) {
		resolved[target] = true
		return target, nil
	}
	if err != nil {
		return "", err
	}
	if !old.IsDir() {
		return "", errors.New("legacy authenticator path is not a directory")
	}
	done, err := prepareMigrationTarget(source, target, witness)
	if err != nil {
		return "", err
	}
	if done {
		resolved[target] = true
		return target, nil
	}
	// Decided before the started marker lands, and recorded in it: a
	// resumed copy must keep the mode it started with. Recomputing (or
	// defaulting to overwrite) on resume overwrote the live target's
	// newer non-vault files in merge mode, and copied a damaged legacy
	// vault across in skip mode.
	mode := mergeMode(source, target)
	if err := writeMarker(filepath.Join(target, started), markerForMode(mode)); err != nil {
		return "", err
	}
	// A completed marker from an earlier migration must not make this
	// copy look finished if it is interrupted. Removed after the new
	// started marker lands, so a crash between the two still recomputes
	// the same mode from the untouched target.
	if err := os.Remove(filepath.Join(target, completed)); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	manifest, err := copyTree(source, target, mode)
	if err != nil {
		return "", err
	}
	if err := verifyManifest(source, target, manifest); err != nil {
		return "", err
	}
	if err := writeMarker(filepath.Join(target, completed), markerComplete); err != nil {
		return "", err
	}
	if err := writeMarker(witness, markerComplete); err != nil {
		return "", err
	}
	// Best effort: a leftover started marker beside a completed one is
	// read as a finished migration, never as a resume.
	_ = os.Remove(filepath.Join(target, started))
	resolved[target] = true
	return target, nil
}

// prepareMigrationTarget readies target for a copy from the legacy folder,
// creating it when absent. done reports that an earlier run already finished,
// in which case the witness is updated to say so.
// usableVaultDir reports whether dir holds a vault whose active
// generation is actually there. An "active" pointer alone proves
// nothing: a partial copy or a deleted generation leaves one behind,
// and treating that as a vault stranded the real one in the legacy
// folder (or blocked creating a new one) permanently. The check mirrors
// the vault's own shape - a 36-byte UUID pointer, its generation folder,
// a non-empty header and keyring, and the records folder - because
// anything looser counted a header-only partial copy (or a pointer at
// some unrelated folder) as a vault and stranded the real one.
func usableVaultDir(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "active"))
	if err != nil || len(raw) != 36 {
		return false
	}
	id := string(raw)
	if !vaultGenerationID(id) {
		return false
	}
	generation := filepath.Join(dir, "generation-"+id)
	for _, name := range []string{"header.json", "keyring.bin"} {
		info, err := os.Stat(filepath.Join(generation, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	info, err := os.Stat(filepath.Join(generation, "records"))
	return err == nil && info.IsDir()
}

// vaultGenerationID matches the vault's UUID generation ids.
func vaultGenerationID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, r := range id {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
				return false
			}
		}
	}
	return true
}

func hasActivePointer(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "active"))
	return err == nil
}

// legacyVaultStranded reports a usable legacy vault whose target has no
// usable vault of its own - no target at all, a target with only
// non-vault files, or a target whose generation is missing/damaged.
func legacyVaultStranded(source, target string) bool {
	return usableVaultDir(source) && !usableVaultDir(target)
}

type copyMode int

const (
	// copyOverwrite replaces partial files: resuming an interrupted copy.
	copyOverwrite copyMode = iota
	// copyMergeVault keeps the target's non-vault files and overwrites
	// its vault artifacts with the stranded legacy vault's.
	copyMergeVault
	// copySkipVault copies everything except vault artifacts: the legacy
	// vault's generation is damaged, so carrying its pointer across
	// would block creating a fresh vault while recovering nothing. The
	// legacy folder itself is left untouched for manual recovery.
	copySkipVault
)

func mergeMode(source, target string) copyMode {
	// A started marker with no completed marker beside it is an
	// interrupted copy resuming: keep the mode it began with, which
	// the partial target can no longer be trusted to recompute (a
	// half-copied generation already looks usable, and a skip copy
	// leaves the damaged pointer looking copyable). A legacy marker
	// with no mode recorded falls through to recomputing, which at
	// least keeps skip mode; merge resumes from before the mode was
	// recorded cannot be told apart from a plain copy.
	if mode, ok := startedMode(target); ok {
		if ready, err := os.ReadFile(filepath.Join(target, completed)); err != nil || !bytes.Equal(ready, markerComplete) {
			return mode
		}
	}
	if legacyVaultStranded(source, target) {
		return copyMergeVault
	}
	if hasActivePointer(source) && !usableVaultDir(source) && !usableVaultDir(target) {
		return copySkipVault
	}
	return copyOverwrite
}

// markerForMode records the copy mode in the started marker.
func markerForMode(mode copyMode) []byte {
	switch mode {
	case copyMergeVault:
		return []byte("copying:merge\n")
	case copySkipVault:
		return []byte("copying:skip\n")
	default:
		return markerCopying
	}
}

// startedMode reads the mode an interrupted copy recorded, if any.
func startedMode(target string) (copyMode, bool) {
	raw, err := os.ReadFile(filepath.Join(target, started))
	if err != nil {
		return copyOverwrite, false
	}
	switch string(raw) {
	case "copying:merge\n":
		return copyMergeVault, true
	case "copying:skip\n":
		return copySkipVault, true
	}
	// A plain legacy marker recorded no mode; recomputing is the best
	// available answer for it, and for a plain overwrite copy it
	// recomputes to overwrite anyway.
	return copyOverwrite, false
}

func isVaultArtifact(rel string) bool {
	return rel == "active" || rel == "transaction.json" ||
		strings.HasPrefix(rel, "generation-")
}

func prepareMigrationTarget(source, target, witness string) (done bool, err error) {
	entries, err := os.ReadDir(target)
	if os.IsNotExist(err) {
		return false, securefile.CreateDirectoryNew(target)
	}
	if err != nil {
		return false, err
	}
	for _, name := range []string{started, completed} {
		if err := ValidatePath(filepath.Join(target, name)); err != nil {
			return false, err
		}
	}
	if ready, err := os.ReadFile(filepath.Join(target, completed)); err == nil && bytes.Equal(ready, markerComplete) && !legacyVaultStranded(source, target) {
		return true, writeMarker(witness, markerComplete)
	}
	marker, markErr := os.ReadFile(filepath.Join(target, started))
	if os.IsNotExist(markErr) && len(entries) > 0 && !legacyVaultStranded(source, target) {
		return true, writeMarker(witness, markerComplete)
	}
	if markErr != nil && !os.IsNotExist(markErr) {
		return false, markErr
	}
	if markErr == nil && !bytes.Equal(marker, markerCopying) &&
		!bytes.Equal(marker, markerForMode(copyMergeVault)) &&
		!bytes.Equal(marker, markerForMode(copySkipVault)) {
		return false, errors.New("invalid authenticator migration marker")
	}
	return false, nil
}

// copyTree copies source into target and returns each copied file's SHA-256 by
// relative path. Only regular files are allowed, at most 100,000 of them and
// 8 GiB in total.
func copyTree(source, target string, mode copyMode) (map[string][32]byte, error) {
	manifest := map[string][32]byte{}
	var total int64
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if rel == started || rel == completed {
			return nil
		}
		if err := ValidatePath(path); err != nil {
			return err
		}
		destination := filepath.Join(target, rel)
		if err := ValidatePath(destination); err != nil {
			return err
		}
		if mode == copySkipVault && isVaultArtifact(rel) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if rel == "." {
				return nil
			}
			if _, err := os.Stat(destination); os.IsNotExist(err) {
				return securefile.CreateDirectoryNew(destination)
			} else {
				return err
			}
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || len(manifest) >= 100000 || info.Size() < 0 || total+info.Size() > 8<<30 {
			return errors.New("authenticator migration exceeds supported file types or size")
		}
		if mode == copyMergeVault && !isVaultArtifact(rel) {
			if _, err := os.Stat(destination); err == nil {
				return nil
			}
		}
		total += info.Size()
		digest, err := copyFile(path, destination, info)
		if err != nil {
			return err
		}
		manifest[rel] = digest
		return nil
	})
	return manifest, err
}

// verifyManifest re-hashes both copies of every file, so an older app writing
// to the legacy folder mid-copy fails the migration instead of losing data.
func verifyManifest(source, target string, manifest map[string][32]byte) error {
	for rel, expected := range manifest {
		for _, path := range []string{filepath.Join(source, rel), filepath.Join(target, rel)} {
			if err := ValidatePath(path); err != nil {
				return err
			}
			actual, err := fileHash(path)
			if err != nil {
				return err
			}
			if actual != expected {
				return errors.New("authenticator data changed during migration; close the older application and retry")
			}
		}
	}
	return nil
}

func copyFile(source, target string, expected os.FileInfo) ([32]byte, error) {
	var zero [32]byte
	in, err := os.Open(source)
	if err != nil {
		return zero, err
	}
	defer in.Close()
	actual, err := in.Stat()
	if err != nil {
		return zero, err
	}
	if !os.SameFile(expected, actual) || !actual.Mode().IsRegular() {
		return zero, errors.New("migration source changed")
	}
	out, err := securefile.CreateNew(target)
	if os.IsExist(err) {
		out, err = os.OpenFile(target, os.O_WRONLY|os.O_TRUNC, 0o600)
	}
	if err != nil {
		return zero, err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, expected.Size()+1))
	syncErr, closeErr := out.Sync(), out.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return zero, err
	}
	if written != expected.Size() {
		return zero, errors.New("migration source changed size")
	}
	copy(zero[:], hash.Sum(nil))
	return zero, nil
}

func fileHash(path string) ([32]byte, error) {
	var result [32]byte
	info, err := os.Lstat(path)
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > 8<<30 {
		return result, errors.New("unsupported migration file")
	}
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return result, err
	}
	if !os.SameFile(info, actual) {
		return result, errors.New("migration file changed")
	}
	hash := sha256.New()
	if size, err := io.Copy(hash, io.LimitReader(f, info.Size()+1)); err != nil {
		return result, err
	} else if size != info.Size() {
		return result, errors.New("migration file changed size")
	}
	copy(result[:], hash.Sum(nil))
	return result, nil
}

func writeMarker(path string, data []byte) error {
	if err := ValidatePath(path); err != nil {
		return err
	}
	f, err := securefile.CreateNew(path)
	if os.IsExist(err) {
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600)
	}
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	return errors.Join(writeErr, f.Sync(), f.Close())
}

func Settings(root string) (string, error) {
	migrationMu.Lock()
	defer migrationMu.Unlock()
	target := filepath.Join(root, "Settings", "Authenticators.json")
	if err := ValidatePath(target); err != nil {
		return "", err
	}
	readyMarker := filepath.Join(root, "Settings", ".authenticator-settings-migration-complete")
	if err := ValidatePath(readyMarker); err != nil {
		return "", err
	}
	if ready, err := os.ReadFile(readyMarker); err == nil && bytes.Equal(ready, []byte("complete\n")) {
		return target, nil
	}
	if _, err := os.Stat(target); err == nil {
		for _, name := range []string{".authenticator-settings-migration-started", ".authenticator-settings-migration-complete"} {
			if err := ValidatePath(filepath.Join(root, "Settings", name)); err != nil {
				return "", err
			}
		}
		marker, markerErr := os.ReadFile(filepath.Join(root, "Settings", ".authenticator-settings-migration-started"))
		if os.IsNotExist(markerErr) {
			return target, nil
		}
		if markerErr != nil {
			return "", markerErr
		}
		if !bytes.Equal(marker, []byte("copying\n")) {
			return "", errors.New("invalid authenticator settings migration marker")
		}
		ready, readyErr := os.ReadFile(filepath.Join(root, "Settings", ".authenticator-settings-migration-complete"))
		if readyErr == nil && bytes.Equal(ready, []byte("complete\n")) {
			return target, nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	source := filepath.Join(root, "Settings", "SteamGuard.json")
	if err := ValidatePath(source); err != nil {
		return "", err
	}
	info, err := os.Stat(source)
	if os.IsNotExist(err) {
		return target, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 {
		return "", errors.New("invalid legacy authenticator settings")
	}
	if err := writeMarker(filepath.Join(root, "Settings", ".authenticator-settings-migration-started"), []byte("copying\n")); err != nil {
		return "", err
	}
	expected, err := copyFile(source, target, info)
	if err != nil {
		return "", err
	}
	actual, err := fileHash(target)
	if err != nil {
		return "", err
	}
	if actual != expected {
		return "", errors.New("authenticator settings migration verification failed")
	}
	current, err := fileHash(source)
	if err != nil {
		return "", err
	}
	if current != expected {
		return "", errors.New("legacy authenticator settings changed during migration")
	}
	if err := writeMarker(filepath.Join(root, "Settings", ".authenticator-settings-migration-complete"), []byte("complete\n")); err != nil {
		return "", err
	}
	return target, nil
}
