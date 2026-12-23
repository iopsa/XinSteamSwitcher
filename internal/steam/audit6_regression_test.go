package steam

import (
	"XinSteamSwitcher/internal/paths"
	"os"
	"path/filepath"
	"testing"
	"time"

	"XinSteamSwitcher/internal/swapgate"
)

// Audit 6 Medium: CloseSteam held only s.mu, which tray/CLI swaps do
// not take, so it could kill Steam halfway through a swap's
// close/write/relaunch. It takes the swap gate now and waits the
// swap out.
func TestCloseSteamWaitsForSwapGate(t *testing.T) {
	paths.ResetForTest(t.TempDir())
	release, err := swapgate.Begin()
	if err != nil {
		t.Fatal(err)
	}
	service := &SteamService{}
	done := make(chan error, 1)
	go func() { done <- service.CloseSteam() }()
	select {
	case err := <-done:
		release()
		t.Fatalf("CloseSteam returned while a swap held the gate: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	release()
	select {
	case <-done:
		// Error or not depends on the test machine's Steam/settings;
		// what matters is it only proceeded after the gate freed.
	case <-time.After(10 * time.Second):
		t.Fatal("CloseSteam never finished after the gate freed")
	}
}

// Audit 6 Low: a cancelled/superseded launch watch kept polling
// process state for the full watch even though its relaunch was
// already refused. It stops at the first poll after supersession.
func TestLaunchWatchStopsPollingWhenSuperseded(t *testing.T) {
	polls := 0
	relaunched, err := relaunchIfSteamVanishes(
		func() bool { polls++; return false },
		func() bool { return polls < 1 },
		func() error { t.Fatal("superseded watch relaunched"); return nil },
		func(time.Duration) {}, 15*time.Second, 500*time.Millisecond)
	if err != nil || relaunched {
		t.Fatalf("relaunched=%t err=%v, want no relaunch", relaunched, err)
	}
	if polls > 1 {
		t.Fatalf("watch polled %d times after supersession", polls)
	}
}

// Audit 6 Low: the shortcut memo keyed only on path+direction, so a
// shortcuts.vdf changed underneath the process (Steam removing the
// entry, the file recreated) was skipped forever. The memo carries a
// file fingerprint now.
func TestShortcutMemoNoticesChangedFile(t *testing.T) {
	forgetSyncedSelfShortcuts()
	t.Cleanup(forgetSyncedSelfShortcuts)
	path := filepath.Join(t.TempDir(), "shortcuts.vdf")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	selfShortcutSynced.Store(path, shortcutMemoFor(path, true))
	if !skipSyncedFor(true)(path) {
		t.Fatal("unchanged synced file should be skipped")
	}
	if err := os.WriteFile(path, []byte("changed underneath"), 0o644); err != nil {
		t.Fatal(err)
	}
	if skipSyncedFor(true)(path) {
		t.Fatal("changed file still skipped by the memo")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if skipSyncedFor(true)(path) {
		t.Fatal("deleted file still skipped by the memo")
	}
}
