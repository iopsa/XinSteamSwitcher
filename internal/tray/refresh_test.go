package tray

import "testing"

// Regression pin for the v0.1.2 startup hang: RefreshMenuIfSet is called
// from SyncTrayKnownAccounts before wailsApp.Run(), so it must invoke the
// registered refresh directly. Dispatching through application.InvokeSync
// there blocks forever (main thread not pumping yet) and the window and
// tray never appear. Manager.RefreshMenu guards on the systray existing
// and does its own InvokeSync for the rebuild.
func TestRefreshMenuIfSetCallsRefreshDirectly(t *testing.T) {
	called := false
	SetMenuRefresh(func() { called = true })
	t.Cleanup(func() { SetMenuRefresh(nil) })

	RefreshMenuIfSet()

	if !called {
		t.Fatal("registered refresh was not called synchronously")
	}
}

func TestRefreshMenuIfSetWithoutRefreshIsNoop(t *testing.T) {
	SetMenuRefresh(nil)
	RefreshMenuIfSet()
}
