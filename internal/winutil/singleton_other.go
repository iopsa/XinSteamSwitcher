//go:build !windows

package winutil

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// TryAcquireSingleton takes a per-user advisory file lock so a second
// launch forwards its argv to the running GUI (internal/ipc) instead of
// starting a second instance against the same Steam install and vault.
// The lock is released by the OS if the process dies, so a crash never
// leaves a stale lock behind.
func TryAcquireSingleton() (release func(), alreadyRunning bool, err error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, false, err
	}
	dir := filepath.Join(cache, "XinSteamSwitcher")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "singleton.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, true, nil
		}
		return nil, false, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			_ = f.Close()
		})
	}, false, nil
}
