package security

import (
	"os"
	"path/filepath"
	"testing"
)

// A corrupt security file must fail closed, not read as unlocked.
func TestAppLockedFailsClosedOnCorruptFile(t *testing.T) {
	root := resetSecurityTest(t)
	if AppLocked() {
		t.Fatal("no security file should be unlocked")
	}
	p, err := securityPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = root
	if err := os.WriteFile(p, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !AppLocked() {
		t.Fatal("corrupt security file read as unlocked (fail-open)")
	}
	if err := RequireUnlocked(); err == nil {
		t.Fatal("RequireUnlocked accepted corrupt security file")
	}
}
