//go:build windows

package winutil

import (
	"strings"

	"golang.org/x/sys/windows"
)

// knownDesktopDir asks Windows where the Desktop actually is. Guessing
// %UserProfile%\Desktop (or the OneDrive variant) misses arbitrary Known
// Folder redirection - a Desktop on D:, a roaming profile, a corporate
// redirect - and writes the shortcut somewhere no shell surface shows.
func knownDesktopDir() (string, bool) {
	path, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil || strings.TrimSpace(path) == "" {
		return "", false
	}
	return path, true
}
