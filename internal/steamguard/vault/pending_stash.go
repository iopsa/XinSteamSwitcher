package vault

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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
// Add call, PreparePendingStash mints a one-time stash key, seals it under a
// key derived from the vault key - and the outer key too, when outer
// encryption is on, so the stash is never the one file in the folder the
// app password does not protect - and writes it beside the vault. The moment
// Steam answers, Store encrypts the pending record under the in-memory stash
// key - no vault lease needed, so a lock landing mid-flight cannot refuse
// it - and only then is PutRecord attempted. Success discards the stash;
// failure or a crash leaves it for RecoverPendingStashes on the next unlock,
// which unseals the key and hands the record back for PutRecord.
//
// A stash file is therefore exactly as protected as a vault record. It is
// not part of the vault format and is excluded from verified backups, whose
// rekey would orphan it anyway.
//
// Version 1 stashes (sealed under the vault key alone, no outer layer, no
// timestamp) are still recovered: one may hold the only copy of a secret,
// and refusing it for its age would lose exactly what the stash exists to
// save. New stashes are always written as version 2.

const (
	pendingStashPrefix  = "pending-stash-"
	pendingStashSuffix  = ".json"
	pendingStashVersion = 2
	maxPendingStash     = 1 << 20

	// pendingStashEmptyTTL bounds an empty stash - prepared but never
	// stored into, so no secret was ever at risk. A payload stash is
	// never deleted for age alone: it may be the only copy of a secret,
	// and the moment it would be deleted is the moment its owner came
	// back for it. Payload stashes end by recovery, by the vault record
	// superseding them, or by the user discarding them.
	pendingStashEmptyTTL = 24 * time.Hour
)

// ErrPendingStashExists refuses to prepare over a stash that already holds
// a payload: overwriting it would destroy the only copy of that secret.
var ErrPendingStashExists = errors.New("a pending enrollment stash already holds a record for this account")

type pendingStashFile struct {
	Version   int       `json:"version"`
	SteamID64 string    `json:"steamId64"`
	SealedKey envelope  `json:"sealedKey"`
	Payload   *envelope `json:"payload,omitempty"`
	// CreatedAt is Unix seconds, version 2 only.
	CreatedAt int64 `json:"createdAt,omitempty"`
	// Outer records that the seal key was derived with the outer key, so
	// recovery knows both keys are required - and a stash written before
	// outer encryption was enabled (or after it was disabled) is
	// recognised as unopenable rather than silently weaker.
	Outer bool `json:"outer,omitempty"`
}

func pendingStashAAD(steamID64 string) []byte {
	return []byte("xinsteamswitcher/pending-stash/v1\x00" + steamID64)
}

func pendingStashPayloadAAD(steamID64 string) []byte {
	return []byte("xinsteamswitcher/pending-stash-payload/v1\x00" + steamID64)
}

// stashSealKey derives the key the stash key is sealed under. With outer
// encryption on, both keys feed the derivation, so the vault password
// alone - the thing outer encryption exists to make insufficient - cannot
// open the stash either.
func stashSealKey(vaultKey, outerKey []byte, outer bool, steamID64 string) ([]byte, error) {
	ikm := append([]byte(nil), vaultKey...)
	if outer {
		if len(outerKey) != keyBytes {
			wipe(ikm)
			return nil, ErrOuterKeyRequired
		}
		ikm = append(ikm, outerKey...)
	}
	defer wipe(ikm)
	return hkdf.Key(sha256.New, ikm, nil,
		"xinsteamswitcher/pending-stash-seal/v2\x00"+steamID64, keyBytes)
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

// stashSteamIDFromName extracts the account a stash file belongs to from
// its name, so a failure can be attributed to one account even when the
// file itself is unreadable.
func stashSteamIDFromName(name string) string {
	id := strings.TrimSuffix(strings.TrimPrefix(name, pendingStashPrefix), pendingStashSuffix)
	if !validStashSteamID(id) {
		return ""
	}
	return id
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
	outer     bool
	createdAt int64
	stored    bool
}

// PreparePendingStash seals a fresh stash key and writes the empty stash.
// It requires an unlocked vault, which makes it the preflight for
// enrollment: if this fails, nothing has been asked of Steam yet and the
// enrollment can simply not start. A stash already holding a payload for
// this account is never overwritten.
func (v *Vault) PreparePendingStash(steamID64 string) (*PendingStash, error) {
	steamID64 = strings.TrimSpace(steamID64)
	if !validStashSteamID(steamID64) {
		return nil, ErrInvalidFormat
	}
	if existing, err := readPendingStashFile(v.pendingStashPath(steamID64)); err == nil &&
		existing.Payload != nil {
		return nil, ErrPendingStashExists
	}
	key, err := randomBytes(keyBytes)
	if err != nil {
		return nil, err
	}
	stash := &PendingStash{
		vault: v, steamID64: steamID64, key: key,
		createdAt: v.opts.clock.Now().Unix(),
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	err = v.withKeysLocked(func(vaultKey, outerKey []byte) error {
		stash.outer = v.header.OuterVersion != 0
		sealKey, err := stashSealKey(vaultKey, outerKey, stash.outer, steamID64)
		if err != nil {
			return err
		}
		defer wipe(sealKey)
		sealed, err := seal(sealKey, key, pendingStashAAD(steamID64))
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

func readPendingStashFile(path string) (pendingStashFile, error) {
	var file pendingStashFile
	err := readJSONFile(path, maxPendingStash, &file)
	return file, err
}

func (s *PendingStash) writeLocked(payload *envelope) error {
	data, err := marshalJSON(pendingStashFile{
		Version: pendingStashVersion, SteamID64: s.steamID64,
		SealedKey: s.sealedKey, Payload: payload,
		CreatedAt: s.createdAt, Outer: s.outer,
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

// PendingStashFailure is one account's stash that could not be recovered.
// Failures are per account: one corrupt stash must not block Resume/Start
// for every other account, which the joined-error form did.
type PendingStashFailure struct {
	SteamID64 string
	Err       error
}

func (f PendingStashFailure) Error() string {
	if f.SteamID64 != "" {
		return "pending stash for " + f.SteamID64 + ": " + f.Err.Error()
	}
	return "pending stash: " + f.Err.Error()
}

func (f PendingStashFailure) Unwrap() error { return f.Err }

// RecoverPendingStashes returns every stashed pending record, unsealed with
// the vault key (and the outer key, for stashes sealed with it). It
// requires an unlocked vault. Empty stashes - prepared but never stored
// into, so no secret was ever at risk - are removed. A stash that cannot
// be opened is left in place and reported against its own account, never
// deleted: it may hold the only copy of a secret, and discarding it is
// the user's explicit call (DiscardPendingStash).
func (v *Vault) RecoverPendingStashes() ([]PendingStashRecord, []PendingStashFailure, error) {
	entries, err := os.ReadDir(v.root)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && IsPendingStashName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return nil, nil, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	var records []PendingStashRecord
	var failures []PendingStashFailure
	err = v.withKeysLocked(func(vaultKey, outerKey []byte) error {
		for _, name := range names {
			path := filepath.Join(v.root, name)
			owner := stashSteamIDFromName(name)
			file, err := readPendingStashFile(path)
			if err != nil {
				failures = append(failures, PendingStashFailure{SteamID64: owner, Err: err})
				continue
			}
			steamID64 := strings.TrimSpace(file.SteamID64)
			if (file.Version != 1 && file.Version != pendingStashVersion) ||
				!validStashSteamID(steamID64) ||
				name != pendingStashPrefix+steamID64+pendingStashSuffix {
				failures = append(failures, PendingStashFailure{SteamID64: owner, Err: ErrInvalidFormat})
				continue
			}
			if file.Payload == nil {
				// Empty: nothing secret was ever at risk. Removed
				// outright; the TTL only documents that even a
				// prepare that is somehow still live elsewhere is
				// long past its enrollment by then.
				_ = os.Remove(path)
				continue
			}
			var key []byte
			if file.Version == 1 {
				key, err = openEnvelope(vaultKey, file.SealedKey, pendingStashAAD(steamID64))
			} else {
				var sealKey []byte
				sealKey, err = stashSealKey(vaultKey, outerKey, file.Outer, steamID64)
				if err == nil {
					key, err = openEnvelope(sealKey, file.SealedKey, pendingStashAAD(steamID64))
					wipe(sealKey)
				}
			}
			if err != nil {
				failures = append(failures, PendingStashFailure{SteamID64: steamID64, Err: err})
				continue
			}
			plaintext, err := openEnvelope(key, *file.Payload, pendingStashPayloadAAD(steamID64))
			wipe(key)
			if err != nil {
				failures = append(failures, PendingStashFailure{SteamID64: steamID64, Err: err})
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
		return nil, nil, err
	}
	return records, failures, nil
}

// DiscardPendingStash removes one account's stash: after its record has
// been recovered into the vault, after the vault record superseded it, or
// at the user's explicit request for a stash that cannot be opened.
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

// HasPendingStash reports whether a stash file exists for the account and
// whether it holds a payload, without opening it. It lets the UI offer
// the discard path for a stash recovery keeps failing on.
func (v *Vault) HasPendingStash(steamID64 string) (exists, hasPayload bool) {
	steamID64 = strings.TrimSpace(steamID64)
	if !validStashSteamID(steamID64) {
		return false, false
	}
	file, err := readPendingStashFile(v.pendingStashPath(steamID64))
	if err != nil {
		// An unreadable file still exists and still blocks recovery;
		// report it as a payload stash so the discard offer appears.
		if _, statErr := os.Stat(v.pendingStashPath(steamID64)); statErr == nil {
			return true, true
		}
		return false, false
	}
	return true, file.Payload != nil
}
