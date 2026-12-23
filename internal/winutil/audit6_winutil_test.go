package winutil

import "testing"

// Medium: a stale registration pointing at a deleted program with
// some other name is not ours to delete under the legacy names.
func TestCommandOwnedByExeNamesStaleOtherProgram(t *testing.T) {
	if commandOwnedByExeNames(`"C:\gone\OtherApp.exe" -tray`, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe") {
		t.Fatal("stale other-program registration claimed as ours")
	}
	if !commandOwnedByExeNames(`"C:\gone\XinSteamSwitcher.exe" -tray`, "XinSteamSwitcher.exe") {
		t.Fatal("our stale registration not recognised")
	}
}
