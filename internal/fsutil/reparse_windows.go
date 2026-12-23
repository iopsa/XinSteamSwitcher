//go:build windows

package fsutil

import "golang.org/x/sys/windows"

// IsLinkOrReparse reports whether path is a symlink, junction or
// other reparse point, via the file attribute directly rather than
// relying on how os.FileMode maps reparse tags.
func IsLinkOrReparse(path string) (bool, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attributes, err := windows.GetFileAttributes(name)
	if err != nil {
		return false, err
	}
	return attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}
