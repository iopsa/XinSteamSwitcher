package winutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommandOwnership(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "XinSteamSwitcher.exe")
	other := filepath.Join(dir, "portable", "XinSteamSwitcher.exe")
	for _, p := range []string{self, other} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !commandOwnedByExe(`"`+self+`" "%1"`, self) {
		t.Fatal("own registration not recognised")
	}
	if commandOwnedByExe(`"`+other+`" -tray`, self) {
		t.Fatal("other copy's registration claimed as ours")
	}
	missing := filepath.Join(dir, "gone", "XinSteamSwitcher.exe")
	if !commandOwnedByExe(`"`+missing+`" -tray`, self) {
		t.Fatal("stale registration should be removable")
	}
	if !commandOwnedByExeNames(`"C:\old\TcNo-Acc-Switcher.exe" -tray`, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe") {
		t.Fatal("legacy registration not recognised")
	}
	otherApp := filepath.Join(dir, "OtherApp.exe")
	if err := os.WriteFile(otherApp, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if commandOwnedByExeNames(`"`+otherApp+`"`, "TcNo-Acc-Switcher.exe") {
		t.Fatal("another program's registration claimed as legacy ours")
	}
}
