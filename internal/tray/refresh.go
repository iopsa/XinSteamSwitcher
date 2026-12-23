package tray

import "sync"

// menuRefresh is registered once at startup and invoked from whichever
// goroutine changed the account list (unlock hook, swap, settings save), so
// the registration and every read go through the mutex. The callback itself
// runs outside the lock: it rebuilds the menu, which reads the MRU file and
// can trigger a further refresh.
var (
	menuRefreshMu sync.RWMutex
	menuRefresh   func()
)

func SetMenuRefresh(fn func()) {
	menuRefreshMu.Lock()
	menuRefresh = fn
	menuRefreshMu.Unlock()
}

// RefreshMenuIfSet rebuilds the tray menu if a manager registered one.
//
// It must not wrap the call in application.InvokeSync: the registered
// refresh (Manager.RefreshMenu) already guards on the systray existing and
// InvokeSyncs the rebuild itself. An outer InvokeSync deadlocks startup —
// SyncTrayKnownAccounts runs before wailsApp.Run(), when the main thread is
// not pumping yet, so the sync dispatch waits forever and neither the
// window nor the tray ever appears (v0.1.2 regression).
func RefreshMenuIfSet() {
	menuRefreshMu.RLock()
	fn := menuRefresh
	menuRefreshMu.RUnlock()
	if fn == nil {
		return
	}
	fn()
}
