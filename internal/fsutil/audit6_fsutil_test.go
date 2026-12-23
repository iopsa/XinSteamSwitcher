//go:build !windows

package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestReadFileLimitRejectsOversizeAndNonRegular(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big")
	if err := os.WriteFile(big, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFileLimit(big, 1024); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("oversize err = %v, want ErrFileTooLarge", err)
	}
	if runtime.GOOS != "windows" {
		fifo := filepath.Join(dir, "fifo")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := ReadFileLimit(fifo, 1024)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("FIFO read accepted")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("FIFO read blocked")
		}
	}
}

// Medium: CopyDir skips a FIFO source instead of blocking on open,
// and reports the copy partial.
func TestCopyDirSkipsFIFO(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no FIFO on Windows")
	}
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "good.txt"), []byte("good"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	var skipped []string
	go func() {
		var err error
		skipped, err = CopyDirReport(src, dst)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CopyDir blocked on FIFO")
	}
	if len(skipped) != 1 {
		t.Fatalf("skipped = %v, want the FIFO", skipped)
	}
	if body, _ := os.ReadFile(filepath.Join(dst, "good.txt")); string(body) != "good" {
		t.Fatalf("regular file not copied: %q", body)
	}
}
