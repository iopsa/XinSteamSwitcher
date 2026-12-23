package fsutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// ReadFileWithRetry reads path, waiting out the same transient Windows locks
// that WriteFileAtomic retries on. A reader that opens a file while another
// writer's MoveFileEx is replacing it, or while an AV scanner or search indexer
// holds it, gets a sharing violation for a few milliseconds; without a retry that
// one collision fails the whole caller (a platform switch, for instance).
//
// Errors that are not transient locks, including os.ErrNotExist, return at once.
func ReadFileWithRetry(path string) ([]byte, error) {
	return readWithRetry(path, os.ReadFile)
}

// The read function is a parameter so tests can drive the loop with synthetic
// failures without OS-specific setup. Production callers pass os.ReadFile.
func readWithRetry(path string, read func(string) ([]byte, error)) ([]byte, error) {
	backoff := renameBackoffMin
	var (
		data []byte
		err  error
	)
	for attempt := 0; attempt < renameAttempts; attempt++ {
		if data, err = read(path); err == nil {
			return data, nil
		}
		if !isRetriableRenameErr(err) {
			return nil, err
		}
		if attempt == renameAttempts-1 {
			break
		}
		time.Sleep(backoff)
		if backoff < renameBackoffMax {
			backoff *= 2
		}
	}
	return nil, err
}

// ErrFileTooLarge reports a file past the caller's read limit.
var ErrFileTooLarge = errors.New("file exceeds read limit")

// ReadFileLimit reads a regular file of at most maxBytes. Settings,
// secrets, markers and shortcuts are all small and partly attacker-
// or squatter-controlled (a junction target, a planted file): an
// unbounded os.ReadFile there let a multi-GB or FIFO file hang or
// OOM startup before any parsing could reject it (audit6 Medium).
// Non-regular files are refused without opening them, so a FIFO
// cannot block the reader.
func ReadFileLimit(path string, maxBytes int64) ([]byte, error) {
	// Stat, not Lstat: a symlink to a regular file is a legitimate
	// settings/secret placement; a symlink to a FIFO/device is
	// still rejected by the regular-file check before opening.
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if st.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %s (%d > %d bytes)", ErrFileTooLarge, path, st.Size(), maxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Re-check through the open handle: the file may have been swapped
	// or grown between Lstat and Open.
	if fst, err := f.Stat(); err != nil {
		return nil, err
	} else if !fst.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: %s (> %d bytes)", ErrFileTooLarge, path, maxBytes)
	}
	return data, nil
}
