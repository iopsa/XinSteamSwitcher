// Package swapgate serializes Steam swaps and launches from every entry
// point - GUI binding, tray menu, forwarded CLI, LaunchPlatform - and lets
// a quit wait for whichever of them is in flight.
//
// Before this, only the tray tracked its own swap: quitting while a GUI or
// CLI swap was closing and relaunching Steam killed the process halfway
// through it, and LaunchPlatform launched Steam outside the swap mutex
// entirely, racing a swap's close/write/relaunch.
package swapgate

import (
	"errors"
	"sync"
)

// ErrQuitting refuses a swap or launch that arrives after a quit began:
// starting one then is exactly the halfway state the quit is waiting to
// avoid.
var ErrQuitting = errors.New("application is quitting")

var gate struct {
	mu        sync.Mutex
	cond      *sync.Cond
	running   int
	quitting  bool
	quitHooks []func()
}

// OnQuit registers fn to run when a quit begins. It exists for the Steam
// launch watch: a pending relaunch must be cancelled by the quit itself,
// not left to fire while the process is on its way out. Hooks run
// without the gate lock held, in registration order, exactly once.
func OnQuit(fn func()) {
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if fn != nil {
		gate.quitHooks = append(gate.quitHooks, fn)
	}
}

func init() { gate.cond = sync.NewCond(&gate.mu) }

// Begin claims the single swap slot, waiting for any swap or launch already
// running. The returned release must be called when the work finishes.
// Begin fails with ErrQuitting once BeginQuit has run.
func Begin() (release func(), err error) {
	gate.mu.Lock()
	for gate.running > 0 && !gate.quitting {
		gate.cond.Wait()
	}
	if gate.quitting {
		gate.mu.Unlock()
		return nil, ErrQuitting
	}
	gate.running++
	gate.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			gate.mu.Lock()
			gate.running--
			gate.cond.Broadcast()
			gate.mu.Unlock()
		})
	}, nil
}

// BeginQuit marks the app as quitting - no new swap or launch may start -
// and reports whether one is already in flight. Wait then blocks until it
// finishes.
func BeginQuit() (inFlight bool) {
	gate.mu.Lock()
	first := !gate.quitting
	gate.quitting = true
	gate.cond.Broadcast()
	inFlight = gate.running > 0
	hooks := gate.quitHooks
	gate.mu.Unlock()
	if first {
		for _, hook := range hooks {
			hook()
		}
	}
	return inFlight
}

// Wait blocks until no swap or launch is running.
func Wait() {
	gate.mu.Lock()
	for gate.running > 0 {
		gate.cond.Wait()
	}
	gate.mu.Unlock()
}

// ResetForTest clears the quitting flag between tests. Production code must
// never call it: quitting is one-way.
func ResetForTest() {
	gate.mu.Lock()
	gate.quitting = false
	gate.quitHooks = nil
	gate.cond.Broadcast()
	gate.mu.Unlock()
}
