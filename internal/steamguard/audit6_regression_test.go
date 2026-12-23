package steamguard

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"XinSteamSwitcher/internal/accounttags"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/steam"
	"XinSteamSwitcher/internal/steamguard/confirmationapi"
	"XinSteamSwitcher/internal/steamguard/gcpd"
)

// Audit 6 Low: factor metadata (labels, kinds, combinations) was
// readable with the app locked - ListVaultFactors was the one factor
// binding with no gate. It refuses while locked now; the vault may
// still be locked, which the backup prompts rely on.
func TestListVaultFactorsRefusedWhileAppLocked(t *testing.T) {
	service, _ := setupQRService(t)
	if _, err := service.ListVaultFactors(); err != nil {
		t.Fatalf("unlocked ListVaultFactors: %v", err)
	}
	const appPassword = "audit6 factors app password"
	if err := security.SetAppPassword(appPassword); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = security.Lock() })
	if err := security.Lock(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListVaultFactors(); err == nil {
		t.Fatal("factor metadata returned while the app was locked")
	}
}

// Audit 6 Low: CopyCode re-checked only the app gate inside
// clipboardMu. A vault Lock Now in the gap revoked the capability and
// cleared the clipboard while the app stayed unlocked, and the write
// then put a live code back behind the vault lock.
func TestCopyCodeQueuedBehindVaultLockDoesNotWriteClipboard(t *testing.T) {
	service, grant := setupQRService(t)
	clipboard := &recordingClipboard{}
	service.clipboard = clipboard

	service.clipboardMu.Lock()
	done := make(chan error, 1)
	go func() { done <- service.CopyCode(qrTestAccountID, grant.Capability) }()
	time.Sleep(100 * time.Millisecond)
	locked := make(chan error, 1)
	go func() { locked <- service.LockNow() }()
	time.Sleep(100 * time.Millisecond)
	service.clipboardMu.Unlock()

	if err := <-locked; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("CopyCode succeeded after vault Lock Now")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CopyCode never finished")
	}
	if clipboard.copies.Load() != 0 {
		t.Fatal("code was written to the clipboard after the vault lock cleared it")
	}
}

// Audit 6 Low: icon Prune/Clear deleted every file in the cache folder
// the open list did not refer to, including files this cache never
// wrote. Only icon-shaped names are deleted now.
func TestConfirmationIconPruneSparesForeignFiles(t *testing.T) {
	dir := t.TempDir()
	cache := &confirmationIconCache{dir: dir}
	foreign := filepath.Join(dir, "keep-me.txt")
	staleIcon := filepath.Join(dir, "dddddddddddddddddddddd.png")
	for _, path := range []string{foreign, staleIcon} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	cache.Prune(nil)
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("foreign file pruned: %v", err)
	}
	if _, err := os.Stat(staleIcon); !os.IsNotExist(err) {
		t.Fatalf("stale icon kept: %v", err)
	}
	cache.Clear()
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("foreign file cleared: %v", err)
	}
}

// Audit 6 Low: the CS2 tag sync checked the account was still in the
// vault, released the lock, then wrote the tag - a Forget in between
// left an orphan managed tag no sweep would revisit. The check and
// write are under s.mu now, and an absent account is never tagged.
func TestSyncCooldownTagNeverTagsAbsentAccount(t *testing.T) {
	service, _ := setupQRService(t)
	const absent = "76561198000000099"
	service.syncCooldownTag(absent, gcpd.Result{HasCooldown: true, Permanent: true})
	service.syncPrimeTags(absent, PrimeStatePrime, true)
	tagged, err := accounttags.BuildAccountTagMap(steam.PlatformKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(tagged[absent]) != 0 {
		t.Fatalf("absent account tagged: %#v", tagged[absent])
	}
}

// Audit 6 Low: a queued Decide carried credentials captured before
// queueing. After a session rotation while it queued, it must not be
// sent with the stale snapshot.
func TestQueuedDecideNotSentWithStaleCredentialsAfterRotation(t *testing.T) {
	service, _ := setupQRService(t)
	client := &blockingDecisionClient{entered: make(chan struct{}), release: make(chan struct{})}
	service.confirmationClient = client
	token := issueConfirmationCapability(t, service)
	service.confirmationWindowMu.Lock()
	service.confirmationRows = map[string]confirmationapi.Confirmation{
		"handle-a": {},
		"handle-b": {},
	}
	service.confirmationWindowMu.Unlock()

	first := make(chan error, 1)
	go func() {
		_, err := service.DecideConfirmation("handle-a", "accept", token)
		first <- err
	}()
	<-client.entered
	second := make(chan error, 1)
	go func() {
		_, err := service.DecideConfirmation("handle-b", "accept", token)
		second <- err
	}()
	time.Sleep(100 * time.Millisecond)

	// Rotate the stored session while the second decision queues.
	service.mu.Lock()
	err := updateRecordSession(service.vault, 76561198000000000, nil, []byte("mobile-access-token-0002"), nil)
	service.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	close(client.release)
	<-first
	select {
	case <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("queued decision never finished")
	}
	client.mu.Lock()
	tokens := append([]string(nil), client.tokens...)
	client.mu.Unlock()
	// Either refused outright (generation rotated) or sent with the
	// fresh token - never with the pre-queue snapshot.
	if len(tokens) == 2 && tokens[1] != "mobile-access-token-0002" {
		t.Fatalf("queued decision sent with stale credentials %q", tokens[1])
	}
	if len(tokens) > 2 {
		t.Fatalf("Steam received %d decisions, want at most 2", len(tokens))
	}
}
