package controllerinput

import (
	"sync"
	"testing"
	"time"
)

type blockingReader struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
	calls   int
	mu      sync.Mutex
}

func (r *blockingReader) Snapshots() []snapshot {
	r.mu.Lock()
	r.calls++
	first := r.calls == 1
	r.mu.Unlock()
	if first {
		r.once.Do(func() { close(r.started) })
		<-r.release
		return []snapshot{{Connected: true, Buttons: buttonA}}
	}
	return nil
}

// A poll that started before a hide/disable reset must not revive its
// held buttons into the loop that replaced it.
func TestStalePollDoesNotReviveDisconnectedInput(t *testing.T) {
	s := newTestService(t)
	reader := &blockingReader{started: make(chan struct{}), release: make(chan struct{})}
	s.reader = reader
	emitted := make(chan Action, 4)
	s.emit = func(a Action) { emitted <- a }

	s.SetEnabled(true) // starts loop; first poll blocks in the reader
	select {
	case <-reader.started:
	case <-time.After(2 * time.Second):
		t.Fatal("poll never started")
	}
	s.SetEnabled(false)
	s.SetEnabled(true) // fresh loop, queued behind the stale poll
	close(reader.release)

	select {
	case action := <-emitted:
		t.Fatalf("stale poll emitted %v into the new loop", action)
	case <-time.After(300 * time.Millisecond):
	}
	s.mu.Lock()
	held := s.state.held[ActionActivate]
	s.mu.Unlock()
	if held {
		t.Fatal("stale poll revived held state")
	}
}
