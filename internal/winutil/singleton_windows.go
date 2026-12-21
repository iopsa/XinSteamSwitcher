//go:build windows

package winutil

import (
	"sync"

	"golang.org/x/sys/windows"
)

// The legacy mutex name is held alongside the new one so a pre-rename
// TcNo Account Switcher process and XinSteamSwitcher can never run at the
// same time against the same Steam install and Steam Guard vault.
var singletonMutexNames = []string{"XinSteamSwitcher-Singleton", "TcNo-Acc-Switcher-Singleton"}

// TryAcquireSingleton creates the global mutexes; returns release func if
// this process was first. If another instance holds either mutex, returns
// alreadyRunning=true and release=nil.
func TryAcquireSingleton() (release func(), alreadyRunning bool, err error) {
	var handles []windows.Handle
	releaseAll := func() {
		for _, h := range handles {
			_ = windows.ReleaseMutex(h)
			_ = windows.CloseHandle(h)
		}
	}
	for _, mutexName := range singletonMutexNames {
		name, err := windows.UTF16PtrFromString(mutexName)
		if err != nil {
			releaseAll()
			return nil, false, err
		}
		h, err := windows.CreateMutex(nil, false, name)
		if err != nil {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			releaseAll()
			if err == windows.ERROR_ALREADY_EXISTS {
				return nil, true, nil
			}
			return nil, false, err
		}
		handles = append(handles, h)
	}
	var once sync.Once
	return func() { once.Do(releaseAll) }, false, nil
}
