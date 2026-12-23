package steamguard

import (
	"path/filepath"
	"testing"

	"XinSteamSwitcher/internal/steamguard/registry"
	"XinSteamSwitcher/internal/steamguard/vault"
)

// A half-finished enrollment in a backup used to fail describeBackupRecord
// and commitBackupRecord with ErrInvalidImport, blocking the whole merge
// plan for every other account in the same backup.
func TestPendingRecordDescribesAndCommits(t *testing.T) {
	pending := []byte(`{"kind":"steamguard-enrollment-pending","version":2,"steamId":76561198000000009,"accountName":"pending_account","accessToken":""}`)
	summary, err := describeBackupRecord(pending)
	if err != nil {
		t.Fatalf("describe pending record: %v", err)
	}
	if summary.accountName != "pending_account" {
		t.Fatalf("summary = %#v", summary)
	}
	dir := filepath.Join(tempDir(t), "vault")
	v, err := vault.Create(dir, "pending merge password")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Unlock("pending merge password", vault.FixedLease); err != nil {
		t.Fatal(err)
	}
	steamID64, state, err := commitBackupRecord(v, pending)
	if err != nil {
		t.Fatalf("commit pending record: %v", err)
	}
	if steamID64 != "76561198000000009" || state != registry.StatePending {
		t.Fatalf("committed = %q, %q", steamID64, state)
	}
	records, err := v.List()
	if err != nil || len(records) != 1 || records[0].SteamID64 != steamID64 {
		t.Fatalf("vault records = %#v, %v", records, err)
	}
}

func TestUnknownRecordStillRejected(t *testing.T) {
	if _, err := describeBackupRecord([]byte(`{"kind":"from-the-future"}`)); err == nil {
		t.Fatal("unknown record kind described as readable")
	}
}
