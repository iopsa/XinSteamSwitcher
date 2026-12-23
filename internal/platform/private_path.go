package platform

import "XinSteamSwitcher/internal/fsutil"

// hardenPrivatePath restricts a settings/marker file (or its folder) to the
// current user: chmod on Unix, a protected owner+SYSTEM DACL on Windows.
func hardenPrivatePath(path string) error {
	return fsutil.HardenPrivatePath(path)
}
