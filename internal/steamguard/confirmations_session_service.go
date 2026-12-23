package steamguard

import (
	"context"
	"errors"
	"time"
)

// silentRefreshBusyWait bounds waiting for a concurrent bound operation.
// The window attempts one silent renewal per stretch of failures, so
// answering "busy" burned that attempt and left a re-auth banner even
// when the operation it collided with was renewing the same session.
var silentRefreshBusyWait = 30 * time.Second

// ConfirmationsSessionRefresh reports what a silent session renewal achieved.
// Refreshed means the confirmations window can carry on; NeedsCredentials means
// Steam wants a password, which only the main window can ask for.
type ConfirmationsSessionRefresh struct {
	Refreshed        bool `json:"refreshed"`
	NeedsCredentials bool `json:"needsCredentials"`
}

// RefreshConfirmationsSession renews the stored Steam session for the account the
// confirmations window is serving, using no user input. Steam usually accepts the
// stored refresh token, so a rejected session is worth retrying silently before
// asking the user to sign in for something that needed no password.
//
// The renewal writes to the vault, which rotates its generation and so invalidates
// the capability this window is holding. The window's recorded generation is
// updated here and its old capability revoked, so the window can request a working
// one instead of failing every later call.
func (s *Service) RefreshConfirmationsSession(token string) (ConfirmationsSessionRefresh, error) {
	binding, _, err := s.confirmationAccount(token)
	if err != nil {
		return ConfirmationsSessionRefresh{}, err
	}
	steamID, err := canonicalSteamID(binding.AccountID)
	if err != nil {
		return ConfirmationsSessionRefresh{}, err
	}
	if s.newSessionRefresher == nil {
		return ConfirmationsSessionRefresh{}, ErrSteamAuthenticationState
	}

	s.mu.Lock()
	v, vaultErr := s.requireVaultLocked()
	s.mu.Unlock()
	if vaultErr != nil {
		return ConfirmationsSessionRefresh{}, vaultErr
	}

	// Bound like every other renewal: without it this raced a concurrent
	// EnsureFreshSession/LoginAgain for the same account, both exchanging
	// the same refresh token. Busy is waited out, not answered: the
	// operation holding the slot is usually renewing this very session.
	var boundCtx context.Context
	var finish func()
	waited := false
	deadline := time.Now().Add(silentRefreshBusyWait)
	for {
		var boundErr error
		boundCtx, finish, boundErr = s.startBoundSteamOperation(binding.AccountID)
		if boundErr == nil {
			break
		}
		if !errors.Is(boundErr, ErrSteamOperationBusy) || time.Now().After(deadline) {
			return ConfirmationsSessionRefresh{}, boundErr
		}
		waited = true
		time.Sleep(50 * time.Millisecond)
	}
	defer finish()
	// The renewal we waited for may already have done this one's work;
	// exchanging the fresh token again would rotate the generation for
	// nothing.
	alreadyLive := false
	if waited {
		if live, _, _, verdictErr := sessionVerdict(v, binding.AccountID); verdictErr == nil && live {
			alreadyLive = true
		}
	}
	ctx, cancel := context.WithTimeout(boundCtx, confirmationOperationTimeout)
	defer cancel()
	if !alreadyLive {
		if _, refreshErr := s.refreshSession(ctx, v, steamID); refreshErr != nil {
			if reason, ok := refreshFailureReason(refreshErr); ok {
				// Not an error to report: the stored session cannot be renewed, so the
				// user has to sign in. The capability is untouched, because these
				// classes all abort before the vault write.
				confirmationsLogger().Info("Steam session needs re-authentication",
					"steamId64", binding.AccountID, "reason", reason)
				return ConfirmationsSessionRefresh{NeedsCredentials: true}, nil
			}
			confirmationsLogger().Warn("Steam session refresh failed",
				"steamId64", binding.AccountID, "error", refreshErr)
			return ConfirmationsSessionRefresh{}, refreshErr
		}
	}

	s.mu.Lock()
	generation := v.Generation()
	s.mu.Unlock()

	s.confirmationWindowMu.Lock()
	// Same window instance only: a refresh finishing after the window was
	// reopened for the same account must not revoke the new capability.
	if s.confirmationAccountID == binding.AccountID && s.confirmationInstanceID == binding.LeaseID {
		s.confirmationGeneration = generation
		if s.capabilities != nil {
			s.capabilities.RevokeWindow(confirmationsWindowName)
		}
	}
	s.confirmationWindowMu.Unlock()

	confirmationsLogger().Info("Steam session refreshed for the confirmations window",
		"steamId64", binding.AccountID)
	return ConfirmationsSessionRefresh{Refreshed: true}, nil
}
