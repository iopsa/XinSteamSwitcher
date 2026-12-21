package logsanitize

import "XinSteamSwitcher/internal/actionlog"

// ActionLogForCrashDump preserves recent switch attempts separately from noisy
// background file operations. Both sections use the same account aliases.
// The result is only ever written into the local CrashDump.json.
func ActionLogForCrashDump() string {
	attempts, accounts := actionlog.SwitchSnapshot()
	text := actionlog.SnapshotPruned(actionlog.DefaultPruneFirst, actionlog.DefaultPruneLast)
	if attempts != "" {
		text = "Recent switch attempts (login acceptance is not verified):\n" + attempts + "\n\nSession file/registry actions:\n" + text
	}
	accounts = append(accounts, collectAccountIdentifiers()...)
	return redactWithAccounts(text, accounts)
}
