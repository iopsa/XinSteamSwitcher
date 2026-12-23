package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// High5: the forwarded-command queue is bounded and coalesces
// duplicates, so a flood cannot freeze the GUI behind queued swaps.
func TestForwardedCLIGateBoundedAndCoalesced(t *testing.T) {
	gate := newForwardedCLIGate(func(argv []string) {})
	if !gate.Submit([]string{"+s:1"}) || !gate.Submit([]string{"+s:1"}) {
		t.Fatal("duplicate queued command not coalesced/accepted")
	}
	accepted := 1
	for i := 0; i < maxForwardedQueue*3; i++ {
		if gate.Submit([]string{fmt.Sprintf("+s:%d", i+100)}) {
			accepted++
		}
	}
	if accepted != maxForwardedQueue {
		t.Fatalf("accepted %d commands, want queue bound %d", accepted, maxForwardedQueue)
	}
	if gate.Submit([]string{"+s:overflow"}) {
		t.Fatal("overflow command accepted past the bound")
	}
}

// High5: Wails SingleInstance (unauthenticated argv channel) must stay
// off; the authenticated IPC forwarding is the only second-instance path.
func TestNoWailsSingleInstance(t *testing.T) {
	src, err := os.ReadFile("gui.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "SingleInstanceOptions") ||
		strings.Contains(string(src), "OnSecondInstanceLaunch") {
		t.Fatal("gui.go enables Wails SingleInstance; its argv channel is unauthenticated")
	}
}
