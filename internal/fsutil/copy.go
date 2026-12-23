package fsutil

import (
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
	return filepath.WalkDir(src, func(path string, de os.DirEntry, err error) error {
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
			// the whole subtree outside dst.
			if st, err := os.Lstat(t); err == nil && st.Mode()&os.ModeSymlink != 0 {
				return &os.PathError{Op: "copydir", Path: t, Err: os.ErrInvalid}
			}
			if err := os.MkdirAll(t, 0o700); err != nil {
				return err
			}
			_ = HardenPrivatePath(t)
			return nil
		}
		if de.Type()&os.ModeSymlink != 0 {
			return &os.PathError{Op: "copydir", Path: path, Err: os.ErrInvalid}
		}
		if err := os.MkdirAll(filepath.Dir(t), 0o700); err != nil {
			return err
		}
		_ = HardenPrivatePath(filepath.Dir(t))
		err = copyFileOne(path, t)
		if err != nil {
			return err
		}
		return nil
	})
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
	_ = HardenPrivatePath(tmpPath)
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
