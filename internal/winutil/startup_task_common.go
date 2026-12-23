package winutil

import (
	"errors"
	"path/filepath"
	"strings"
)

// taskFilePathFor maps a Task Scheduler name (\Folder\Task) to the file
// Task Scheduler stores it in under %SystemRoot%\System32\Tasks. Checking
// that file is a locale-independent existence test: schtasks' own
// "not found" message is translated with Windows, so matching its English
// text misreported a missing task as a failure on localized installs.
func taskFilePathFor(systemRoot, taskName string) string {
	rel := strings.Trim(strings.TrimSpace(taskName), `\`)
	if rel == "" || strings.TrimSpace(systemRoot) == "" {
		return ""
	}
	parts := strings.Split(rel, `\`)
	return filepath.Join(append([]string{systemRoot, "System32", "Tasks"}, parts...)...)
}

// startupTaskFolder is the Task Scheduler folder holding this app's logon tasks.
const startupTaskFolder = `\XinSteamSwitcher`

// startupTrayTaskName names the logon task by account SID, not username
// (audit5 Medium): usernames collide across domains, change on rename,
// and DOMAIN\user needed sanitising into a name another account could
// also produce. The SID is stable and unique per account.
func startupTrayTaskName(sid string) string {
	sid = sanitizeTaskNameComponent(sid)
	if sid == "" {
		return startupTaskFolder + `\Start Tray`
	}
	return startupTaskFolder + `\Start Tray - ` + sid
}

// sanitizeTaskNameComponent strips the characters Task Scheduler rejects in a
// task name; backslashes matter most, as they would split the name into folders.
func sanitizeTaskNameComponent(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '/', ':', '*', '?', '"', '<', '>', '|':
			b.WriteByte('_')
		default:
			if r < 0x20 {
				continue
			}
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// ErrAutostartCleanupIncomplete marks a registration that succeeded
// while an alias task could not be cleaned up. Callers must not
// treat it as "no task" and add a Run entry beside the task.
var ErrAutostartCleanupIncomplete = errors.New("autostart alias cleanup incomplete")
