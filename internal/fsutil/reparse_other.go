//go:build !windows

package fsutil

import "os"

// IsLinkOrReparse reports whether path is a symlink.
func IsLinkOrReparse(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}
