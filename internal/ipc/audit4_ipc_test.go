package ipc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// A same-user process that has not read the secret must not be able to
// feed the GUI argv: bare argv and a forged client proof are rejected.
func TestReadEnvelopeRejectsBareAndForgedArgv(t *testing.T) {
	setTestConfigDir(t)
	if _, err := loadOrCreateSecret(); err != nil {
		t.Fatal(err)
	}
	// Bare argv, no handshake at all.
	client, server := net.Pipe()
	go func() {
		_ = json.NewEncoder(client).Encode(ArgsEnvelope{Argv: []string{"+s:123"}})
	}()
	if _, err := readEnvelope(server); err == nil {
		t.Fatal("bare argv accepted")
	}
	_ = client.Close()
	_ = server.Close()

	// Challenge answered, then argv with a forged client proof.
	client, server = net.Pipe()
	go func() {
		nonce := make([]byte, 16)
		_ = json.NewEncoder(client).Encode(ArgsEnvelope{Challenge: hex.EncodeToString(nonce)})
		var reply ArgsEnvelope
		_ = json.NewDecoder(client).Decode(&reply)
		_ = json.NewEncoder(client).Encode(ArgsEnvelope{
			Argv:        []string{"+s:123"},
			ClientProof: strings.Repeat("00", 32),
		})
	}()
	if _, err := readEnvelope(server); err == nil {
		t.Fatal("forged client proof accepted")
	}
	_ = client.Close()
	_ = server.Close()
}

// Dial failures are retried until the GUI pipe appears; a handshake
// failure moves on to the next path instead of retrying the squatter.
func TestForwardToPathsRetriesDial(t *testing.T) {
	setTestConfigDir(t)
	if _, err := loadOrCreateSecret(); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	dial := func(path string) (net.Conn, error) {
		attempts++
		if attempts < 3 {
			return nil, errors.New("pipe not there yet")
		}
		client, server := net.Pipe()
		go handleConn(server, func(argv []string) bool { return true }, newRateLimiter())
		return client, nil
	}
	if err := forwardToPaths([]string{"p"}, dial, []string{"-tray"}, 2*time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestPipeNameForUser(t *testing.T) {
	if got := pipeNameForUser("S-1-5-21-1000"); got != `\\.\pipe\XinSteamSwitcher-S-1-5-21-1000` {
		t.Fatalf("pipe name = %q", got)
	}
	if got := pipeNameForUser(""); got != `\\.\pipe\XinSteamSwitcher` {
		t.Fatalf("empty SID pipe name = %q", got)
	}
	if strings.Contains(pipeNameForUser(`a\b/c`), `\b`) {
		t.Fatal("unsafe SID characters not sanitised")
	}
}
