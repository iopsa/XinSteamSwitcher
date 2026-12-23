package winutil

import (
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
