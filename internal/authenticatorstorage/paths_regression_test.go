package authenticatorstorage

import (
	"path/filepath"
	"testing"
)

// The target folder can exist before the legacy vault is noticed - the
// registry writes registrations.json there - and that used to count as
// "already migrated", witness included, stranding the legacy vault
// permanently. The missing vault files must merge in, keeping newer files.
func TestStrandedLegacyVaultMergesIntoNonVaultTarget(t *testing.T) {
	root := fixtureRoot(t)
	const legacyGen = "11111111-2222-3333-4444-555555555555"
	writeFixture(t, filepath.Join(root, "SteamGuard", "active"), legacyGen)
	writeFixture(t, filepath.Join(root, "SteamGuard", "generation-"+legacyGen, "header.json"), "legacy header")
	writeFixture(t, filepath.Join(root, "SteamGuard", "generation-"+legacyGen, "keyring.bin"), "legacy keyring")
	writeFixture(t, filepath.Join(root, "SteamGuard", "generation-"+legacyGen, "records", "keep.bin"), "record")
	writeFixture(t, filepath.Join(root, "SteamGuard", "registrations.json"), "legacy registry")
	writeFixture(t, filepath.Join(root, "Authenticators", "registrations.json"), "current registry")
	writeFixture(t, filepath.Join(root, ".authenticator-storage-Authenticators"), "complete\n")

	target, err := Directory(root, "SteamGuard", "Authenticators")
	if err != nil {
		t.Fatal(err)
	}
	expectFile(t, filepath.Join(target, "active"), legacyGen)
	expectFile(t, filepath.Join(target, "generation-"+legacyGen, "header.json"), "legacy header")
	expectFile(t, filepath.Join(target, "registrations.json"), "current registry")
	expectFile(t, filepath.Join(root, "SteamGuard", "active"), legacyGen)
}

func TestLegacyVaultDoesNotOverwriteCurrentVault(t *testing.T) {
	root := fixtureRoot(t)
	writeFixture(t, filepath.Join(root, "SteamGuard", "active"), "legacy-generation\n")
	writeFixture(t, filepath.Join(root, "Authenticators", "active"), "current-generation\n")
	target, err := Directory(root, "SteamGuard", "Authenticators")
	if err != nil {
		t.Fatal(err)
	}
	expectFile(t, filepath.Join(target, "active"), "current-generation\n")
}
