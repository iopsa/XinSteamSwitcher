package tray

import (
	"testing"

	"XinSteamSwitcher/internal/swapgate"
	"time"
)

// Exit during a tray swap waits for the swap instead of quitting halfway
// through closing/relaunching Steam, and no new swap starts once a quit
// is pending.
func TestQuitWaitsForTraySwap(t *testing.T) {
	swapgate.ResetForTest()
	t.Cleanup(swapgate.ResetForTest)
	m := &Manager{}
	if !m.beginSwap() {
		t.Fatal("first swap refused")
	}
	if m.beginSwap() {
		t.Fatal("second concurrent swap accepted")
	}
	m.requestQuit()
	if !m.IsQuitting() {
		t.Fatal("quit not marked")
	}
	waited := make(chan struct{})
	go func() {
		m.swapWG.Wait()
		close(waited)
	}()
	select {
	case <-waited:
		t.Fatal("quit stopped waiting while the swap was still running")
	case <-time.After(100 * time.Millisecond):
	}
	if m.beginSwap() {
		t.Fatal("swap started after quit was requested")
	}
	m.endSwap()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("swap wait never released")
	}
}
