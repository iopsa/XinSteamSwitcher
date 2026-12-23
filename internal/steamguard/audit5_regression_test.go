package steamguard

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/steamguard/confirmationapi"
)

// Audit 5 High: a Decide validated before an app lock and queued behind
// another submission was still sent to Steam once its turn came. The
// queued decision must be refused after the lock, and never reach Steam.
func TestQueuedDecideRefusedAfterAppLock(t *testing.T) {
	service, _ := setupQRService(t)
	const appPassword = "audit5 app password"
	if err := security.SetAppPassword(appPassword); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = security.Lock() })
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
	// Let the second decision validate and queue behind the first.
	time.Sleep(100 * time.Millisecond)

	if err := security.Lock(); err != nil {
		t.Fatal(err)
	}
	close(client.release)
	<-first // the in-flight submission may fail; it was already sent
	select {
	case err := <-second:
		if err == nil {
			t.Fatal("queued decision succeeded after app lock")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued decision never finished")
	}
	client.mu.Lock()
	calls := client.calls
	client.mu.Unlock()
	if calls != 1 {
		t.Fatalf("Steam received %d decisions, want only the pre-lock one", calls)
	}
}

// Audit 5 High: same queue, window closed instead of app locked. A queued
// batch must not be sent for a window that no longer exists.
func TestQueuedDecideBatchRefusedAfterWindowClose(t *testing.T) {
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
		_, err := service.DecideConfirmations([]string{"handle-b"}, "accept", token)
		second <- err
	}()
	time.Sleep(100 * time.Millisecond)

	// Window teardown: rows cleared, capability revoked.
	service.resetConfirmationSession(true)
	service.capabilities.RevokeWindow(confirmationsWindowName)
	close(client.release)
	<-first
	select {
	case err := <-second:
		if err == nil {
			t.Fatal("queued batch succeeded after window close")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued batch never finished")
	}
}

// Audit 5 High: session-browser windows stayed signed in after a lock
// because nothing called CloseAll. Lease revocation must close them.
func TestRevokeLeasesClosesSessionBrowsers(t *testing.T) {
	service, _ := setupQRService(t)
	var closed atomic.Int32
	RegisterSessionBrowserCloser(service, func() { closed.Add(1) })
	if err := service.LockNow(); err != nil {
		t.Fatal(err)
	}
	if closed.Load() != 1 {
		t.Fatalf("session browsers closed %d times, want 1", closed.Load())
	}
}

// Audit 5 High: a sensitive binding that passed the app-lock gate and
// then queued on the service mutex ran after the lock - here, returning
// a fresh backup key to a locked app.
func TestCreateVaultBackupKeyQueuedBehindLockRefused(t *testing.T) {
	service, _ := setupQRService(t)
	const appPassword = "audit5 backup app password"
	if err := security.SetAppPassword(appPassword); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = security.Lock() })

	// Hold the service mutex so the binding queues after passing its
	// entry gate, exactly like queueing behind a long operation.
	service.mu.Lock()
	type outcome struct {
		code string
		err  error
	}
	done := make(chan outcome, 1)
	go func() {
		code, err := service.CreateVaultBackupKey(qrTestPassword)
		done <- outcome{code, err}
	}()
	time.Sleep(100 * time.Millisecond)

	locked := make(chan error, 1)
	go func() { locked <- security.Lock() }()
	// The lock clears the master key, then blocks revoking leases on
	// the mutex we hold. Give it time to reach that point.
	time.Sleep(100 * time.Millisecond)
	service.mu.Unlock()

	if err := <-locked; err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.err == nil || result.code != "" {
			t.Fatalf("backup key issued after app lock: code=%q err=%v", result.code, result.err)
		}
		if !errors.Is(result.err, security.ErrLocked) {
			t.Fatalf("queued backup key error = %v, want ErrLocked", result.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued backup key call never finished")
	}
}

type recordingClipboard struct {
	copies atomic.Int32
	clears atomic.Int32
}

func (c *recordingClipboard) Copy(string, time.Duration) error {
	c.copies.Add(1)
	return nil
}
func (c *recordingClipboard) Clear() (bool, error) {
	c.clears.Add(1)
	return true, nil
}
func (c *recordingClipboard) Close() error { return nil }

// Audit 5 Low: CopyCode dropped the service mutex before writing the
// clipboard, so a lock could clear first and the code land afterwards.
func TestCopyCodeQueuedBehindLockDoesNotWriteClipboard(t *testing.T) {
	service, grant := setupQRService(t)
	const appPassword = "audit5 clipboard app password"
	if err := security.SetAppPassword(appPassword); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = security.Lock() })
	clipboard := &recordingClipboard{}
	service.clipboard = clipboard

	// Hold the clipboard mutex so CopyCode queues after authorizing,
	// then lock the app underneath it.
	service.clipboardMu.Lock()
	done := make(chan error, 1)
	go func() { done <- service.CopyCode(qrTestAccountID, grant.Capability) }()
	time.Sleep(100 * time.Millisecond)
	locked := make(chan error, 1)
	go func() { locked <- security.Lock() }()
	time.Sleep(100 * time.Millisecond)
	service.clipboardMu.Unlock()

	if err := <-locked; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("CopyCode succeeded after app lock")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CopyCode never finished")
	}
	if clipboard.copies.Load() != 0 {
		t.Fatal("code was written to the clipboard after the lock cleared it")
	}
}

// Audit 5 Low: Prune deleted an icon that had only just landed (a detail
// fetch racing the refresh's keep list). Fresh files get a grace period;
// stale unreferenced ones still go.
func TestConfirmationIconPruneSparesFreshFiles(t *testing.T) {
	dir := t.TempDir()
	cache := &confirmationIconCache{dir: dir}
	fresh := filepath.Join(dir, "aaaaaaaaaaaaaaaaaaaaaa.png")
	stale := filepath.Join(dir, "bbbbbbbbbbbbbbbbbbbbbb.png")
	kept := filepath.Join(dir, "cccccccccccccccccccccc.png")
	for _, path := range []string{fresh, stale, kept} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}
	cache.Prune([]string{"/img/confirmations/cccccccccccccccccccccc.png"})
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh icon pruned: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale icon kept: %v", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("referenced icon pruned: %v", err)
	}
}
