package swapgate

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestQuitWaitsForInFlightAndRefusesNew(t *testing.T) {
	ResetForTest()
	t.Cleanup(ResetForTest)
	release, err := Begin()
	if err != nil {
		t.Fatal(err)
	}
	if !BeginQuit() {
		t.Fatal("BeginQuit did not report the in-flight swap")
	}
	if _, err := Begin(); !errors.Is(err, ErrQuitting) {
		t.Fatalf("Begin after quit = %v, want ErrQuitting", err)
	}
	done := make(chan struct{})
	go func() { Wait(); close(done) }()
	select {
	case <-done:
		t.Fatal("Wait returned while a swap was still running")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not return after the swap finished")
	}
}

func TestBeginSerializes(t *testing.T) {
	ResetForTest()
	t.Cleanup(ResetForTest)
	release, err := Begin()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	acquired := make(chan struct{})
	go func() {
		defer wg.Done()
		r2, err := Begin()
		if err != nil {
			t.Error(err)
			return
		}
		close(acquired)
		r2()
	}()
	select {
	case <-acquired:
		t.Fatal("second Begin ran concurrently with the first")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	wg.Wait()
}
