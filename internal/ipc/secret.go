package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
	b, err := os.ReadFile(path)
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
		// Corrupt/truncated secret: replace it. Clients holding the old
		// value fail the handshake rather than leaking argv, and the
		// next launch reads the new one.
		_ = os.Remove(path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = fsutil.HardenPrivatePath(dir)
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
	_ = fsutil.HardenPrivatePath(path)
	return secret, nil
}
