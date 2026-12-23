package filesystemservice

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/security"
)

// While the app is locked the path picker must not enumerate or probe the
// filesystem.
func TestFilesystemServiceRequiresUnlocked(t *testing.T) {
	paths.ResetForTest(t.TempDir())
	const password = "valid test password"
	if err := security.SetAppPassword(password); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = security.RemoveAppPassword(password) })
	if err := security.Lock(); err != nil {
		t.Fatal(err)
	}
	f := &Service{}
	dir := t.TempDir()
	if _, err := f.ListDir(dir); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("ListDir while locked err = %v, want ErrLocked", err)
	}
	if _, err := f.ListRoots(); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("ListRoots while locked err = %v, want ErrLocked", err)
	}
	if st := f.StatPath(dir); st.Exists {
		t.Fatalf("StatPath while locked = %+v, want not-exists", st)
	}
	if err := security.UnlockApp(password); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := f.ListDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("ListDir after unlock = %v err=%v", entries, err)
	}
	if st := f.StatPath(dir); !st.Exists || !st.IsDir {
		t.Fatalf("StatPath after unlock = %+v", st)
	}
}
