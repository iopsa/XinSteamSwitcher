package steam

import "testing"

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
