package swapgate

import (
	"sync/atomic"
	"testing"
)

// Audit 5 Medium: a quit did not cancel the pending Steam launch-watch
// relaunch. Quit hooks run once, on the first BeginQuit.
func TestQuitHooksRunOnce(t *testing.T) {
	ResetForTest()
	t.Cleanup(ResetForTest)
	var calls atomic.Int32
	OnQuit(func() { calls.Add(1) })
	BeginQuit()
	BeginQuit()
	if calls.Load() != 1 {
		t.Fatalf("quit hook ran %d times, want 1", calls.Load())
	}
}
