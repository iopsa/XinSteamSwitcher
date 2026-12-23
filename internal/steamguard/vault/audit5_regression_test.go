package vault

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Audit 5 Medium: one corrupt stash blocked recovery for every account,
// because failures came back as one joined error. Failures are now
// attributed per account and other accounts still recover.
func TestCorruptStashIsolatedPerAccount(t *testing.T) {
	v := newUnlocked(t)
	const goodID = "76561198000000001"
	const badID = "76561198000000002"

	stash, err := v.PreparePendingStash(goodID)
	if err != nil {
		t.Fatal(err)
	}
	if err := stash.Store([]byte(`{"pending":true}`)); err != nil {
		t.Fatal(err)
	}
	// A corrupt stash for another account.
	if err := os.WriteFile(filepath.Join(v.root, pendingStashPrefix+badID+pendingStashSuffix),
		[]byte("not json at all"), 0o600); err != nil {
		t.Fatal(err)
	}

	records, failures, err := v.RecoverPendingStashes()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].SteamID64 != goodID {
		t.Fatalf("records = %+v, want the good account's stash", records)
	}
	wipe(records[0].Plaintext)
	if len(failures) != 1 || failures[0].SteamID64 != badID {
		t.Fatalf("failures = %+v, want one attributed to the corrupt account", failures)
	}
	// The corrupt stash is left in place for the user's explicit discard.
	if exists, hasPayload := v.HasPendingStash(badID); !exists || !hasPayload {
		t.Fatalf("corrupt stash state = %v/%v, want present with payload", exists, hasPayload)
	}
	if err := v.DiscardPendingStash(badID); err != nil {
		t.Fatal(err)
	}
	if exists, _ := v.HasPendingStash(badID); exists {
		t.Fatal("discarded stash still present")
	}
}

// Audit 5 Medium: preparing a new stash overwrote one already holding a
// payload - the only copy of that secret.
func TestPreparePendingStashRefusesToOverwritePayload(t *testing.T) {
	v := newUnlocked(t)
	const id = "76561198000000003"
	stash, err := v.PreparePendingStash(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := stash.Store([]byte(`{"pending":true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := v.PreparePendingStash(id); !errors.Is(err, ErrPendingStashExists) {
		t.Fatalf("second prepare = %v, want ErrPendingStashExists", err)
	}
	records, failures, err := v.RecoverPendingStashes()
	if err != nil || len(failures) != 0 || len(records) != 1 {
		t.Fatalf("recover = %d records, %v failures, %v", len(records), failures, err)
	}
	wipe(records[0].Plaintext)
}

// Audit 5 Medium: the stash bypassed outer encryption - sealed under the
// vault key alone while every record beside it needed the app password
// too. With outer on, the stash seal now needs both keys.
func TestPendingStashSealedWithOuterKey(t *testing.T) {
	v := newUnlocked(t)
	outerKey := bytes.Repeat([]byte{0x42}, keyBytes)
	if err := v.EnableOuter(outerKey); err != nil {
		t.Fatal(err)
	}
	const id = "76561198000000004"
	stash, err := v.PreparePendingStash(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := stash.Store([]byte(`{"pending":true}`)); err != nil {
		t.Fatal(err)
	}
	file, err := readPendingStashFile(v.pendingStashPath(id))
	if err != nil {
		t.Fatal(err)
	}
	if file.Version != pendingStashVersion || !file.Outer || file.CreatedAt == 0 {
		t.Fatalf("stash file = %+v, want v2 outer-sealed with timestamp", file)
	}
	records, failures, err := v.RecoverPendingStashes()
	if err != nil || len(failures) != 0 || len(records) != 1 {
		t.Fatalf("recover with outer = %d records, %v failures, %v", len(records), failures, err)
	}
	wipe(records[0].Plaintext)

	// Disabling outer afterwards must not silently make the stash
	// openable with the vault key alone: it reports unrecoverable for
	// its account instead.
	if err := v.DisableOuter(outerKey); err != nil {
		t.Fatal(err)
	}
	records, failures, err = v.RecoverPendingStashes()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 || len(failures) != 1 || failures[0].SteamID64 != id {
		t.Fatalf("recover without outer = %d records, %+v failures", len(records), failures)
	}
}

// Audit 5 Medium: a session refresh derived from a record an import had
// since replaced overwrote the import. CAS skips the stale update and
// still commits the rest of the batch in one generation.
func TestPutRecordsIfUnchangedSkipsReplacedRecord(t *testing.T) {
	v := newUnlocked(t)
	const replacedID = "76561198000000005"
	const keptID = "76561198000000006"
	original := []byte(`{"session":"old"}`)
	if _, err := v.PutRecord(replacedID, original); err != nil {
		t.Fatal(err)
	}
	if _, err := v.PutRecord(keptID, original); err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256(original)

	// The import lands while the refresh is in flight.
	imported := []byte(`{"session":"imported","secret":"new"}`)
	if _, err := v.PutRecord(replacedID, imported); err != nil {
		t.Fatal(err)
	}

	skipped, err := v.PutRecordsIfUnchanged([]RecordUpdate{
		{SteamID64: replacedID, Plaintext: []byte(`{"session":"renewed"}`), ExpectedSHA256: &expected},
		{SteamID64: keptID, Plaintext: []byte(`{"session":"renewed"}`), ExpectedSHA256: &expected},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || skipped[0] != replacedID {
		t.Fatalf("skipped = %v, want [%s]", skipped, replacedID)
	}
	if got := recordFor(t, v, replacedID); !bytes.Equal(got, imported) {
		t.Fatalf("replaced record = %q, want the import preserved", got)
	}
	if got := recordFor(t, v, keptID); string(got) != `{"session":"renewed"}` {
		t.Fatalf("kept record = %q, want renewed", got)
	}
}
