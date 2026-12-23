package authenticatorstorage

import (
	"os"
	"path/filepath"
	"testing"
)

const audit3Gen = "11111111-2222-3333-4444-555555555555"

func writeAudit3Vault(t *testing.T, dir string) {
	t.Helper()
	writeFixture(t, filepath.Join(dir, "active"), audit3Gen)
	writeFixture(t, filepath.Join(dir, "generation-"+audit3Gen, "header.json"), "header")
	writeFixture(t, filepath.Join(dir, "generation-"+audit3Gen, "keyring.bin"), "keyring")
	writeFixture(t, filepath.Join(dir, "generation-"+audit3Gen, "records", "keep.bin"), "record")
}

// A merge interrupted after the generation landed resumes in merge mode:
// the live target's newer non-vault files stay.
func TestInterruptedMergeResumeKeepsTargetFiles(t *testing.T) {
	root := fixtureRoot(t)
	writeAudit3Vault(t, filepath.Join(root, "SteamGuard"))
	writeFixture(t, filepath.Join(root, "SteamGuard", "registrations.json"), "legacy registry")
	// Partial merge: generation already copied, marker records merge.
	writeAudit3Vault(t, filepath.Join(root, "Authenticators"))
	writeFixture(t, filepath.Join(root, "Authenticators", "registrations.json"), "current registry")
	writeFixture(t, filepath.Join(root, "Authenticators", started), "copying:merge\n")

	target, err := Directory(root, "SteamGuard", "Authenticators")
	if err != nil {
		t.Fatal(err)
	}
	expectFile(t, filepath.Join(target, "registrations.json"), "current registry")
	expectFile(t, filepath.Join(target, "active"), audit3Gen)
}

// A skip interrupted mid-copy resumes in skip mode: the damaged legacy
// pointer is still not copied across.
func TestInterruptedSkipResumeDoesNotCopyDamagedVault(t *testing.T) {
	root := fixtureRoot(t)
	writeFixture(t, filepath.Join(root, "SteamGuard", "active"), audit3Gen)
	writeFixture(t, filepath.Join(root, "SteamGuard", "registrations.json"), "legacy registry")
	writeFixture(t, filepath.Join(root, "Authenticators", started), "copying:skip\n")

	target, err := Directory(root, "SteamGuard", "Authenticators")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "active")); !os.IsNotExist(err) {
		t.Fatalf("damaged active pointer copied across on resume: %v", err)
	}
	expectFile(t, filepath.Join(target, "registrations.json"), "legacy registry")
}

// usableVaultDir mirrors the vault's real shape: a header-only partial
// copy, a non-UUID pointer, or a pointer at an unrelated folder is not
// a usable vault.
func TestUsableVaultDirIsStrict(t *testing.T) {
	root := fixtureRoot(t)
	dir := filepath.Join(root, "vault")
	writeAudit3Vault(t, dir)
	if !usableVaultDir(dir) {
		t.Fatal("complete vault not usable")
	}
	if err := os.Remove(filepath.Join(dir, "generation-"+audit3Gen, "keyring.bin")); err != nil {
		t.Fatal(err)
	}
	if usableVaultDir(dir) {
		t.Fatal("header-only partial copy counted as usable")
	}
	writeFixture(t, filepath.Join(dir, "active"), "..")
	if usableVaultDir(dir) {
		t.Fatal("traversal pointer counted as usable")
	}
	writeFixture(t, filepath.Join(dir, "active"), audit3Gen+"\n")
	if usableVaultDir(dir) {
		t.Fatal("pointer the vault itself would reject counted as usable")
	}
}
