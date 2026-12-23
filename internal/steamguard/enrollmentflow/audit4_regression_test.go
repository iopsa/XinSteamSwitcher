package enrollmentflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"XinSteamSwitcher/internal/steamguard/enrollmentapi"
	"XinSteamSwitcher/internal/steamguard/vault"
)

// lockingAPI locks the vault while AddAuthenticator is in flight, the exact
// audit-4 window: Steam has created the secret, PutRecord then refuses.
type lockingAPI struct {
	vault *vault.Vault
}

func (a *lockingAPI) AddAuthenticator(context.Context, enrollmentapi.AddRequest, time.Duration) (enrollmentapi.AddResult, error) {
	if err := a.vault.Lock(); err != nil {
		return enrollmentapi.AddResult{}, err
	}
	return enrollmentapi.AddResult{State: enrollmentapi.StateAwaitingEmail, Pending: testPending()}, nil
}
func (a *lockingAPI) FinalizeAddAuthenticator(context.Context, enrollmentapi.FinalizeRequest, time.Duration) (enrollmentapi.FinalizeResult, error) {
	return enrollmentapi.FinalizeResult{}, nil
}
func (a *lockingAPI) QueryStatus(context.Context, uint64, []byte, time.Duration) (enrollmentapi.StatusResult, error) {
	return enrollmentapi.StatusResult{}, nil
}

// Audit 4 High: the pending secret and revocation code were lost permanently
// when the vault locked between AddAuthenticator and PutRecord. They are now
// stashed first and recovered on the next unlock.
func TestEnrollmentSecretSurvivesVaultLockingMidAdd(t *testing.T) {
	root := t.TempDir()
	fastKDF := vault.KDFParams{Algorithm: "argon2id", MemoryKiB: 8 * 1024, Passes: 1, Lanes: 1, KeyBytes: 32}
	v, err := vault.Create(root, "audit4 vault password", vault.WithKDFParams(fastKDF), vault.WithRecoveryKDFParams(fastKDF))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Unlock("audit4 vault password", vault.ProcessLease); err != nil {
		t.Fatal(err)
	}
	manager := New(&lockingAPI{vault: v}, v)
	if _, err := manager.Start(context.Background(), startRequest()); !errors.Is(err, ErrPendingStashed) {
		t.Fatalf("Start with vault locking mid-Add = %v, want ErrPendingStashed", err)
	}
	// The stash is on disk and holds no plaintext secret.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	stashFound := false
	for _, entry := range entries {
		if vault.IsPendingStashName(entry.Name()) {
			stashFound = true
			data, err := os.ReadFile(filepath.Join(root, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if len(data) == 0 {
				t.Fatal("empty stash")
			}
		}
	}
	if !stashFound {
		t.Fatal("no pending stash written")
	}
	// Unlock and resume: the pending enrollment, revocation code included,
	// is recovered into the vault.
	if err := v.Unlock("audit4 vault password", vault.ProcessLease); err != nil {
		t.Fatal(err)
	}
	status, err := manager.Resume(testSteamID)
	if err != nil {
		t.Fatalf("Resume after stash recovery: %v", err)
	}
	if !status.Pending || !status.Resumed {
		t.Fatalf("resumed status = %#v", status)
	}
	view, err := manager.RevealRevocationCode(testSteamID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Code != "R12345" {
		t.Fatalf("revocation code = %q, want R12345", view.Code)
	}
	// Recovery consumed the stash.
	entries, err = os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if vault.IsPendingStashName(entry.Name()) {
			t.Fatalf("stash %s left behind after recovery", entry.Name())
		}
	}
}
