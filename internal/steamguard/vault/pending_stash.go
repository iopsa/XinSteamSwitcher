package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Pending enrollment stash: the emergency copy of a just-added authenticator's
// pending record.
//
// AddAuthenticator creates the secret on Steam's side; only afterwards can it
// be stored. If the vault locks (lease expiry, Lock Now, app lock) or the
// process dies between Steam's answer and PutRecord, the shared secret and
// revocation code existed nowhere else and were lost permanently, with the
// authenticator already attached to the account.
//
// The stash closes that window without touching the vault format. Before the
// Add call, PreparePendingStash mints a one-time stash key, seals it with the
// vault key and writes it beside the vault. The moment Steam answers, Store
// encrypts the pending record under the in-memory stash key - no vault lease
// needed, so a lock landing mid-flight cannot refuse it - and only then is
// PutRecord attempted. Success discards the stash; failure or a crash leaves
// it for RecoverPendingStashes on the next unlock, which unseals the key with
// the vault key and hands the record back for PutRecord.
//
// A stash file is therefore exactly as protected as a vault record: its key
// is sealed under the vault key, and the payload under that key. It is not
// part of the vault format and is excluded from verified backups, whose
// rekey would orphan it anyway.

const (
	pendingStashPrefix  = "pending-stash-"
	pendingStashSuffix  = ".json"
	pendingStashVersion = 1
	maxPendingStash     = 1 << 20
)

type pendingStashFile struct {
	Version   int       `json:"version"`
	SteamID64 string    `json:"steamId64"`
	SealedKey envelope  `json:"sealedKey"`
	Payload   *envelope `json:"payload,omitempty"`
}

func pendingStashAAD(steamID64 string) []byte {
	return []byte("xinsteamswitcher/pending-stash/v1\x00" + steamID64)
}

func pendingStashPayloadAAD(steamID64 string) []byte {
	return []byte("xinsteamswitcher/pending-stash-payload/v1\x00" + steamID64)
}

func validStashSteamID(steamID64 string) bool {
	if steamID64 == "" || len(steamID64) > 20 {
		return false
	}
	_, err := strconv.ParseUint(steamID64, 10, 64)
	return err == nil
}

func (v *Vault) pendingStashPath(steamID64 string) string {
	return filepath.Join(v.root, pendingStashPrefix+steamID64+pendingStashSuffix)
}

// IsPendingStashName reports whether a vault-root file name is a stash, so
// backup copies can leave it behind.
func IsPendingStashName(name string) bool {
	return strings.HasPrefix(name, pendingStashPrefix) && strings.HasSuffix(name, pendingStashSuffix)
}

// PendingStash is a prepared emergency slot for one account's pending record.
type PendingStash struct {
	vault     *Vault
	steamID64 string
	key       []byte
	sealedKey envelope
	stored    bool
}

// PreparePendingStash seals a fresh stash key under the vault key and writes
// the empty stash. It requires an unlocked vault, which makes it the
// preflight for enrollment: if this fails, nothing has been asked of Steam
// yet and the enrollment can simply not start.
func (v *Vault) PreparePendingStash(steamID64 string) (*PendingStash, error) {
	steamID64 = strings.TrimSpace(steamID64)
	if !validStashSteamID(steamID64) {
		return nil, ErrInvalidFormat
	}
	key, err := randomBytes(keyBytes)
	if err != nil {
		return nil, err
	}
	stash := &PendingStash{vault: v, steamID64: steamID64, key: key}
	v.mu.Lock()
	defer v.mu.Unlock()
	err = v.withKeyLocked(func(vaultKey []byte) error {
		sealed, err := seal(vaultKey, key, pendingStashAAD(steamID64))
		if err != nil {
			return err
		}
		stash.sealedKey = sealed
		return stash.writeLocked(nil)
	})
	if err != nil {
		wipe(key)
		return nil, err
	}
	return stash, nil
}

func (s *PendingStash) writeLocked(payload *envelope) error {
	data, err := marshalJSON(pendingStashFile{
		Version: pendingStashVersion, SteamID64: s.steamID64,
		SealedKey: s.sealedKey, Payload: payload,
	})
	if err != nil {
		return err
	}
	return atomicWrite(s.vault.pendingStashPath(s.steamID64), data, 0o600, s.vault.opts.hardener)
}

// Store encrypts the pending record into the stash. It deliberately needs no
// vault lease: the whole point is surviving the vault locking between
// Steam's answer and PutRecord.
func (s *PendingStash) Store(plaintext []byte) error {
	if s == nil || len(s.key) == 0 || len(plaintext) == 0 || len(plaintext) > maxPendingStash {
		return ErrInvalidFormat
	}
	payload, err := seal(s.key, plaintext, pendingStashPayloadAAD(s.steamID64))
	if err != nil {
		return err
	}
	if err := s.writeLocked(&payload); err != nil {
		return err
	}
	s.stored = true
	return nil
}

// Discard removes the stash file and wipes its key. Call it once the pending
// record is safely in the vault, or when enrollment never produced one.
func (s *PendingStash) Discard() error {
	if s == nil {
		return nil
	}
	wipe(s.key)
	s.key = nil
	err := os.Remove(s.vault.pendingStashPath(s.steamID64))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// PendingStashRecord is a recovered pending record awaiting PutRecord. The
// caller owns Plaintext and must wipe it.
type PendingStashRecord struct {
	SteamID64 string
	Plaintext []byte
}

// RecoverPendingStashes returns every stashed pending record, unsealed with
// the vault key. It requires an unlocked vault. Empty stashes - prepared but
// never stored into, so no secret was ever at risk - are removed. A stash
// that cannot be opened is left in place and reported, never deleted: it may
// hold the only copy of a secret.
func (v *Vault) RecoverPendingStashes() ([]PendingStashRecord, error) {
	entries, err := os.ReadDir(v.root)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && IsPendingStashName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	var records []PendingStashRecord
	var failures []error
	err = v.withKeyLocked(func(vaultKey []byte) error {
		for _, name := range names {
			path := filepath.Join(v.root, name)
			var file pendingStashFile
			if err := readJSONFile(path, maxPendingStash, &file); err != nil {
				failures = append(failures, err)
				continue
			}
			steamID64 := strings.TrimSpace(file.SteamID64)
			if file.Version != pendingStashVersion || !validStashSteamID(steamID64) ||
				name != pendingStashPrefix+steamID64+pendingStashSuffix {
				failures = append(failures, ErrInvalidFormat)
				continue
			}
			if file.Payload == nil {
				_ = os.Remove(path)
				continue
			}
			key, err := openEnvelope(vaultKey, file.SealedKey, pendingStashAAD(steamID64))
			if err != nil {
				failures = append(failures, err)
				continue
			}
			plaintext, err := openEnvelope(key, *file.Payload, pendingStashPayloadAAD(steamID64))
			wipe(key)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			records = append(records, PendingStashRecord{SteamID64: steamID64, Plaintext: plaintext})
		}
		return nil
	})
	if err != nil {
		for _, record := range records {
			wipe(record.Plaintext)
		}
		return nil, err
	}
	return records, errors.Join(failures...)
}

// DiscardPendingStash removes one account's stash after its record has been
// recovered into the vault.
func (v *Vault) DiscardPendingStash(steamID64 string) error {
	steamID64 = strings.TrimSpace(steamID64)
	if !validStashSteamID(steamID64) {
		return ErrInvalidFormat
	}
	err := os.Remove(v.pendingStashPath(steamID64))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
