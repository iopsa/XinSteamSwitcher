package app

import (
	"log"
	"slices"
	"sync"
)

// maxForwardedQueue bounds pending forwarded commands. The IPC channel
// is authenticated, but a same-user process holding the secret could
// still flood it; an unbounded queue let that freeze the GUI behind
// thousands of queued swaps (audit5 High5). Excess commands are
// refused (the IPC layer reports that to the forwarder) rather than
// queued, and an identical command already queued is coalesced.
const maxForwardedQueue = 32

type forwardedCLIGate struct {
	mu       sync.Mutex
	ready    bool
	draining bool
	queue    [][]string
	dispatch func([]string)
}

func newForwardedCLIGate(dispatch func([]string)) *forwardedCLIGate {
	return &forwardedCLIGate{dispatch: dispatch}
}

// Submit queues argv for dispatch, reporting whether it was accepted
// (queued, or coalesced with an identical queued command). It never
// dispatches inline: the caller is the IPC handler waiting to ACK,
// and a dispatch that blocks (or panics) there used to stall the ACK
// past the forwarder's deadline and wedge the queue behind it
// (audit6 Medium). Draining runs on its own goroutine.
func (g *forwardedCLIGate) Submit(argv []string) bool {
	argv = append([]string(nil), argv...)

	g.mu.Lock()
	for _, queued := range g.queue {
		if slices.Equal(queued, argv) {
			g.mu.Unlock()
			return true
		}
	}
	if len(g.queue) >= maxForwardedQueue {
		g.mu.Unlock()
		return false
	}
	g.queue = append(g.queue, argv)
	start := g.ready && !g.draining
	if start {
		g.draining = true
	}
	g.mu.Unlock()
	if start {
		go g.drain()
	}
	return true
}

func (g *forwardedCLIGate) Ready() {
	g.mu.Lock()
	if g.ready {
		g.mu.Unlock()
		return
	}
	g.ready = true
	start := !g.draining && len(g.queue) > 0
	if start {
		g.draining = true
	}
	g.mu.Unlock()
	if start {
		go g.drain()
	}
}

func (g *forwardedCLIGate) drain() {
	for {
		g.mu.Lock()
		if len(g.queue) == 0 {
			g.draining = false
			g.mu.Unlock()
			return
		}
		argv := g.queue[0]
		g.queue[0] = nil
		g.queue = g.queue[1:]
		g.mu.Unlock()

		g.dispatchOne(argv)
	}
}

// dispatchOne isolates a panicking dispatch: one bad forwarded
// command must not kill the drain loop and leave every later command
// queued forever behind a draining flag nobody clears.
func (g *forwardedCLIGate) dispatchOne(argv []string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("forwarded CLI dispatch panicked (command dropped, queue continues): %v", r)
		}
	}()
	if g.dispatch != nil {
		g.dispatch(argv)
	}
}
