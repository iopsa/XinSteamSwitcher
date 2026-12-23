//go:build !windows

package fsutil

import "os"

// HardenPrivatePath restricts path to its owner: 0o700 for a directory,
// 0o600 for a file. On Windows the same intent is a protected DACL, because
// chmod there only toggles the read-only bit.
func HardenPrivatePath(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.IsDir() {
		return os.Chmod(path, 0o700)
	}
	return os.Chmod(path, 0o600)
}
