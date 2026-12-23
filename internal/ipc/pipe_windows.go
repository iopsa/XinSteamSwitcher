//go:build windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"XinSteamSwitcher/internal/crashlog"

	"github.com/Microsoft/go-winio"
)

// PipePath is the Windows named pipe used for forwarding argv to the running
// GUI. LegacyPipePath is the pre-rename pipe: the GUI listens on both and
// forwarding tries both, so a shortcut reaching a new process still lands
// in a running legacy GUI (and vice versa) instead of starting a
// second instance against the same Steam/vault.
const (
	PipePath       = `\\.\pipe\XinSteamSwitcher`
	LegacyPipePath = `\\.\pipe\TcNo-Acc-Switcher`
)

// ForwardArgs connects to the running instance and forwards raw command-line args.
func ForwardArgs(argv []string) error {
	var lastErr error
	// The running GUI may predate the rename and listen on the legacy
	// pipe. A handshake failure on one pipe (squatter, old build) is
	// safe to retry on the other: argv is only sent after the server
	// proves it holds the per-user secret.
	for _, path := range []string{PipePath, LegacyPipePath} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		conn, err := winio.DialPipeContext(ctx, path)
		cancel()
		if err != nil {
			lastErr = fmt.Errorf("pipe dial: %w", err)
			continue
		}
		err = writeEnvelope(conn, argv)
		_ = conn.Close()
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

// StartGUIServer listens for forwarded argv until the returned stop is
// called. It listens on the legacy pipe too; failing to claim that one (a
// pre-rename GUI still running) is logged, not fatal.
func StartGUIServer(handler func(argv []string)) (func(), error) {
	// Owner + SYSTEM only: with the default descriptor any local user
	// could connect and feed the GUI arbitrary argv (account switches
	// included). A second launch by the same user, elevated or not,
	// still matches the owner ACE.
	if _, err := loadOrCreateSecret(); err != nil {
		return nil, fmt.Errorf("ipc secret: %w", err)
	}
	cfg := &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;OW)(A;;GA;;;SY)",
		InputBufferSize:    maxMessageBytes,
		OutputBufferSize:   maxMessageBytes,
	}
	l, err := winio.ListenPipe(PipePath, cfg)
	if err != nil {
		return nil, err
	}
	listeners := []net.Listener{l}
	if legacy, err := winio.ListenPipe(LegacyPipePath, cfg); err != nil {
		log.Printf("ipc legacy pipe listen: %v", err)
	} else {
		listeners = append(listeners, legacy)
	}
	stopCh := make(chan struct{})
	for _, listener := range listeners {
		go func(l net.Listener) {
			defer crashlog.Capture()
			for {
				c, err := l.Accept()
				if err != nil {
					if isClosedPipeErr(err) {
						return
					}
					select {
					case <-stopCh:
						return
					default:
					}
					log.Printf("ipc accept: %v", err)
					continue
				}
				go handleConn(c, handler)
			}
		}(listener)
	}
	stop := func() {
		select {
		case <-stopCh:
			return
		default:
			close(stopCh)
		}
		for _, listener := range listeners {
			_ = listener.Close()
		}
	}
	return stop, nil
}

func handleConn(conn net.Conn, handler func(argv []string)) {
	defer crashlog.Capture()
	defer conn.Close()
	argv, err := readEnvelope(conn)
	if err != nil {
		log.Printf("ipc read: %v", err)
		return
	}
	if handler != nil {
		handler(argv)
	}
}

func isClosedPipeErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		if errors.Is(opErr.Err, net.ErrClosed) || errors.Is(opErr.Err, io.EOF) {
			return true
		}
	}
	return false
}
