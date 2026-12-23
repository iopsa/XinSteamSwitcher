//go:build windows

package platform

import "golang.org/x/sys/windows"

// longPathName expands 8.3 short components (C:\Users\LONGUS~1\...) to
// their long form so a short-name alias compares equal to the folder it
// names. Best effort: a path that cannot be expanded is returned as-is.
func longPathName(p string) string {
	ptr, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, 512)
	n, err := windows.GetLongPathName(ptr, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return p
	}
	if int(n) > len(buf) {
		buf = make([]uint16, n)
		n, err = windows.GetLongPathName(ptr, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || int(n) > len(buf) {
			return p
		}
	}
	return windows.UTF16ToString(buf[:n])
}
