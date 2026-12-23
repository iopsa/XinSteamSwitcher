package authenticatorstorage

import (
	"os"
	"path/filepath"
	"testing"
)

// A target whose active generation is missing does not count as a
// vault: the usable legacy vault merges in over the broken pointer,
// keeping newer non-vault files.
func TestStrandedLegacyVaultMergesOverBrokenTargetGeneration(t *testing.T) {
	root := fixtureRoot(t)
	const legacyGen = "11111111-2222-3333-4444-555555555555"
	writeFixture(t, filepath.Join(root, "SteamGuard", "active"), legacyGen)
	writeFixture(t, filepath.Join(root, "SteamGuard", "generation-"+legacyGen, "header.json"), "legacy header")
	writeFixture(t, filepath.Join(root, "SteamGuard", "generation-"+legacyGen, "keyring.bin"), "legacy keyring")
	writeFixture(t, filepath.Join(root, "SteamGuard", "generation-"+legacyGen, "records", "keep.bin"), "record")
	writeFixture(t, filepath.Join(root, "Authenticators", "active"), "broken-gen")
	writeFixture(t, filepath.Join(root, "Authenticators", "registrations.json"), "current registry")
	writeFixture(t, filepath.Join(root, ".authenticator-storage-Authenticators"), "complete\n")

	target, err := Directory(root, "SteamGuard", "Authenticators")
	if err != nil {
		t.Fatal(err)
	}
	expectFile(t, filepath.Join(target, "active"), legacyGen)
	expectFile(t, filepath.Join(target, "generation-"+legacyGen, "header.json"), "legacy header")
	expectFile(t, filepath.Join(target, "registrations.json"), "current registry")
}

// A legacy vault whose generation is damaged must not be copied
// across: its pointer would block a fresh vault while recovering
// nothing. Non-vault files still migrate and the legacy folder stays.
func TestBrokenLegacyGenerationIsNotCopiedAcross(t *testing.T) {
	root := fixtureRoot(t)
	writeFixture(t, filepath.Join(root, "SteamGuard", "active"), "gone-gen")
	writeFixture(t, filepath.Join(root, "SteamGuard", "registrations.json"), "legacy registry")

	target, err := Directory(root, "SteamGuard", "Authenticators")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "active")); !os.IsNotExist(err) {
		t.Fatalf("broken active pointer copied across: %v", err)
	}
	expectFile(t, filepath.Join(target, "registrations.json"), "legacy registry")
	expectFile(t, filepath.Join(root, "SteamGuard", "active"), "gone-gen")
}
