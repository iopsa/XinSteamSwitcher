//go:build !windows

package ipc

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"XinSteamSwitcher/internal/crashlog"
)

// PipePath is unused on non-Windows builds; the socket path is resolved
// per user by socketPath.
const PipePath = ""

// socketPath is the per-user Unix socket the running GUI listens on. The
// cache dir keeps the path short (sun_path is ~108 bytes) and per-user.
func socketPath() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "XinSteamSwitcher")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "ipc.sock"), nil
}

// ForwardArgs connects to the running instance and forwards raw
// command-line args.
func ForwardArgs(argv []string) error {
	path, err := socketPath()
	if err != nil {
		return err
	}
	// The singleton lock is taken before the GUI starts listening, so a
	// second launch can race the socket appearing; retry briefly.
	var conn net.Conn
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err = net.DialTimeout("unix", path, time.Second)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("ipc dial: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer conn.Close()
	return writeEnvelope(conn, argv)
}

// StartGUIServer listens for forwarded argv until the returned stop is
// called. The caller holds the single-instance lock, so a socket file
// left by a crashed instance is safe to replace.
func StartGUIServer(handler func(argv []string)) (func(), error) {
	path, err := socketPath()
	if err != nil {
		return nil, err
	}
	if _, err := loadOrCreateSecret(); err != nil {
		return nil, fmt.Errorf("ipc secret: %w", err)
	}
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return nil, err
	}
	stopCh := make(chan struct{})
	go func() {
		defer crashlog.Capture()
		for {
			c, err := l.Accept()
			if err != nil {
				select {
				case <-stopCh:
					return
				default:
				}
				if errors.Is(err, net.ErrClosed) {
					return
				}
				log.Printf("ipc accept: %v", err)
				continue
			}
			go func(conn net.Conn) {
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
			}(c)
		}
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			close(stopCh)
			_ = l.Close()
			_ = os.Remove(path)
		})
	}
	return stop, nil
}
