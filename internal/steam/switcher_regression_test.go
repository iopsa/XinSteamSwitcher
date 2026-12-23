package steam

import (
	"strings"
	"testing"
)

// A switch must never require stopping the Steam Client Service: that
// needs administrator rights and made unelevated switches fail with
// Access Denied after Steam had already begun shutting down. Only the
// client processes are closed; the service is left running.
func TestSteamKillNamesExcludeClientService(t *testing.T) {
	want := map[string]bool{"steam.exe": false, "steamwebhelper.exe": false, "GameOverlayUI.exe": false}
	for _, name := range steamKillNames {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(name)), "SERVICE:") {
			t.Fatalf("steamKillNames contains service target %q; switching must not stop a service", name)
		}
		if _, ok := want[name]; ok {
			want[name] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("steamKillNames is missing client process %q", name)
		}
	}
}

func TestShouldSkipMatchingAccountOnlyWhileSteamRunning(t *testing.T) {
	const id = "76561197960287930"
	if !shouldSkipMatchingAccount(id, id, true) {
		t.Fatal("active account with Steam running should be a no-op")
	}
	if shouldSkipMatchingAccount(id, id, false) {
		t.Fatal("active account with Steam closed must fall through and launch Steam")
	}
	if shouldSkipMatchingAccount("76561197960287931", id, true) {
		t.Fatal("different account must switch")
	}
	if shouldSkipMatchingAccount("", id, true) || shouldSkipMatchingAccount(id, "", true) {
		t.Fatal("empty ids must not skip")
	}
}
