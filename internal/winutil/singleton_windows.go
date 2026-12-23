//go:build windows

package winutil

import (
	"errors"
	"log"
	"os/user"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// singletonSecurityAttributes builds a DACL granting the user SID (and
// SYSTEM) full mutex access. With the default DACL, a mutex created by
// an elevated first instance is owned by Administrators and an
// unelevated second launch by the same user can be denied opening it -
// which read as "no instance running" and let two GUIs race the vault
// (audit5 Medium: per-session vs per-user, elevated/unelevated).
func singletonSecurityAttributes(sid string) *windows.SecurityAttributes {
	if sid == "" {
		return nil
	}
	sddl := "D:P(A;;0x1F0001;;;SY)(A;;0x1F0001;;;" + sid + ")"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
}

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
	sa := singletonSecurityAttributes(sid)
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
		h, err := windows.CreateMutex(sa, false, name)
		if err != nil {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
				releaseAll()
				return nil, true, nil
			}
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				// Access denied can also mean the mutex exists but its
				// DACL (created by an older/elevated build) denies us:
				// probe with OpenMutex before concluding anything.
				if probe, probeErr := windows.OpenMutex(windows.SYNCHRONIZE, false, name); probeErr == nil {
					_ = windows.CloseHandle(probe)
					releaseAll()
					return nil, true, nil
				}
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
