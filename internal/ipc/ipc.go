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
	return writeLine(conn, ArgsEnvelope{Argv: append([]string(nil), argv...)})
}

// readEnvelope is the server side. A challenge is answered with the proof
// and the argv line is read next. A bare argv line is still accepted for
// pre-handshake clients forwarding to this GUI; the pipe DACL / socket
// permissions already restrict those to the same user.
func readEnvelope(conn net.Conn) ([]string, error) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, 2*(maxMessageBytes+1)))
	env, err := readLine(r)
	if err != nil {
		return nil, err
	}
	if env.Challenge != "" {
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
	}
	if err := validateArgv(env.Argv); err != nil {
		return nil, err
	}
	return env.Argv, nil
}
