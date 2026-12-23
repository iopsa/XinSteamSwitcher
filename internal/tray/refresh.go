package tray

var menuRefresh func()

func SetMenuRefresh(fn func()) {
	menuRefresh = fn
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
	if menuRefresh == nil {
		return
	}
	menuRefresh()
}
