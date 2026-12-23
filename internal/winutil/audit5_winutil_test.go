package winutil

import "testing"

// Scheduled-task name carries the SID, not the username.
func TestStartupTrayTaskNameUsesSID(t *testing.T) {
	got := startupTrayTaskName("S-1-5-21-100-200-300-1001")
	want := `\XinSteamSwitcher\Start Tray - S-1-5-21-100-200-300-1001`
	if got != want {
		t.Fatalf("task name = %q, want %q", got, want)
	}
	if got := startupTrayTaskName(""); got != `\XinSteamSwitcher\Start Tray` {
		t.Fatalf("empty SID task name = %q", got)
	}
}
