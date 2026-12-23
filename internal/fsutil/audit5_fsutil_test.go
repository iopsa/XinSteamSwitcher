package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

// CopyDirReport skips symlinks (source and destination) and reports
// them instead of failing or writing through the link.
func TestCopyDirReportSkipsSymlinks(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "dst")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dst, "b.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	skipped, err := CopyDirReport(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %v, want source link + destination link", skipped)
	}
	if body, _ := os.ReadFile(filepath.Join(dst, "a.txt")); string(body) != "a" {
		t.Fatalf("regular file not copied: %q", body)
	}
	if body, _ := os.ReadFile(outside); string(body) != "outside" {
		t.Fatalf("written through destination symlink: %q", body)
	}
}
