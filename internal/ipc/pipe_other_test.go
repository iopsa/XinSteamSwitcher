//go:build !windows

package ipc

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUnixSocketForwarding(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	got := make(chan []string, 1)
	stop, err := StartGUIServer(func(argv []string) bool { got <- argv; return true })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := ForwardArgs([]string{"+s:123", "-tray"}); err != nil {
		t.Fatal(err)
	}
	select {
	case argv := <-got:
		if len(argv) != 2 || argv[0] != "+s:123" {
			t.Fatalf("forwarded argv = %v", argv)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("forwarded argv never arrived")
	}
	path, err := socketPath()
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %o, want 600", st.Mode().Perm())
	}
	if filepath.Base(path) != "ipc.sock" {
		t.Fatalf("socket path = %q", path)
	}
}
