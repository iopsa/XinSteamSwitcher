package steam

import (
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"time"

	"XinSteamSwitcher/internal/actionlog"
	"XinSteamSwitcher/internal/crashlog"
	"XinSteamSwitcher/internal/swapgate"
	"XinSteamSwitcher/internal/winutil"
)

// A Steam started right after the previous one shut down can find leftovers of
// that instance, hand its start to them and exit, leaving no Steam at all. A
// second launch then works, so the switch does it instead of the user.
const (
	steamLaunchWatch = 15 * time.Second
	steamLaunchPoll  = 500 * time.Millisecond
	// Polls in a row with no Steam process before it counts as gone. Steam's
	// own update restart starts the new process before the old one exits.
	steamGonePolls = 2
	// Polls of continuous Steam presence after which it counts as established:
	// disappearing after that is the user closing it, not the handoff exit
	// this watch exists for, and relaunching then undid a manual close.
	steamStablePolls = 8
)

// steamLaunchWatches lets anything that closes Steam on purpose stop a pending
// watch first, so a quick second switch is not undone by the first one's relaunch.
var steamLaunchWatches struct {
	mu  sync.Mutex
	gen uint64
}

// stopSteamLaunchWatch cancels any pending relaunch. Call it before closing Steam,
// and before anything that needs Steam to stay closed (Forget, clearing):
// a watch left running relaunched Steam into the middle of both.
func stopSteamLaunchWatch() { beginSteamLaunchWatch() }

func init() {
	// A quit cancels a pending relaunch too: Steam coming back up while
	// the app exits was the watch undoing the user's close.
	swapgate.OnQuit(stopSteamLaunchWatch)
}

// beginSteamLaunchWatch starts a new watch, replacing any earlier one.
func beginSteamLaunchWatch() uint64 {
	steamLaunchWatches.mu.Lock()
	defer steamLaunchWatches.mu.Unlock()
	steamLaunchWatches.gen++
	return steamLaunchWatches.gen
}

// startIfCurrent runs start only if no close or newer watch has replaced gen.
// The lock is held through the launch, so a close that begins meanwhile waits
// and then closes the Steam this started.
func startIfCurrent(gen uint64, start func() error) (bool, error) {
	steamLaunchWatches.mu.Lock()
	defer steamLaunchWatches.mu.Unlock()
	if steamLaunchWatches.gen != gen {
		return false, nil
	}
	return true, start()
}

// watchSteamLaunch relaunches Steam once if it disappears shortly after the
// switch started it. Only the Windows client has been seen doing this.
func watchSteamLaunch(exe string, args []string, opts winutil.StartOpts) {
	if runtime.GOOS != "windows" {
		return
	}
	gen := beginSteamLaunchWatch()
	go func() {
		defer crashlog.Capture()
		started := false
		relaunched, err := relaunchIfSteamVanishes(steamIsRunning, func() bool {
			steamLaunchWatches.mu.Lock()
			defer steamLaunchWatches.mu.Unlock()
			return steamLaunchWatches.gen == gen
		}, func() (err error) {
			// Through the swap gate, taken before the watch lock: a
			// relaunch is a launch, so it must not land inside a swap,
			// a Forget, a clearing, or after a quit began. Begin
			// first, because a swap holding the gate stops the watch
			// (taking the watch lock) - the reverse order deadlocks.
			release, gateErr := swapgate.Begin()
			if gateErr != nil {
				return nil
			}
			defer release()
			started, err = startIfCurrent(gen, func() error { return winutil.Start(exe, args, opts) })
			return err
		}, time.Sleep, steamLaunchWatch, steamLaunchPoll)
		if !relaunched || !started {
			return
		}
		actionlog.Record("steam:relaunch", exe, "steam exited right after the switch launched it", err)
		if err != nil {
			steamLog().Warn("relaunch steam after it exited on start", slog.Any("err", err))
			return
		}
		steamLog().Info("steam exited right after launch; started it again")
	}()
}

func relaunchIfSteamVanishes(running func() bool, current func() bool, relaunch func() error, sleep func(time.Duration), watch, poll time.Duration) (bool, error) {
	gone := 0
	stable := 0
	for waited := time.Duration(0); waited < watch; waited += poll {
		// A superseded or cancelled watch stops polling at once:
		// it used to keep enumerating processes for the full watch
		// (and, with Steam up, until the stable count) even though
		// its relaunch was already refused by the generation check,
		// stacking a poller per switch/close.
		if current != nil && !current() {
			return false, nil
		}
		sleep(poll)
		if running() {
			gone = 0
			stable++
			if stable >= steamStablePolls {
				return false, nil
			}
			continue
		}
		gone++
		// Presence must be continuous to count as established: stable
		// was cumulative across disappearances, so a Steam that kept
		// flickering out and back eventually read as stable and the
		// watch gave up on the handoff exit it exists for.
		stable = 0
		if gone >= steamGonePolls {
			return true, relaunch()
		}
	}
	return false, nil
}

// launchSteamVerified starts Steam and waits until its main process is
// actually up, relaunching once if the first start handed itself to a
// leftover instance and exited. Returning success on Start alone was a
// false success whenever no Steam ever appeared; the background watch
// could only log the failure after the switch had reported done.
func launchSteamVerified(exe string, args []string, opts winutil.StartOpts) error {
	return launchSteamVerifiedWith(steamIsRunning, func() error {
		return winutil.Start(exe, args, opts)
	}, time.Sleep)
}

const steamLaunchVerifyTimeout = 8 * time.Second

func launchSteamVerifiedWith(running func() bool, start func() error, sleep func(time.Duration)) error {
	for attempt := 0; attempt < 2; attempt++ {
		if err := start(); err != nil {
			return err
		}
		for waited := time.Duration(0); waited <= steamLaunchVerifyTimeout; waited += steamLaunchPoll {
			if running() {
				return nil
			}
			sleep(steamLaunchPoll)
		}
	}
	return fmt.Errorf("Steam did not start after switching")
}
