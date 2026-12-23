package winutil

import (
	"os"
	"path"
	"strings"
)

// Registration ownership: protocol/autostart registrations are per-user
// but shared by every copy of the app (installed + portable). Syncing a
// copy whose setting is off used to delete the registration another
// copy had made for itself. Deletion is therefore gated on the
// registered command actually pointing at this copy (or at a target
// that no longer exists, or - for legacy names - at a legacy exe).

// parseCommandExe extracts the executable from a registered command line
// ("C:\path\app.exe" "%1", or unquoted up to the first space).
func parseCommandExe(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	if cmd[0] == '"' {
		if end := strings.IndexByte(cmd[1:], '"'); end >= 0 {
			return cmd[1 : 1+end]
		}
		return cmd[1:]
	}
	if i := strings.IndexAny(cmd, " \t"); i >= 0 {
		return cmd[:i]
	}
	return cmd
}

func normalizeExePath(p string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), "/", `\`))
}

// commandOwnedByExe reports whether cmd points at exePath, or at a
// target that no longer exists (a stale registration nobody can use).
func commandOwnedByExe(cmd, exePath string) bool {
	target := parseCommandExe(cmd)
	if target == "" {
		return true // broken/empty registration: nothing to preserve
	}
	if normalizeExePath(target) == normalizeExePath(exePath) {
		return true
	}
	if _, err := os.Stat(target); err != nil && os.IsNotExist(err) {
		return true
	}
	return false
}

// commandOwnedByExeNames is the legacy variant: the registration is
// ours to remove when it points at one of the known exe names (any
// folder - the legacy install may live elsewhere) or at a missing
// target, but not when some other program claimed the name.
func commandOwnedByExeNames(cmd string, names ...string) bool {
	target := parseCommandExe(cmd)
	if target == "" {
		return true
	}
	base := path.Base(strings.ReplaceAll(target, `\`, "/"))
	for _, name := range names {
		if strings.EqualFold(base, name) {
			return true
		}
	}
	// A missing target with some other program's name is that
	// program's stale registration, not ours to clean up.
	return false
}
