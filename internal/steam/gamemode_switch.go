package steam

import (
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/security"
)

// Switching an account closes Steam, and in Game Mode the switcher is inside
// Steam's process tree, so closing Steam kills the switcher before it can write
// the account it was asked to switch to.
//
// So in Game Mode the swap is handed to a process the user's systemd manager
// starts. That one is outside Steam's reach and lives long enough to finish.
const (
	// switchHelperEnv marks the helper, so it performs the swap rather than
	// handing it off again.
	switchHelperEnv = "XSS_SWITCH_HELPER"

	// gameModeSwitchFlag is the argv token that tells the helper it is the
	// helper. It has to match the flag internal/cli parses.
	gameModeSwitchFlag = "--gamescope-switch"

	// handoffLinger is how long the caller waits to be taken down with Steam
	// after handing over. It only has to outlast the helper closing Steam.
	handoffLinger = 30 * time.Second
)

// ErrGameModeSwitchLocked reports that Game Mode cannot switch while an app
// password is set, because the helper starts as a new process with the vault
// closed and nothing may open it on the user's behalf.
var ErrGameModeSwitchLocked = errors.New("switching from Game Mode is not available while an app password is set")

// MarkSwitchHelper records that this process was started to perform a swap.
// Called from main before anything reads it.
func MarkSwitchHelper() { _ = os.Setenv(switchHelperEnv, "1") }

func runningAsSwitchHelper() bool { return strings.TrimSpace(os.Getenv(switchHelperEnv)) != "" }

func shouldHandOffSwitch(inGamescope, isHelper bool) bool { return inGamescope && !isHelper }

// switchHelperArgs is the helper's argv. It speaks the CLI grammar the headless
// swap already understands, so the helper runs the same code a scripted switch
// does.
func switchHelperArgs(steamID64 string, personaState int, extraLaunchArgs ...[]string) []string {
	id := strings.TrimSpace(steamID64)
	var args []string
	if id == "" {
		args = []string{"logout:Steam"}
	} else if personaState == -1 {
		// -1 means "use the setting", which the helper re-reads. Any
		// other negative is an explicit skip and must be carried, or
		// the helper applies the override the caller skipped.
		args = []string{"+s:" + id}
	} else {
		args = []string{"+s:" + id + ":" + strconv.Itoa(personaState)}
	}
	// Passthrough launch args travel too: dropping them reported a
	// switch that silently ignored what the caller asked Steam to get.
	for _, extra := range extraLaunchArgs {
		args = append(args, extra...)
	}
	return append(args, gameModeSwitchFlag)
}

// handOffSwitch starts the helper and then waits to be killed along with Steam.
//
// It deliberately does not exit by itself. On a session whose shell is not Steam
// the client's exit takes nothing else down, and quitting here would close the
// app for no reason; waiting means the window stays up until whatever is going
// to happen has happened.
func handOffSwitch(root, steamID64 string, personaState int, extraLaunchArgs []string) error {
	// Refuse here rather than handing over and having the switch fail somewhere
	// the user cannot see it. A status read failure is a refusal too: it
	// cannot prove no app password is set.
	status, err := security.GetStatus()
	if err != nil {
		return err
	}
	if status.AppPasswordSet {
		return ErrGameModeSwitchLocked
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := switchHelperArgs(steamID64, personaState, extraLaunchArgs)
	slog.Info("game mode: handing the switch to a helper outside Steam's process tree", "args", args)
	wasRunning := steamIsRunning()
	if err := startSwitchHelper(exe, args); err != nil {
		return err
	}

	platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatform", "Steam")
	return waitForHandoff(root, steamID64, wasRunning)
}

// waitForHandoff waits for evidence the helper acted, instead of
// reporting success after a blind linger. Steam closing is that
// evidence when it was running; when it was not, the login file
// naming the target is. Neither within the linger is a failure the
// user can act on, not a success.
func waitForHandoff(root, steamID64 string, wasRunning bool) error {
	deadline := time.Now().Add(handoffLinger)
	for time.Now().Before(deadline) {
		if wasRunning && !steamIsRunning() {
			time.Sleep(2 * time.Second)
			return nil
		}
		if !wasRunning && handoffLanded(root, steamID64) {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	slog.Warn("game mode: helper did not complete the switch", "waited", handoffLinger)
	return errors.New("game mode switch helper did not complete the switch")
}

func handoffLanded(root, steamID64 string) bool {
	users, err := ParseLoginUsers(LoginUsersPath(root))
	if err != nil {
		return false
	}
	return ActiveSessionSteamID64(users) == strings.TrimSpace(steamID64)
}

// startsSteamAfterSwap reports whether the swap should start Steam itself.
//
// Never in Game Mode: the session unit supervises Steam and restarts it on its
// own, and a second Steam racing that one is worse than no Steam at all.
func startsSteamAfterSwap(autoStart, gameMode bool) bool { return autoStart && !gameMode }
