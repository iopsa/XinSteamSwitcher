package ipc

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setTestConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(key, dir)
	}
}

// A squatter on the pipe/socket name must never receive argv: it cannot
// answer the challenge without the per-user secret.
func TestWriteEnvelopeDoesNotLeakArgvToSquatter(t *testing.T) {
	setTestConfigDir(t)
	if _, err := loadOrCreateSecret(); err != nil {
		t.Fatal(err)
	}
	client, squatter := net.Pipe()
	received := make(chan string, 4)
	go func() {
		r := bufio.NewReader(squatter)
		for {
			line, err := r.ReadString('\n')
			if line != "" {
				received <- line
				// Answer with a bogus proof.
				_ = json.NewEncoder(squatter).Encode(ArgsEnvelope{Proof: strings.Repeat("00", 32)})
			}
			if err != nil {
				close(received)
				return
			}
		}
	}()
	err := writeEnvelope(client, []string{"+s:76561198000000000"})
	_ = client.Close()
	if err == nil {
		t.Fatal("writeEnvelope accepted a bogus proof")
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case line, ok := <-received:
			if !ok {
				return
			}
			if strings.Contains(line, "76561198000000000") {
				t.Fatalf("argv leaked to squatter: %s", line)
			}
		case <-deadline:
			t.Fatal("squatter goroutine did not finish")
		}
	}
}

func TestHandshakeRoundTripAndSecretPerms(t *testing.T) {
	setTestConfigDir(t)
	secret, err := loadOrCreateSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) < 32 {
		t.Fatalf("secret too short: %d bytes", len(secret))
	}
	path, err := secretPath()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("secret perm = %o, want 600", st.Mode().Perm())
		}
		if filepath.Base(filepath.Dir(path)) != "XinSteamSwitcher-bootstrap" {
			t.Fatalf("secret path = %q", path)
		}
	}
	client, server := net.Pipe()
	done := make(chan error, 1)
	go handleConn(server, func(argv []string) bool {
		if len(argv) != 1 || argv[0] != "-tray" {
			done <- errBadArgv(argv)
			return false
		}
		done <- nil
		return true
	}, newRateLimiter())
	if err := writeEnvelope(client, []string{"-tray"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

type badArgvError struct{ argv []string }

func (e badArgvError) Error() string { return "bad argv: " + strings.Join(e.argv, " ") }
func errBadArgv(argv []string) error { return badArgvError{argv} }
