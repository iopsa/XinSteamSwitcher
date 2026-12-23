//go:build windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os/user"
	"time"

	"XinSteamSwitcher/internal/crashlog"

	"github.com/Microsoft/go-winio"
)

// PipePath is the pre-per-user machine-wide pipe, kept as a fallback so
// a second launch still lands in a running older GUI. LegacyPipePath is
// the pre-rename pipe, same idea. The primary pipe is per-user (see
// pipeNameForUser).
const (
	PipePath       = `\\.\pipe\XinSteamSwitcher`
	LegacyPipePath = `\\.\pipe\TcNo-Acc-Switcher`
)

func userPipePath() string {
	if u, err := user.Current(); err == nil {
		return pipeNameForUser(u.Uid)
	}
	return PipePath
}

// ForwardArgs connects to the running instance and forwards raw
// command-line args, retrying while the GUI is still starting (the
// singleton is held before the pipe exists).
func ForwardArgs(argv []string) error {
	paths := []string{userPipePath(), PipePath, LegacyPipePath}
	return forwardToPaths(paths, func(path string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		conn, err := winio.DialPipeContext(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("pipe dial: %w", err)
		}
		return conn, nil
	}, argv, 3*time.Second, 100*time.Millisecond)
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
	l, err := winio.ListenPipe(userPipePath(), cfg)
	if err != nil {
		return nil, err
	}
	listeners := []net.Listener{l}
	// Older GUIs/second launches use the machine-wide and legacy names;
	// claim them best-effort so forwarding from an older build still
	// lands here. Another user holding one is not fatal: their pipe is
	// theirs, and this user's primary pipe above is what matters.
	for _, path := range []string{PipePath, LegacyPipePath} {
		if extra, err := winio.ListenPipe(path, cfg); err != nil {
			log.Printf("ipc pipe listen %s: %v", path, err)
		} else {
			listeners = append(listeners, extra)
		}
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
