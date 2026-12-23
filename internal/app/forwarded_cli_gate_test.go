package app

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func waitForDispatches(t *testing.T, mu *sync.Mutex, got *[][]string, want int) [][]string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(*got)
		cp := append([][]string(nil), (*got)...)
		mu.Unlock()
		if n >= want {
			return cp
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("dispatches = %v, want %d", *got, want)
	return nil
}

func TestForwardedCLIGateQueuesCopiedArgvFIFO(t *testing.T) {
	var mu sync.Mutex
	var got [][]string
	gate := newForwardedCLIGate(func(argv []string) {
		mu.Lock()
		got = append(got, append([]string(nil), argv...))
		mu.Unlock()
	})

	first := []string{"--open-page", "first"}
	gate.Submit(first)
	first[1] = "mutated"
	gate.Submit([]string{"--open-page", "second"})

	mu.Lock()
	if len(got) != 0 {
		t.Fatalf("dispatched before ready: %v", got)
	}
	mu.Unlock()
	gate.Ready()
	gate.Ready()

	want := [][]string{
		{"--open-page", "first"},
		{"--open-page", "second"},
	}
	if got := waitForDispatches(t, &mu, &got, len(want)); !reflect.DeepEqual(got, want) {
		t.Fatalf("dispatches = %v, want %v", got, want)
	}
}

func TestForwardedCLIGateDispatchesAfterReady(t *testing.T) {
	var mu sync.Mutex
	var got [][]string
	gate := newForwardedCLIGate(func(argv []string) {
		mu.Lock()
		got = append(got, append([]string(nil), argv...))
		mu.Unlock()
	})

	gate.Ready()
	gate.Submit([]string{"--help"})

	want := [][]string{{"--help"}}
	if got := waitForDispatches(t, &mu, &got, len(want)); !reflect.DeepEqual(got, want) {
		t.Fatalf("dispatches = %v, want %v", got, want)
	}
}

func TestForwardedCLIGateSubmitDuringDrainStaysFIFO(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var got [][]string
	gate := newForwardedCLIGate(func(argv []string) {
		if argv[0] == "queued" {
			close(started)
			<-release
		}
		mu.Lock()
		got = append(got, append([]string(nil), argv...))
		mu.Unlock()
	})
	gate.Submit([]string{"queued"})

	readyDone := make(chan struct{})
	go func() {
		gate.Ready()
		close(readyDone)
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("queued dispatch did not start")
	}
	gate.Submit([]string{"during-drain"})
	close(release)

	select {
	case <-readyDone:
	case <-time.After(time.Second):
		t.Fatal("Ready blocked on dispatch")
	}

	want := [][]string{{"queued"}, {"during-drain"}}
	if got := waitForDispatches(t, &mu, &got, len(want)); !reflect.DeepEqual(got, want) {
		t.Fatalf("dispatches = %v, want %v", got, want)
	}
}

func TestForwardedCLIGateConcurrentSubmitAndReady(t *testing.T) {
	// Bounded queue (audit5 High5): at most maxForwardedQueue pending.
	const count = maxForwardedQueue
	var gotMu sync.Mutex
	got := make(map[string]int, count)
	gate := newForwardedCLIGate(func(argv []string) {
		gotMu.Lock()
		got[argv[0]]++
		gotMu.Unlock()
	})

	start := make(chan struct{})
	var submitters sync.WaitGroup
	for i := 0; i < count; i++ {
		submitters.Add(1)
		go func(id int) {
			defer submitters.Done()
			<-start
			gate.Submit([]string{fmt.Sprintf("request-%d", id)})
		}(i)
	}
	readyDone := make(chan struct{})
	go func() {
		<-start
		gate.Ready()
		close(readyDone)
	}()

	close(start)
	submitters.Wait()
	<-readyDone
	gate.Ready()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		gotMu.Lock()
		n := len(got)
		gotMu.Unlock()
		if n >= count {
			break
		}
		time.Sleep(time.Millisecond)
	}

	gotMu.Lock()
	defer gotMu.Unlock()
	if len(got) != count {
		t.Fatalf("unique dispatches = %d, want %d", len(got), count)
	}
	for id, seen := range got {
		if seen != 1 {
			t.Errorf("%s dispatched %d times, want once", id, seen)
		}
	}
}
