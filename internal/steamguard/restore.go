package steamguard

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/steamguard/registry"
	"XinSteamSwitcher/internal/steamguard/securefile"
	"XinSteamSwitcher/internal/steamguard/vault"
	"XinSteamSwitcher/internal/steamguard/vaultrecord"
)

var (
	ErrRestoreRequiresEmptyVault = errors.New("Steam Guard restore requires an empty vault")
	ErrRestoreInProgress         = errors.New("a Steam Guard restore is in progress")
)

// RestoreSourceInfo describes a chosen backup folder before any password is
// collected, so the caller only asks for the passwords the folder actually needs.
type RestoreSourceInfo struct {
	HasOuterLayer bool `json:"hasOuterLayer"`
	// PasswordUsed is false for a backup no slot opens with a password
	// (security key, keyfile or backup key only): prompting for one would
	// strand the restore on a password that does not exist.
	PasswordUsed bool       `json:"passwordUsed"`
	WaysIn       [][]string `json:"waysIn,omitempty"`
}

// InspectRestoreBackup reports what the folder needs to be restored. It only
// reads: a folder the user picked is theirs, and must not be modified by being
// looked at.
func (s *Service) InspectRestoreBackup(source string) (RestoreSourceInfo, error) {
	if err := requireAppUnlocked(); err != nil {
		return RestoreSourceInfo{}, err
	}
	canonicalSource, err := canonicalRestoreSource(source)
	if err != nil {
		return RestoreSourceInfo{}, err
	}
	info, err := vault.Inspect(canonicalSource)
	if err != nil {
		return RestoreSourceInfo{}, err
	}
	out := RestoreSourceInfo{HasOuterLayer: info.HasRecoveryWrapper, WaysIn: info.WaysIn}
	for _, way := range info.WaysIn {
		for _, kind := range way {
			if kind == vault.FactorPassword {
				out.PasswordUsed = true
			}
		}
	}
	return out, nil
}

// RestoreVerifiedBackup restores a self-contained encrypted Steam Guard folder
// from source. A backup app password is required only when the copied vault has
// an outer layer; the current app password is required only when this
// installation has app protection enabled.
func (s *Service) RestoreVerifiedBackup(source, steamGuardPassword, backupAppPassword, currentAppPassword string) (string, error) {
	return s.RestoreVerifiedBackupWithFactors(source, steamGuardPassword, backupAppPassword, currentAppPassword, "", "")
}

// RestoreVerifiedBackupWithFactors restores a backup whose slots need more than
// a password. The factors are the ones enrolled in the backup, which are also
// the ones the restored vault ends up with.
func (s *Service) RestoreVerifiedBackupWithFactors(source, steamGuardPassword, backupAppPassword, currentAppPassword, keyfilePath, backupKey string) (string, error) {
	if err := requireAppUnlocked(); err != nil {
		return "", err
	}
	if strings.TrimSpace(source) == "" {
		return "", ErrInvalidBackupDestination
	}
	creds, err := buildVaultCredentials(steamGuardPassword, keyfilePath, backupKey)
	if err != nil {
		return "", err
	}
	defer wipe(creds.Keyfile)
	defer wipe(creds.RecoveryCode)
	return s.restoreVerifiedBackupAtWith(source, creds, backupAppPassword, currentAppPassword)
}

func canonicalRestoreSource(source string) (string, error) {
	source = filepath.Clean(strings.TrimSpace(source))
	if source == "." || !filepath.IsAbs(source) {
		return "", ErrInvalidBackupDestination
	}
	canonical, err := canonicalSafeDirectory(source)
	if err != nil {
		return "", errors.Join(ErrInvalidBackupDestination, err)
	}
	return canonical, nil
}

func (s *Service) restoreVerifiedBackupAt(source, steamGuardPassword, backupAppPassword, currentAppPassword string) (string, error) {
	return s.restoreVerifiedBackupAtWith(source, vault.PasswordOnly(steamGuardPassword), backupAppPassword, currentAppPassword)
}

func (s *Service) restoreVerifiedBackupAtWith(source string, creds vault.Credentials, backupAppPassword, currentAppPassword string) (string, error) {
	canonicalSource, err := canonicalRestoreSource(source)
	if err != nil {
		return "", err
	}

	if err := s.lockAfterAppGate(); err != nil {
		return "", err
	}
	defer s.mu.Unlock()
	if _, exists, openErr := s.openVaultLocked(); openErr != nil {
		return "", openErr
	} else if exists {
		return "", ErrRestoreRequiresEmptyVault
	}
	destination, err := VaultFolderPath()
	if err != nil {
		return "", err
	}
	if _, statErr := os.Lstat(destination); statErr == nil {
		return "", ErrRestoreRequiresEmptyVault
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}
	parent, err := canonicalSafeDirectory(filepath.Dir(destination))
	if err != nil {
		return "", err
	}
	if withinPath(canonicalSource, parent) || withinPath(parent, canonicalSource) {
		return "", ErrInvalidBackupDestination
	}
	if err := securefile.CreateDirectoryNew(destination); err != nil {
		return "", err
	}
	// From here the live vault path exists but is not yet a vault. The lock is
	// released further down to ask a security key enrolled in the backup, and
	// anything that opened this folder in that window would hold a vault the
	// failure path below deletes out from under it.
	s.restoreInProgress = true
	committed := false
	defer func() {
		s.restoreInProgress = false
		if !committed {
			// Nothing may keep a handle on a folder that is about to go.
			s.vault = nil
			removeCreatedBackup(parent, destination)
		}
	}()
	if err := copyBackupTree(canonicalSource, destination); err != nil {
		return "", err
	}

	restored, err := vault.Open(destination, s.vaultOptions...)
	if err != nil {
		return "", err
	}
	defer func() {
		if !committed {
			_ = restored.Lock()
		}
	}()
	// Asked once the backup's own header is readable, so a key enrolled in the
	// backup can open it. Checked here rather than up front because whether
	// anything was supplied is not knowable until the copy says which factors it
	// wants: on a key-only vault the user has nothing to type.
	s.fillSecurityKeyLocked(restored, &creds)
	defer wipe(creds.SecurityKey)
	if !credentialsSupplied(creds) {
		return "", vault.ErrInvalidPassword
	}
	hadOuter := restored.HasRecoveryWrapper()
	if err := verifyCopiedVault(destination, creds, backupAppPassword, hadOuter, s.vaultOptions); err != nil {
		return "", err
	}
	currentOuterKey, err := appOuterKeyForRecovery(currentAppPassword)
	if err != nil {
		return "", err
	}
	defer security.WipeSecret(currentOuterKey)
	switch {
	case hadOuter && len(currentOuterKey) != 0:
		if err := restored.RestoreOuterFromRecovery(backupAppPassword, currentOuterKey, currentAppPassword); err != nil {
			return "", err
		}
	case hadOuter:
		if err := restored.DisableOuterWithRecovery(backupAppPassword); err != nil {
			return "", err
		}
	case len(currentOuterKey) != 0:
		if err := restored.EnableOuterWithRecovery(currentOuterKey, currentAppPassword); err != nil {
			return "", err
		}
	}
	if len(currentOuterKey) != 0 {
		err = restored.UnlockWithFactorsAndOuter(creds, currentOuterKey, vault.FixedLease)
	} else {
		err = restored.UnlockWith(creds, vault.FixedLease)
	}
	if err != nil {
		return "", err
	}
	// The copy carries the backup's deliberately expensive parameters. It is
	// now the live vault and will be unlocked routinely, so bring the cost back
	// down; leaving it would make every future unlock pay the backup rate. The
	// lease taken above supplies the outer key, and this is another journalled
	// generation, so an interruption is recovered on the next Open.
	if err := restored.RekeyWith(creds, s.liveKDFParams()); err != nil {
		return "", err
	}
	records, err := restored.List()
	if err != nil {
		return "", err
	}
	// Registry and account-store side effects are collected, not applied:
	// until the settings save below commits, a failure deletes the restored
	// folder, and registry entries pointing at accounts no vault holds
	// would outlive it.
	type restoredAccount struct {
		steamID64 string
		state     registry.State
		known     bool
	}
	restoredAccounts := make([]restoredAccount, 0, len(records))
	for _, record := range records {
		plaintext, getErr := restored.Get(record.ID)
		if getErr != nil {
			wipe(plaintext)
			return "", getErr
		}
		// The state has to match what the record actually holds: marking
		// everything "active" puts a lock icon on half-finished enrollments
		// and on login-only accounts that have no code behind them. An
		// unrecognised shape gets no registry entry at all rather than a
		// guessed "active".
		kind := vaultrecord.Sniff(plaintext)
		wipe(plaintext)
		restoredAccounts = append(restoredAccounts, restoredAccount{
			steamID64: record.SteamID64,
			state:     registryStateForKind(kind),
			known:     kind != vaultrecord.KindUnknown,
		})
	}
	if err := restored.Lock(); err != nil {
		return "", err
	}
	settings, err := LoadSettings()
	if err != nil {
		return "", err
	}
	settings.FeatureEnabled = true
	settings.LastVerifiedBackup = ""
	settings.LastVerifiedBackupPath = ""
	if err := SaveSettings(settings); err != nil {
		return "", err
	}
	s.vault = restored
	committed = true
	for _, account := range restoredAccounts {
		if account.known {
			if err := registry.Upsert(account.steamID64, account.state); err != nil {
				// The vault is committed; the registry is a display hint
				// rebuilt on later unlocks, so this must not turn a
				// completed restore into a reported failure.
				serviceLogger().Warn("Steam Guard restore registry update failed",
					"steamId64", account.steamID64, "error", err)
			}
		}
		s.rememberSteamAccount(account.steamID64, "")
	}
	if len(restoredAccounts) > 0 {
		s.signalSteamDataRefresh(true)
	}
	return destination, nil
}
