package tray

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// A malformed-but-recoverable Tray_Users.json used to deadlock: LoadUsers
// held trayUsersMu while the recovery path saved through saveUsers, which
// locked the same mutex again.
func TestLoadUsersRecoversMalformedFileWithoutDeadlock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Tray_Users.json")
	testTrayUsersPath = path
	t.Cleanup(func() { testTrayUsersPath = "" })
	malformed := `{"Steam":[{"Name":"Main","Arg":"+s:76561197960287930"},]}`
	if err := os.WriteFile(path, []byte(malformed), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		users, err := LoadUsers()
		if err == nil && len(users["Steam"]) != 1 {
			err = errors.New("recovered users mismatch")
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("LoadUsers deadlocked on a malformed-but-recoverable file")
	}
	users, err := LoadUsers()
	if err != nil || len(users["Steam"]) != 1 || users["Steam"][0].Name != "Main" {
		t.Fatalf("after recovery: %v, %v", users, err)
	}
}

// Concurrent writers each do a read-modify-write; none may be lost to a
// stale snapshot overwriting a fresher one.
func TestConcurrentAddUserKeepsEveryAccount(t *testing.T) {
	testTrayUsersPath = filepath.Join(t.TempDir(), "Tray_Users.json")
	t.Cleanup(func() { testTrayUsersPath = "" })
	ids := []string{
		"76561197960287930", "76561197960287931", "76561197960287932",
		"76561197960287933", "76561197960287934", "76561197960287935",
		"76561197960287936", "76561197960287937",
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if err := AddUser("Steam", "+s:"+id, id, len(ids)); err != nil {
				t.Error(err)
			}
		}(id)
	}
	wg.Wait()
	users, err := LoadUsers()
	if err != nil {
		t.Fatal(err)
	}
	if len(users["Steam"]) != len(ids) {
		t.Fatalf("kept %d of %d accounts: %v", len(users["Steam"]), len(ids), users["Steam"])
	}
}

// Registration and invocation race across goroutines in the real app
// (startup registers, the unlock hook invokes); -race is the assertion.
func TestMenuRefreshConcurrentRegisterAndInvoke(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				SetMenuRefresh(func() {})
				RefreshMenuIfSet()
			}
		}()
	}
	wg.Wait()
	SetMenuRefresh(nil)
}
