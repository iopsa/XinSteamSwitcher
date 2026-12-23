package enrollmentflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"XinSteamSwitcher/internal/steamguard/vault"
)

// Audit 5 Medium: one account's corrupt stash blocked Resume/Start for
// every account. It now blocks only its own.
func TestCorruptStashDoesNotBlockOtherAccounts(t *testing.T) {
	root := t.TempDir()
	fastKDF := vault.KDFParams{Algorithm: "argon2id", MemoryKiB: 8 * 1024, Passes: 1, Lanes: 1, KeyBytes: 32}
	v, err := vault.Create(root, "audit5 vault password", vault.WithKDFParams(fastKDF), vault.WithRecoveryKDFParams(fastKDF))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Unlock("audit5 vault password", vault.ProcessLease); err != nil {
		t.Fatal(err)
	}
	// Corrupt stash for a different account.
	if err := os.WriteFile(filepath.Join(root, "pending-stash-76561198000009999.json"),
		[]byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := New(&lockingAPI{vault: v}, v)
	// Start for the healthy account proceeds (and stashes, because the
	// fake API locks the vault mid-Add) instead of failing on the other
	// account's corrupt stash.
	if _, err := manager.Start(context.Background(), startRequest()); !errors.Is(err, ErrPendingStashed) {
		t.Fatalf("Start beside a corrupt stash = %v, want ErrPendingStashed", err)
	}
	if err := v.Unlock("audit5 vault password", vault.ProcessLease); err != nil {
		t.Fatal(err)
	}
	status, err := manager.Resume(testSteamID)
	if err != nil {
		t.Fatalf("Resume beside a corrupt stash: %v", err)
	}
	if !status.Pending {
		t.Fatalf("resumed status = %#v", status)
	}
	// The corrupt account's own Resume is the one that fails.
	if _, err := manager.Resume(76561198000009999); err == nil {
		t.Fatal("Resume for the corrupt-stash account succeeded")
	}
	// Discarding it unblocks that account.
	if err := v.DiscardPendingStash("76561198000009999"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Resume(76561198000009999); !IsNoPending(err) {
		t.Fatalf("Resume after discard = %v, want no pending", err)
	}
}
