package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/settingsfile"
)

// The pipe/socket name is predictable, so any local process can squat it
// before the GUI starts and collect the argv a second launch forwards
// (account ids, protocol URLs). The GUI therefore proves it holds a
// per-user secret before the client sends argv: client sends a random
// challenge, server answers HMAC(secret, challenge). The secret lives in
// the per-user bootstrap folder, 0o600 / owner-only DACL, created by the
// GUI (server) side only - a client that cannot read it sends nothing.
const secretFileName = "ipc.secret"

func secretPath() (string, error) {
	dir, err := settingsfile.BootstrapDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, secretFileName), nil
}

func readSecret(path string) ([]byte, error) {
	// A symlinked secret would let another location dictate the value
	// both sides trust; only a regular file in the bootstrap folder is
	// the secret.
	if st, err := os.Lstat(path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, errors.New("ipc: stored secret is not a regular file")
	}
	b, err := fsutil.ReadFileLimit(path, 1024)
	if err != nil {
		return nil, err
	}
	secret, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(secret) < 32 {
		return nil, errors.New("ipc: stored secret is invalid")
	}
	return secret, nil
}

// loadSecret is the client side: never creates the secret.
func loadSecret() ([]byte, error) {
	path, err := secretPath()
	if err != nil {
		return nil, err
	}
	return readSecret(path)
}

// loadOrCreateSecret is the server (GUI) side.
func loadOrCreateSecret() ([]byte, error) {
	path, err := secretPath()
	if err != nil {
		return nil, err
	}
	if secret, err := readSecret(path); err == nil {
		return secret, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		// Corrupt/truncated secret: quarantine it (never silently
		// rotate: a silent replacement hid tampering/corruption and
		// broke forwarding with no trace) and log loudly. Clients
		// holding the old value fail the handshake rather than leaking
		// argv, and the next launch reads the new one.
		quarantine := fmt.Sprintf("%s.corrupt-%s", path, time.Now().Format("20060102-150405"))
		if rErr := os.Rename(path, quarantine); rErr != nil {
			if rmErr := os.Remove(path); rmErr != nil {
				return nil, fmt.Errorf("ipc: stored secret is invalid (%v) and could not be moved aside: %w", err, rmErr)
			}
			log.Printf("ipc: stored secret was invalid (%v) and has been removed; a new one will be created", err)
		} else {
			log.Printf("ipc: stored secret was invalid (%v) and has been moved to %q; a new one will be created", err, quarantine)
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := fsutil.HardenPrivatePath(dir); err != nil {
		return nil, fmt.Errorf("ipc: restrict secret folder: %w", err)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			// Another GUI instance created it first.
			return readSecret(path)
		}
		return nil, err
	}
	if _, err := fmt.Fprintln(f, hex.EncodeToString(secret)); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	if err := fsutil.HardenPrivatePath(path); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("ipc: restrict secret file: %w", err)
	}
	return secret, nil
}
