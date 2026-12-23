package tray

import (
	"os"
	"path/filepath"
	"testing"
)

// Audit 6 Low: SyncPlatformUsers matched tray entries by exact arg, so
// a legacy spelling (+steam:<id>) for a still-known account matched
// nothing and was dropped - the account vanished from the tray instead
// of being canonicalised. Forget already matched by account.
func TestSyncPlatformUsersCanonicalisesLegacyArg(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Tray_Users.json")
	testTrayUsersPath = path
	t.Cleanup(func() { testTrayUsersPath = "" })
	const id = "76561197960287930"
	seed := `{"Steam":[` +
		`{"Name":"Legacy","Arg":"+steam:` + id + `"},` +
		`{"Name":"Canonical","Arg":"+s:` + id + `"}` +
		`]}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SyncPlatformUsers("Steam", map[string]string{"+s:" + id: "Kept"}, 5); err != nil {
		t.Fatal(err)
	}
	users, err := LoadUsers()
	if err != nil {
		t.Fatal(err)
	}
	list := users["Steam"]
	if len(list) != 1 || list[0].Arg != "+s:"+id || list[0].Name != "Kept" {
		t.Fatalf("tray users after sync = %+v, want one canonical kept entry", list)
	}
}
