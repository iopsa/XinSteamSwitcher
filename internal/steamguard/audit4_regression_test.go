package steamguard

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/steamguard/confirmationapi"
)

// Audit 4 High: with outer encryption off, the app lock did not gate Steam
// Guard at all - RequestSensitiveView issued a capability and the vault
// password alone then opened codes, and SetFeatureEnabled/OpenFolder had no
// gate either.
func TestAppLockGatesSteamGuardBindingsWithoutOuterEncryption(t *testing.T) {
	useSettingsRoot(t)
	service := newServiceForTest()
	service.setMainContentProtectionFn = func(bool) error { return nil }
	t.Cleanup(func() { _ = security.Lock() })
	const appPassword = "audit4 app password"
	if err := security.SetAppPassword(appPassword); err != nil {
		t.Fatal(err)
	}
	// Outer encryption deliberately left off: this is the bypass shape.
	if _, err := service.Initialize("audit4 vault password", ""); err != nil {
		t.Fatal(err)
	}
	if err := security.Lock(); err != nil {
		t.Fatal(err)
	}
	if !security.AppLocked() {
		t.Fatal("app should be locked")
	}
	const steamID = "76561198000000000"
	if err := service.RequestSensitiveView(steamID, "request-audit4-locked-01"); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("RequestSensitiveView while app-locked = %v, want ErrLocked", err)
	}
	if err := service.SetFeatureEnabled(false); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("SetFeatureEnabled while app-locked = %v, want ErrLocked", err)
	}
	if settings, err := LoadSettings(); err != nil || !settings.FeatureEnabled {
		t.Fatalf("feature was disabled under app lock: %#v, %v", settings, err)
	}
	if err := service.OpenFolder(); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("OpenFolder while app-locked = %v, want ErrLocked", err)
	}
	if _, err := service.NewAddAccountAttempt(); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("NewAddAccountAttempt while app-locked = %v, want ErrLocked", err)
	}
	if err := service.SetRememberPasswordForSession(true); !errors.Is(err, security.ErrLocked) {
		t.Fatalf("SetRememberPasswordForSession while app-locked = %v, want ErrLocked", err)
	}
	// Unlocking the app restores the bindings.
	if err := security.UnlockApp(appPassword); err != nil {
		t.Fatal(err)
	}
	if err := service.SetFeatureEnabled(true); err != nil {
		t.Fatalf("SetFeatureEnabled after unlock: %v", err)
	}
}

// blockingDecisionClient blocks inside Decide until released, recording
// whether its context was cancelled meanwhile.
type blockingDecisionClient struct {
	entered   chan struct{}
	release   chan struct{}
	mu        sync.Mutex
	cancelled []bool
	calls     int
	tokens    []string
}

func (c *blockingDecisionClient) Decide(ctx context.Context, creds confirmationapi.Credentials, _ confirmationapi.Confirmation, _ confirmationapi.Decision) error {
	c.mu.Lock()
	c.calls++
	c.tokens = append(c.tokens, creds.AccessToken)
	first := c.calls == 1
	c.mu.Unlock()
	if first {
		close(c.entered)
		select {
		case <-c.release:
		case <-ctx.Done():
			c.mu.Lock()
			c.cancelled = append(c.cancelled, true)
			c.mu.Unlock()
			return ctx.Err()
		}
	}
	return nil
}
func (c *blockingDecisionClient) List(context.Context, confirmationapi.Credentials) ([]confirmationapi.Confirmation, error) {
	return nil, nil
}
func (c *blockingDecisionClient) FetchDetails(context.Context, confirmationapi.Credentials, confirmationapi.Confirmation) (confirmationapi.Details, error) {
	return confirmationapi.Details{}, nil
}
func (c *blockingDecisionClient) FetchItemClass(context.Context, confirmationapi.Credentials, string, string, string) (confirmationapi.ItemClass, error) {
	return confirmationapi.ItemClass{}, nil
}
func (c *blockingDecisionClient) FetchCS2GCPD(context.Context, confirmationapi.Credentials) ([]byte, error) {
	return nil, nil
}
func (c *blockingDecisionClient) FetchCS2StorePage(context.Context, confirmationapi.Credentials) ([]byte, error) {
	return nil, nil
}
func (c *blockingDecisionClient) FetchTradeOfferPrivacyPage(context.Context, confirmationapi.Credentials) ([]byte, error) {
	return nil, nil
}
func (c *blockingDecisionClient) DecideBatch(context.Context, confirmationapi.Credentials, []confirmationapi.Confirmation, confirmationapi.Decision) error {
	return nil
}
func (c *blockingDecisionClient) CloseIdleConnections() {}

// Audit 4 Medium: a second Decide cancelled the first submission, which
// Steam may or may not have acted on. Decisions now queue.
func TestSecondDecideQueuesInsteadOfCancellingFirst(t *testing.T) {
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

	first := make(chan ConfirmationDecisionResult, 1)
	go func() {
		result, err := service.DecideConfirmation("handle-a", "accept", token)
		if err != nil {
			t.Error(err)
		}
		first <- result
	}()
	<-client.entered

	second := make(chan ConfirmationDecisionResult, 1)
	go func() {
		result, err := service.DecideConfirmation("handle-b", "deny", token)
		if err != nil {
			t.Error(err)
		}
		second <- result
	}()
	// Give the second decision every chance to cancel the first.
	time.Sleep(100 * time.Millisecond)
	client.mu.Lock()
	cancelled := len(client.cancelled)
	calls := client.calls
	client.mu.Unlock()
	if cancelled != 0 || calls != 1 {
		t.Fatalf("second decision disturbed the first: cancelled=%d calls=%d", cancelled, calls)
	}
	close(client.release)
	for name, ch := range map[string]chan ConfirmationDecisionResult{"first": first, "second": second} {
		select {
		case result := <-ch:
			if result.State != "ok" {
				t.Fatalf("%s decision = %#v, want ok", name, result)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s decision never finished", name)
		}
	}
}
