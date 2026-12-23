package tray

import (
	"os"
	"path/filepath"
	"testing"
)

// Audit 5 Low: Forget removed only the canonical +s:<id> tray entry; a
// legacy spelling (+steam:<id>, +s:<id>:<persona>) survived and kept
// offering the forgotten account.
func TestRemoveUserDropsLegacyArgSpellings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Tray_Users.json")
	testTrayUsersPath = path
	t.Cleanup(func() { testTrayUsersPath = "" })
	const forgotten = "76561197960287930"
	const kept = "76561197960287931"
	seed := `{"Steam":[` +
		`{"Name":"Legacy","Arg":"+steam:` + forgotten + `"},` +
		`{"Name":"Persona","Arg":"+s:` + forgotten + `:1"},` +
		`{"Name":"Canonical","Arg":"+s:` + forgotten + `"},` +
		`{"Name":"Kept","Arg":"+s:` + kept + `"}` +
		`]}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RemoveUser("Steam", "+s:"+forgotten); err != nil {
		t.Fatal(err)
	}
	users, err := LoadUsers()
	if err != nil {
		t.Fatal(err)
	}
	list := users["Steam"]
	if len(list) != 1 || list[0].Arg != "+s:"+kept {
		t.Fatalf("tray users after forget = %+v, want only the kept account", list)
	}
}
