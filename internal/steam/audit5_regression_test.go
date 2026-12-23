package steam

import (
	"testing"
	"time"
)

// Audit 5 Low: stable polls were cumulative across disappearances, so a
// Steam flickering out and back read as established and the watch gave
// up. Presence must be continuous.
func TestLaunchWatchStablePollsAreContinuous(t *testing.T) {
	// Seven running, one gone, seven more running, then gone for good.
	// Cumulative counting reached the stable threshold during the second
	// run and never relaunched; continuous counting must relaunch.
	states := []bool{
		true, true, true, true, true, true, true,
		false,
		true, true, true, true, true, true, true,
		false, false,
	}
	i := 0
	calls := 0
	relaunched, err := relaunchIfSteamVanishes(func() bool {
		if i >= len(states) {
			return true
		}
		state := states[i]
		i++
		return state
	}, func() bool { return true }, func() error { calls++; return nil }, func(time.Duration) {}, 30*time.Second, time.Second)
	if err != nil || !relaunched || calls != 1 {
		t.Fatalf("relaunched=%t calls=%d err=%v, want one relaunch", relaunched, calls, err)
	}
}

// Audit 5 Low: the shortcut memo did not record which direction a file
// was synced in, so a file synced one way was skipped by a pass applying
// the other.
func TestShortcutMemoRecordsDirection(t *testing.T) {
	forgetSyncedSelfShortcuts()
	t.Cleanup(forgetSyncedSelfShortcuts)
	path := "userdata/1/config/shortcuts.vdf"
	selfShortcutSynced.Store(path, shortcutMemoFor(path, true))
	if !skipSyncedFor(true)(path) {
		t.Fatal("file synced enabled should be skipped by an enabling pass")
	}
	if skipSyncedFor(false)(path) {
		t.Fatal("file synced enabled must not be skipped by a disabling pass")
	}
	selfShortcutSynced.Store(path, shortcutMemoFor(path, false))
	if skipSyncedFor(true)(path) {
		t.Fatal("file synced disabled must not be skipped by an enabling pass")
	}
	if !skipSyncedFor(false)(path) {
		t.Fatal("file synced disabled should be skipped by a disabling pass")
	}
}
