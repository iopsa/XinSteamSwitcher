// Package ipc forwards command-line arguments from a second launch to the
// running GUI instance (Windows named pipe, Unix socket elsewhere).
package ipc

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// ArgsEnvelope is one line-delimited JSON message to the GUI process.
// Challenge/Proof carry the server-authentication handshake (see
// secret.go); Argv is only sent after the proof verifies.
type ArgsEnvelope struct {
	Argv      []string `json:"argv,omitempty"`
	Challenge string   `json:"challenge,omitempty"`
	Proof     string   `json:"proof,omitempty"`
	// ClientProof authenticates the forwarding client to the GUI:
	// HMAC(secret, "client:"+nonce) for the challenge nonce. The pipe
	// DACL only proves same-user; any same-user process could otherwise
	// feed the GUI arbitrary argv (account switches included) without
	// ever reading the per-user secret.
	ClientProof string `json:"clientProof,omitempty"`
}

// Message limits: a forwarded command line is a handful of short flags.
// Anything bigger is not our own second instance, and reading it unbounded
// would let any local process make the GUI allocate without limit.
const (
	maxMessageBytes = 64 << 10
	maxArgvCount    = 128
	maxArgBytes     = 8 << 10
)

func validateArgv(argv []string) error {
	if len(argv) > maxArgvCount {
		return fmt.Errorf("ipc: too many arguments (%d > %d)", len(argv), maxArgvCount)
	}
	for _, arg := range argv {
		if len(arg) > maxArgBytes {
			return fmt.Errorf("ipc: argument too long (%d > %d bytes)", len(arg), maxArgBytes)
		}
	}
	return nil
}

func writeLine(conn net.Conn, env ArgsEnvelope) error {
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if len(b) > maxMessageBytes {
		return errors.New("ipc: message too large")
	}
	b = append(b, '\n')
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	_, err = conn.Write(b)
	return err
}

func readLine(r *bufio.Reader) (ArgsEnvelope, error) {
	line, err := r.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return ArgsEnvelope{}, err
	}
	if len(line) > maxMessageBytes {
		return ArgsEnvelope{}, errors.New("ipc: message too large")
	}
	var env ArgsEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return ArgsEnvelope{}, err
	}
	return env, nil
}

func proofFor(secret, nonce []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(nonce)
	return hex.EncodeToString(mac.Sum(nil))
}

func clientProofFor(secret, nonce []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("client:"))
	mac.Write(nonce)
	return hex.EncodeToString(mac.Sum(nil))
}

// writeEnvelope authenticates the server, then forwards argv. If the
// proof does not verify (a squatter on the pipe name, or a pre-handshake
// GUI), argv is never sent.
func writeEnvelope(conn net.Conn, argv []string) error {
	if err := validateArgv(argv); err != nil {
		return err
	}
	secret, err := loadSecret()
	if err != nil {
		return fmt.Errorf("ipc: cannot authenticate running instance: %w", err)
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	if err := writeLine(conn, ArgsEnvelope{Challenge: hex.EncodeToString(nonce)}); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, maxMessageBytes+1))
	reply, err := readLine(r)
	if err != nil {
		return fmt.Errorf("ipc: running instance did not prove its identity: %w", err)
	}
	want := proofFor(secret, nonce)
	if subtle.ConstantTimeCompare([]byte(reply.Proof), []byte(want)) != 1 {
		return errors.New("ipc: running instance failed authentication; argv not sent")
	}
	return writeLine(conn, ArgsEnvelope{
		Argv:        append([]string(nil), argv...),
		ClientProof: clientProofFor(secret, nonce),
	})
}

// readEnvelope is the server side. The handshake is mandatory and mutual:
// the client challenges, the GUI proves it holds the per-user secret, and
// the argv line must carry the client's own proof for the same nonce. A
// bare argv line (pre-handshake clients, or any same-user process that
// has not read the secret) is rejected, never dispatched.
func readEnvelope(conn net.Conn) ([]string, error) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, 2*(maxMessageBytes+1)))
	env, err := readLine(r)
	if err != nil {
		return nil, err
	}
	if env.Challenge == "" {
		return nil, errors.New("ipc: unauthenticated argv rejected")
	}
	nonce, err := hex.DecodeString(env.Challenge)
	if err != nil || len(nonce) == 0 || len(nonce) > 64 {
		return nil, errors.New("ipc: invalid challenge")
	}
	secret, err := loadOrCreateSecret()
	if err != nil {
		return nil, err
	}
	if err := writeLine(conn, ArgsEnvelope{Proof: proofFor(secret, nonce)}); err != nil {
		return nil, err
	}
	env, err = readLine(r)
	if err != nil {
		return nil, err
	}
	want := clientProofFor(secret, nonce)
	if subtle.ConstantTimeCompare([]byte(env.ClientProof), []byte(want)) != 1 {
		return nil, errors.New("ipc: client failed authentication; argv rejected")
	}
	if err := validateArgv(env.Argv); err != nil {
		return nil, err
	}
	return env.Argv, nil
}

// forwardToPaths forwards argv to the first pipe path that completes the
// handshake, retrying dial failures until the deadline: the singleton is
// taken before the GUI starts listening, so a second launch can race the
// pipe appearing (the Unix socket path already retried; Windows did not,
// and the forwarded command was simply lost). A path that connected but
// failed the handshake is not retried - argv was never sent, so trying
// the next path (a legacy GUI) is safe, but re-dialling the same
// squatter/old build only repeats the failure.
func forwardToPaths(paths []string, dial func(string) (net.Conn, error), argv []string, timeout, pause time.Duration) error {
	deadline := time.Now().Add(timeout)
	handshakeFailed := make(map[string]bool, len(paths))
	var lastErr error
	for {
		pending := false
		for _, path := range paths {
			if handshakeFailed[path] {
				continue
			}
			conn, err := dial(path)
			if err != nil {
				lastErr = err
				pending = true
				continue
			}
			err = writeEnvelope(conn, argv)
			_ = conn.Close()
			if err == nil {
				return nil
			}
			handshakeFailed[path] = true
			lastErr = err
		}
		if !pending || time.Now().After(deadline) {
			return lastErr
		}
		time.Sleep(pause)
	}
}

// pipeNameForUser is the per-user Windows pipe name. Named pipes are
// machine-wide while the singleton mutex was per-session, so a second
// Windows user (or the same user in another session) either collided
// with the first user's pipe or forwarded into it and failed the
// handshake. Scoping the pipe to the user SID aligns it with the
// per-user singleton and vault: each user gets their own GUI and pipe.
func pipeNameForUser(sid string) string {
	var b []byte
	for _, r := range sid {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b = append(b, byte(r))
		default:
			b = append(b, '-')
		}
	}
	if len(b) == 0 {
		return `\\.\pipe\XinSteamSwitcher`
	}
	return `\\.\pipe\XinSteamSwitcher-` + string(b)
}
