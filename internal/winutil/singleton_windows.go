//go:build windows

package winutil

import (
	"errors"
	"log"
	"os/user"
	"sync"

	"golang.org/x/sys/windows"
)

// TryAcquireSingleton creates the singleton mutexes (see
// singletonMutexSpecs); returns a release func if this process was
// first. If another instance holds any of them, returns
// alreadyRunning=true and release=nil. The legacy name is held alongside
// the new one so a pre-rename TcNo Account Switcher process and
// XinSteamSwitcher can never run at the same time against the same Steam
// install and Steam Guard vault.
func TryAcquireSingleton() (release func(), alreadyRunning bool, err error) {
	sid := ""
	if u, uErr := user.Current(); uErr == nil {
		sid = u.Uid
	}
	var handles []windows.Handle
	releaseAll := func() {
		for _, h := range handles {
			_ = windows.ReleaseMutex(h)
			_ = windows.CloseHandle(h)
		}
	}
	for _, spec := range singletonMutexSpecs(sid) {
		name, err := windows.UTF16PtrFromString(spec.name)
		if err != nil {
			releaseAll()
			return nil, false, err
		}
		h, err := windows.CreateMutex(nil, false, name)
		if err != nil {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
				releaseAll()
				return nil, true, nil
			}
			if spec.global && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				// Standard users may be denied creating Global\
				// objects (SeCreateGlobalPrivilege). The name carries
				// this user's SID, so an existing object would be
				// this user's own and openable; access denied here
				// means creation was refused, not that an instance
				// is running. Fall back to the per-session names.
				log.Printf("singleton: global mutex unavailable, using per-session names: %v", err)
				continue
			}
			releaseAll()
			return nil, false, err
		}
		handles = append(handles, h)
	}
	var once sync.Once
	return func() { once.Do(releaseAll) }, false, nil
}
