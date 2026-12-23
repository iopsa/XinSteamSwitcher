package ipc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// High6 oracle reproduction: with the old scheme the server proof was
// HMAC(secret, nonce) and the client proof HMAC(secret, "client:"+nonce),
// so challenging with the crafted nonce "client:"+N minted a valid
// client proof for N without knowing the secret. Domain-separated
// labels must make that proof useless.
func TestServerProofCannotBeUsedAsClientProof(t *testing.T) {
	setTestConfigDir(t)
	if _, err := loadOrCreateSecret(); err != nil {
		t.Fatal(err)
	}
	targetNonce := make([]byte, 32)
	for i := range targetNonce {
		targetNonce[i] = byte(i + 1)
	}
	// Attacker connection 1: crafted challenge, collect the server proof.
	crafted := append([]byte("client:"), targetNonce...)
	client, server := net.Pipe()
	go handleConn(server, func(argv []string) bool { return true }, newRateLimiter())
	enc := json.NewEncoder(client)
	dec := json.NewDecoder(client)
	if err := enc.Encode(ArgsEnvelope{Challenge: hex.EncodeToString(crafted)}); err != nil {
		t.Fatal(err)
	}
	var reply ArgsEnvelope
	if err := dec.Decode(&reply); err != nil {
		t.Fatal(err)
	}
	oracleProof := reply.Proof
	_ = client.Close()

	// Attacker connection 2: present the oracle proof as the client
	// proof for the target nonce. It must be rejected.
	client2, server2 := net.Pipe()
	dispatched := make(chan []string, 1)
	go handleConn(server2, func(argv []string) bool {
		dispatched <- argv
		return true
	}, newRateLimiter())
	enc2 := json.NewEncoder(client2)
	dec2 := json.NewDecoder(client2)
	if err := enc2.Encode(ArgsEnvelope{Challenge: hex.EncodeToString(targetNonce)}); err != nil {
		t.Fatal(err)
	}
	if err := dec2.Decode(&reply); err != nil {
		t.Fatal(err)
	}
	if err := enc2.Encode(ArgsEnvelope{
		Argv:        []string{"+s:76561198000000000"},
		ClientProof: oracleProof,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case argv := <-dispatched:
		t.Fatalf("oracle-minted client proof dispatched argv %v", argv)
	case <-time.After(300 * time.Millisecond):
	}
	_ = client2.Close()

	// The three proof roles are pairwise distinct for the same nonce.
	secret := []byte("01234567890123456789012345678901")
	proofs := map[string]bool{
		proofFor(secret, targetNonce):                       true,
		clientProofFor(secret, targetNonce):                 true,
		ackProofFor(secret, targetNonce, []string{"-tray"}): true,
	}
	if len(proofs) != 3 {
		t.Fatal("proof roles are not domain-separated")
	}
	if proofFor(secret, crafted) == clientProofFor(secret, targetNonce) {
		t.Fatal("crafted-nonce server proof equals client proof")
	}
}

// A command the GUI refuses (full queue) is reported to the forwarder
// via the ACK instead of silently vanishing.
func TestWriteEnvelopeReportsRejectedCommand(t *testing.T) {
	setTestConfigDir(t)
	if _, err := loadOrCreateSecret(); err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	go handleConn(server, func(argv []string) bool { return false }, newRateLimiter())
	if err := writeEnvelope(client, []string{"-tray"}); err == nil {
		t.Fatal("rejected command reported as success")
	}
	_ = client.Close()
}

func TestRateLimiterBoundsFlood(t *testing.T) {
	l := newRateLimiter()
	allowed := 0
	for i := 0; i < 100; i++ {
		if l.allow() {
			allowed++
		}
	}
	if allowed != int(rateBurst) {
		t.Fatalf("allowed %d immediate messages, want burst %v", allowed, rateBurst)
	}
}

type failingListener struct{ accepts atomic.Int64 }

func (l *failingListener) Accept() (net.Conn, error) {
	l.accepts.Add(1)
	return nil, errors.New("boom")
}
func (l *failingListener) Close() error   { return nil }
func (l *failingListener) Addr() net.Addr { return nil }

// A persistent accept error must back off, not spin.
func TestServeListenerBacksOffOnAcceptError(t *testing.T) {
	l := &failingListener{}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		serveListener(l, func(argv []string) bool { return true }, stop, nil)
		close(done)
	}()
	time.Sleep(350 * time.Millisecond)
	close(stop)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveListener did not stop")
	}
	if n := l.accepts.Load(); n > 20 {
		t.Fatalf("accept loop spun: %d accepts in 350ms", n)
	}
}
