package app

import (
	"sync"
	"testing"
	"time"
)

// Medium: a panicking dispatch drops that command only; the queue
// keeps draining, and Submit never blocks behind a stuck dispatch
// (the IPC ACK depends on it).
func TestForwardedGatePanicAndBlockingDispatch(t *testing.T) {
	var mu sync.Mutex
	var got []string
	release := make(chan struct{})
	gate := newForwardedCLIGate(func(argv []string) {
		switch argv[0] {
		case "panic":
			panic("boom")
		case "block":
			<-release
		}
		mu.Lock()
		got = append(got, argv[0])
		mu.Unlock()
	})
	gate.Ready()
	if !gate.Submit([]string{"panic"}) || !gate.Submit([]string{"after-panic"}) {
		t.Fatal("submit refused")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	if len(got) != 1 || got[0] != "after-panic" {
		t.Fatalf("queue wedged after panic: %v", got)
	}
	mu.Unlock()

	if !gate.Submit([]string{"block"}) {
		t.Fatal("block submit refused")
	}
	// Give the drain goroutine a moment to enter the blocking dispatch.
	time.Sleep(50 * time.Millisecond)
	submitted := make(chan bool, 1)
	go func() { submitted <- gate.Submit([]string{"queued"}) }()
	select {
	case ok := <-submitted:
		if !ok {
			t.Fatal("queued submit refused")
		}
	case <-time.After(time.Second):
		t.Fatal("Submit blocked behind dispatch")
	}
	close(release)
}
