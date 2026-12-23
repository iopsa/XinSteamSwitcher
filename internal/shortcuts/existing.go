package shortcuts

import (
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/winutil"
)

// shortcutTargetsOurExe reports whether the .lnk targets one of our
// exe names. A shortcut to a deleted program with some other name
// is that program's stale shortcut, not ours to overwrite or delete
// (audit6 Medium: shortcut ownership).
func shortcutTargetsOurExe(path string) bool {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return false
	}
	target, _, _, err := winutil.ReadLnkShortcut(path)
	if err != nil || strings.TrimSpace(target) == "" {
		return false
	}
	base := filepath.Base(strings.ReplaceAll(target, "/", `\`))
	return strings.EqualFold(base, "XinSteamSwitcher.exe") ||
		strings.EqualFold(base, "TcNo-Acc-Switcher.exe")
}

// ShortcutResult reports where a shortcut ended up and whether it was already
// there, so the UI can say it already exists rather than claiming to have made
// one that was sitting on the desktop the whole time.
type ShortcutResult struct {
	Path           string `json:"path"`
	AlreadyExisted bool   `json:"alreadyExisted"`
}

// shortcutAlreadyMatches reports whether path already holds a shortcut that
// launches exactly this and, when requested, uses the generated icon. This lets
// recreating a shortcut repair an empty or outdated icon reference.
func shortcutAlreadyMatches(path, target, arguments, iconLocation string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	gotTarget, gotArgs, gotIcon, err := winutil.ReadLnkShortcut(path)
	if err != nil {
		return false
	}
	// ReadLnkShortcut returns the icon's path string without the header's index;
	// all generated switcher ICO references use index zero.
	if iconLocation != "" && !strings.EqualFold(strings.TrimSpace(gotIcon), strings.TrimSuffix(iconLocation, ",0")) {
		return false
	}
	// The target is a path, so case-insensitive; the arguments are ours and are
	// compared exactly, so a difference there rewrites rather than silently
	// reporting a shortcut that points somewhere else.
	return strings.EqualFold(strings.TrimSpace(gotTarget), strings.TrimSpace(target)) &&
		strings.TrimSpace(gotArgs) == strings.TrimSpace(arguments)
}
