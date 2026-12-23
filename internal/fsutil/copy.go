package fsutil

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"XinSteamSwitcher/internal/actionlog"
)

// CopyDir recursively copies a directory tree. The copy is owner-only:
// directories and files are restricted (chmod on Unix, protected DACL
// on Windows) instead of inheriting the destination folder's ACL, which
// on a shared folder exposed restored Steam config/userdata to every
// local user. Its only caller is backup restore.
func CopyDir(src, dst string) error {
	_, err := CopyDirReport(src, dst)
	return err
}

// CopyDirReport is CopyDir that skips symlinks/junctions safely instead
// of failing the whole copy: a symlinked folder at the destination, a
// symlinked source entry, or a destination file that is a symlink is
// left exactly as it is (never followed, never written through) and
// reported in skipped so the caller can tell the user the result is
// partial (audit5 Medium).
func CopyDirReport(src, dst string) (skipped []string, err error) {
	err = filepath.WalkDir(src, func(path string, de os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		t := filepath.Join(dst, rel)
		if de.IsDir() {
			// A symlinked directory at the destination would redirect
			// the whole subtree outside dst: skip the subtree.
			if st, err := os.Lstat(t); err == nil && st.Mode()&os.ModeSymlink != 0 {
				skipped = append(skipped, t)
				return filepath.SkipDir
			}
			if st, err := os.Lstat(t); err == nil && !st.IsDir() {
				// A file/FIFO/device where a folder must land: never
				// write through or replace it silently.
				skipped = append(skipped, t)
				return filepath.SkipDir
			}
			if err := os.MkdirAll(t, 0o700); err != nil {
				return err
			}
			// A failed ACL hardening must not report success: the
			// restored tree would sit readable by every local user
			// while the caller claims a private restore (audit6).
			if err := HardenPrivatePath(t); err != nil {
				return fmt.Errorf("restrict permissions on %s: %w", t, err)
			}
			return nil
		}
		if de.Type()&os.ModeSymlink != 0 || !de.Type().IsRegular() {
			// FIFO/device/socket source: opening it can block forever
			// (a FIFO with no writer) or stream unbounded data.
			// Skip and report partial instead (audit6 Medium).
			skipped = append(skipped, path)
			return nil
		}
		// A destination symlink would be written through by the rename
		// only if it replaced the link itself; refuse to touch it.
		if st, err := os.Lstat(t); err == nil && !st.Mode().IsRegular() {
			skipped = append(skipped, t)
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(t), 0o700); err != nil {
			return err
		}
		if err := HardenPrivatePath(filepath.Dir(t)); err != nil {
			return fmt.Errorf("restrict permissions on %s: %w", filepath.Dir(t), err)
		}
		err = copyFileOne(path, t)
		if err != nil {
			return err
		}
		return nil
	})
	return skipped, err
}

func copyFileOne(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		actionlog.Record("file:copy", src, dst, err)
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "copytmp-")
	if err != nil {
		actionlog.Record("file:copy", src, dst, err)
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if err := HardenPrivatePath(tmpPath); err != nil {
		cleanup()
		actionlog.Record("file:copy", src, dst, err)
		return fmt.Errorf("restrict permissions on %s: %w", tmpPath, err)
	}
	_, err = io.Copy(tmp, in)
	if err != nil {
		cleanup()
		actionlog.Record("file:copy", src, dst, err)
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		actionlog.Record("file:copy", src, dst, err)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		actionlog.Record("file:copy", src, dst, err)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		actionlog.Record("file:copy", src, dst, err)
		return err
	}
	actionlog.Record("file:copy", src, dst, nil)
	return nil
}
