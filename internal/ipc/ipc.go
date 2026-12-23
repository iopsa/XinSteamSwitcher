// Package ipc forwards command-line arguments from a second launch to the
// running GUI instance (Windows named pipe, Unix socket elsewhere).
//
// This authenticated channel is the ONLY second-instance argv path. The
// Wails SingleInstance option must stay off: its argv channel has no
// authentication at all, so any same-session process could feed the GUI
// plaintext argv (account switches, logout) and flood it, bypassing the
// handshake below entirely (audit5 High5). The app's own singleton
// (internal/winutil) plus this pipe/socket already cover second launches.
package ipc

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
)

// ArgsEnvelope is one line-delimited JSON message to the GUI process.
// Challenge/Proof carry the server-authentication handshake (see
// secret.go); Argv is only sent after the proof verifies. Ack/AckProof
// confirm the GUI accepted (queued) the argv, so a forwarding launch
// does not report success for a command that was dropped.
type ArgsEnvelope struct {
	Argv      []string `json:"argv,omitempty"`
	Challenge string   `json:"challenge,omitempty"`
	Proof     string   `json:"proof,omitempty"`
	// ClientProof authenticates the forwarding client to the GUI. The
	// pipe DACL only proves same-user; any same-user process could
	// otherwise feed the GUI arbitrary argv (account switches included)
	// without ever reading the per-user secret.
	ClientProof string `json:"clientProof,omitempty"`
	Ack         bool   `json:"ack,omitempty"`
	AckProof    string `json:"ackProof,omitempty"`
	Error       string `json:"error,omitempty"`
}

// Message limits: a forwarded command line is a handful of short flags.
// Anything bigger is not our own second instance, and reading it unbounded
// would let any local process make the GUI allocate without limit.
const (
	maxMessageBytes = 64 << 10
	maxArgvCount    = 128
	maxArgBytes     = 8 << 10
	// maxConcurrentConns bounds simultaneous handshakes; excess
	// connections are closed at accept time instead of each spawning a
	// goroutine that sits on a read deadline.
	maxConcurrentConns = 8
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
	if err != nil {
		// A partial line at EOF is not a message: accepting it would
		// let a truncated write be parsed as if complete.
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

// Domain-separated proofs (audit5 High6). Previously the server proof
// was HMAC(secret, nonce) while the client proof was
// HMAC(secret, "client:"+nonce): an attacker who never read the secret
// could challenge the GUI with the crafted nonce "client:"+N, receive
// exactly the client proof for N as the "server" proof, and then use
// it to authenticate a forged argv connection. Every proof now carries
// its own unambiguous label (with a NUL separator the nonce cannot
// smuggle across), so a proof minted for one role can never verify in
// another.
const (
	serverProofLabel = "XinSteamSwitcher/ipc/v2/server-proof\x00"
	clientProofLabel = "XinSteamSwitcher/ipc/v2/client-proof\x00"
	ackProofLabel    = "XinSteamSwitcher/ipc/v2/ack-proof\x00"
)

func proofWithLabel(secret []byte, label string, parts ...[]byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(label))
	for _, p := range parts {
		mac.Write(p)
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func proofFor(secret, nonce []byte) string {
	return proofWithLabel(secret, serverProofLabel, nonce)
}

func clientProofFor(secret, nonce []byte) string {
	return proofWithLabel(secret, clientProofLabel, nonce)
}

// ackProofFor binds the acknowledgement to this challenge and to the
// exact argv received, so an ACK cannot be replayed for another command.
func ackProofFor(secret, nonce []byte, argv []string) string {
	if argv == nil {
		argv = []string{}
	}
	encoded, _ := json.Marshal(argv)
	digest := sha256.Sum256(encoded)
	return proofWithLabel(secret, ackProofLabel, nonce, digest[:])
}

// proofMatches compares proofs in constant time on the decoded bytes.
func proofMatches(got, want string) bool {
	gotBytes, err := hex.DecodeString(got)
	if err != nil {
		return false
	}
	wantBytes, err := hex.DecodeString(want)
	if err != nil {
		return false
	}
	return hmac.Equal(gotBytes, wantBytes)
}

// argvSentError marks a failure after argv was already written: the
// command may have been delivered, so the forwarder must not retry it
// on another pipe path and risk dispatching it twice.
type argvSentError struct{ err error }

func (e *argvSentError) Error() string { return e.err.Error() }
func (e *argvSentError) Unwrap() error { return e.err }

// writeEnvelope authenticates the server, then forwards argv and waits
// for its authenticated ACK. If the proof does not verify (a squatter
// on the pipe name, or a pre-handshake GUI), argv is never sent.
func writeEnvelope(conn net.Conn, argv []string) error {
	if err := validateArgv(argv); err != nil {
		return err
	}
	secret, err := loadSecret()
	if err != nil {
		return fmt.Errorf("ipc: cannot authenticate running instance: %w", err)
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	if err := writeLine(conn, ArgsEnvelope{Challenge: hex.EncodeToString(nonce)}); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, 2*(maxMessageBytes+1)))
	reply, err := readLine(r)
	if err != nil {
		return fmt.Errorf("ipc: running instance did not prove its identity: %w", err)
	}
	if !proofMatches(reply.Proof, proofFor(secret, nonce)) {
		return errors.New("ipc: running instance failed authentication; argv not sent")
	}
	if err := writeLine(conn, ArgsEnvelope{
		Argv:        append([]string(nil), argv...),
		ClientProof: clientProofFor(secret, nonce),
	}); err != nil {
		return &argvSentError{err}
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	ack, err := readLine(r)
	if err != nil {
		return &argvSentError{fmt.Errorf("ipc: running instance did not acknowledge the command: %w", err)}
	}
	if !ack.Ack {
		msg := ack.Error
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg == "" {
			msg = "rejected"
		}
		return &argvSentError{fmt.Errorf("ipc: running instance rejected the command: %s", msg)}
	}
	if !proofMatches(ack.AckProof, ackProofFor(secret, nonce, argv)) {
		return &argvSentError{errors.New("ipc: acknowledgement failed authentication")}
	}
	return nil
}

type envelopeResult struct {
	argv   []string
	nonce  []byte
	secret []byte
}

// readEnvelopeFull is the server side. The handshake is mandatory and
// mutual: the client challenges, the GUI proves it holds the per-user
// secret, and the argv line must carry the client's own proof for the
// same nonce. A bare argv line (pre-handshake clients, or any same-user
// process that has not read the secret) is rejected, never dispatched.
func readEnvelopeFull(conn net.Conn) (envelopeResult, error) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, 2*(maxMessageBytes+1)))
	env, err := readLine(r)
	if err != nil {
		return envelopeResult{}, err
	}
	if env.Challenge == "" {
		return envelopeResult{}, errors.New("ipc: unauthenticated argv rejected")
	}
	nonce, err := hex.DecodeString(env.Challenge)
	if err != nil || len(nonce) < 16 || len(nonce) > 64 {
		return envelopeResult{}, errors.New("ipc: invalid challenge")
	}
	secret, err := loadOrCreateSecret()
	if err != nil {
		return envelopeResult{}, err
	}
	if err := writeLine(conn, ArgsEnvelope{Proof: proofFor(secret, nonce)}); err != nil {
		return envelopeResult{}, err
	}
	env, err = readLine(r)
	if err != nil {
		return envelopeResult{}, err
	}
	if !proofMatches(env.ClientProof, clientProofFor(secret, nonce)) {
		return envelopeResult{}, errors.New("ipc: client failed authentication; argv rejected")
	}
	if err := validateArgv(env.Argv); err != nil {
		return envelopeResult{}, err
	}
	return envelopeResult{argv: env.Argv, nonce: nonce, secret: secret}, nil
}

func readEnvelope(conn net.Conn) ([]string, error) {
	res, err := readEnvelopeFull(conn)
	return res.argv, err
}

// rateLimiter is a small token bucket for authenticated messages: even
// a process that can read the secret (same user) must not be able to
// flood the GUI with forwarded commands faster than a human launching
// the app could produce them.
type rateLimiter struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
}

const (
	rateBurst        = 20.0
	rateRefillPerSec = 2.0
)

func newRateLimiter() *rateLimiter {
	return &rateLimiter{tokens: rateBurst, last: time.Now()}
}

func (l *rateLimiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.tokens += now.Sub(l.last).Seconds() * rateRefillPerSec
	if l.tokens > rateBurst {
		l.tokens = rateBurst
	}
	l.last = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

// serveListener accepts forwarded-argv connections until stopCh closes.
// Concurrency is bounded, authenticated dispatch is rate-limited, and a
// persistent accept error backs off instead of spinning a CPU core
// logging the same failure (audit5 Low: accept-loop spin).
// The rate limit and handshake concurrency bound are process-wide,
// not per listener: the GUI listens on up to three pipe names, and
// a per-pipe limiter let a flooder multiply both bounds by the
// number of pipes (audit6 Medium).
var (
	sharedLimiter = newRateLimiter()
	sharedConnSem = make(chan struct{}, maxConcurrentConns)
)

func serveListener(l net.Listener, handler func(argv []string) bool, stopCh <-chan struct{}, isClosed func(error) bool) {
	limiter := sharedLimiter
	sem := sharedConnSem
	backoff := 10 * time.Millisecond
	for {
		c, err := l.Accept()
		if err != nil {
			select {
			case <-stopCh:
				return
			default:
			}
			if isClosed != nil && isClosed(err) {
				return
			}
			log.Printf("ipc accept: %v (retrying in %s)", err, backoff)
			select {
			case <-stopCh:
				return
			case <-time.After(backoff):
			}
			if backoff < time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = 10 * time.Millisecond
		select {
		case sem <- struct{}{}:
		default:
			// Too many handshakes in flight: refuse rather than queue
			// unbounded goroutines behind a flood.
			_ = c.Close()
			continue
		}
		go func(conn net.Conn) {
			defer func() { <-sem }()
			handleConn(conn, handler, limiter)
		}(c)
	}
}

func handleConn(conn net.Conn, handler func(argv []string) bool, limiter *rateLimiter) {
	ackSent := false
	defer func() {
		if r := recover(); r != nil {
			// A panicking handler used to leave the forwarder
			// waiting for an ACK that never came (and the
			// command's fate unknown). Answer with an error
			// envelope instead, unless the ACK already went out.
			log.Printf("ipc handler panicked: %v", r)
			if !ackSent {
				_ = writeLine(conn, ArgsEnvelope{Error: "internal error handling the command"})
			}
		}
	}()
	defer conn.Close()
	res, err := readEnvelopeFull(conn)
	if err != nil {
		log.Printf("ipc read: %v", err)
		return
	}
	if limiter != nil && !limiter.allow() {
		_ = writeLine(conn, ArgsEnvelope{Error: "rate limited; try again in a moment"})
		return
	}
	if handler == nil || !handler(res.argv) {
		_ = writeLine(conn, ArgsEnvelope{Error: "command queue is full; try again in a moment"})
		return
	}
	ackSent = true
	_ = writeLine(conn, ArgsEnvelope{
		Ack:      true,
		AckProof: ackProofFor(res.secret, res.nonce, res.argv),
	})
}

// forwardToPaths forwards argv to the first pipe path that completes the
// handshake, retrying dial failures until the deadline: the singleton is
// taken before the GUI starts listening, so a second launch can race the
// pipe appearing (the Unix socket path already retried; Windows did not,
// and the forwarded command was simply lost). A path that connected but
// failed the handshake is not retried - argv was never sent, so trying
// the next path (a legacy GUI) is safe, but re-dialling the same
// squatter/old build only repeats the failure. A failure after argv was
// sent is never retried anywhere: it may already have been dispatched.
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
			var sent *argvSentError
			if errors.As(err, &sent) {
				return err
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
