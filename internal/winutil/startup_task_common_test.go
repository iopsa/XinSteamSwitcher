package winutil

import (
	"path/filepath"
	"testing"
)

func TestTaskFilePathFor(t *testing.T) {
	got := taskFilePathFor(`C:\Windows`, `\XinSteamSwitcher\Start Tray - user`)
	want := filepath.Join(`C:\Windows`, "System32", "Tasks", "XinSteamSwitcher", "Start Tray - user")
	if got != want {
		t.Fatalf("taskFilePathFor = %q, want %q", got, want)
	}
	if taskFilePathFor("", `\XinSteamSwitcher\Start Tray`) != "" {
		t.Fatal("empty SystemRoot should yield empty path")
	}
	if taskFilePathFor(`C:\Windows`, "") != "" {
		t.Fatal("empty task name should yield empty path")
	}
}
