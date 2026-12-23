package ipc

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Medium: a panicking handler answers with an error envelope instead
// of leaving the forwarder waiting for an ACK that never comes.
func TestHandleConnPanicAnswersError(t *testing.T) {
	setTestConfigDir(t)
	if _, err := loadOrCreateSecret(); err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	go handleConn(server, func(argv []string) bool { panic("boom") }, newRateLimiter())
	done := make(chan error, 1)
	go func() { done <- writeEnvelope(client, []string{"-tray"}) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("panicking handler reported as success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("forwarder left waiting after handler panic")
	}
	_ = client.Close()
}

// Medium: the shared limiter is one process-wide bucket, so extra
// pipe listeners do not multiply the flood bound.
func TestSharedLimiterIsProcessWide(t *testing.T) {
	if sharedLimiter == nil || sharedConnSem == nil {
		t.Fatal("shared IPC bounds not initialised")
	}
	if cap(sharedConnSem) != maxConcurrentConns {
		t.Fatalf("shared semaphore cap = %d, want %d total", cap(sharedConnSem), maxConcurrentConns)
	}
}

// Medium: an oversized secret file is rejected by the read limit.
func TestSecretReadLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipc.secret")
	if err := os.WriteFile(path, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSecret(path); err == nil {
		t.Fatal("oversized secret accepted")
	}
}
