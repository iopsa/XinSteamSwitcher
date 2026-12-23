package steamguard

import (
	"context"
	"errors"
	"time"

	"XinSteamSwitcher/internal/steamguard/sessionrefresh"
	"XinSteamSwitcher/internal/steamguard/vault"
)

// SteamSessionRefreshState is SteamSessionState plus what a renewal did to the
// caller's capability. Renewing writes to the vault, which rotates its generation
// and invalidates every capability issued against the old one, so a caller holding
// one must take a fresh capability before its next call.
type SteamSessionRefreshState struct {
	SteamSessionState
	CapabilityRefreshRequired bool `json:"capabilityRefreshRequired"`
}

// EnsureFreshSession renews a lapsed session from the stored refresh token before
// reporting on it, so an account left alone for longer than its access token lives
// does not ask for a password it does not need.
//
// The two tokens run on very different clocks: Steam's access token lasts about a
// day, the refresh token beside it months. Judging a session on the access token
// alone - which is all SteamSessionLocalState can do without writing - makes the
// shorter clock decide how often the user signs in.
//
// Unlike SteamSessionLocalState this can write to the vault, so it belongs only on
// paths that open a single account. The listing path must keep using
// localSessionStatus: one renewal per row would rotate the vault generation once
// per row and invalidate the window's capability under it every time.
func (s *Service) EnsureFreshSession(accountID, token string) (SteamSessionRefreshState, error) {
	v, _, steamID, err := s.authorizeSteamFlow(accountID, token)
	if err != nil {
		return SteamSessionRefreshState{}, err
	}
	return s.ensureFreshSessionAuthorized(v, accountID, steamID)
}

// ensureFreshSessionAuthorized is the body of EnsureFreshSession for callers that
// have already proved their capability and hold the vault.
//
// It exists because a renewal writes to the vault, and that write rotates the
// generation the caller's capability is bound to. Anything that needs both to
// renew a session and to read the result — opening a browser window does — has to
// authorize once up front and work from the handle it got, or the second
// authorization is rejected by the very side effect the first one produced.
func (s *Service) ensureFreshSessionAuthorized(v *vault.Vault, accountID string, steamID uint64) (SteamSessionRefreshState, error) {
	// A concurrent renewal for this account holds the bound operation.
	// Waiting and re-checking beats failing busy or renewing a second
	// time: the first renewal usually makes this one unnecessary, and a
	// second exchange would rotate the vault generation again for nothing.
	deadline := time.Now().Add(30 * time.Second)
	for {
		live, hasAccess, hasRefresh, err := sessionVerdict(v, accountID)
		if err != nil {
			return SteamSessionRefreshState{}, err
		}
		if live {
			return SteamSessionRefreshState{}, nil
		}
		if !hasRefresh {
			reason := "token_expired"
			if !hasAccess {
				reason = "no_session"
			}
			return SteamSessionRefreshState{SteamSessionState: SteamSessionState{NeedsLogin: true, Reason: reason}}, nil
		}
		if s.newSessionRefresher == nil {
			return SteamSessionRefreshState{}, ErrSteamAuthenticationState
		}
		ctx, finish, err := s.startBoundSteamOperation(accountID)
		if errors.Is(err, ErrSteamOperationBusy) {
			if time.Now().After(deadline) {
				return SteamSessionRefreshState{}, err
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if err != nil {
			return SteamSessionRefreshState{}, err
		}
		// Re-check inside the bound operation: the verdict above may
		// predate another renewal that has since landed.
		live, _, hasRefresh, err = sessionVerdict(v, accountID)
		if err == nil && (live || !hasRefresh) {
			finish()
			if live {
				return SteamSessionRefreshState{}, nil
			}
			return SteamSessionRefreshState{SteamSessionState: SteamSessionState{NeedsLogin: true, Reason: "token_expired"}}, nil
		}
		if err != nil {
			finish()
			return SteamSessionRefreshState{}, err
		}
		_, refreshErr := s.refreshSession(ctx, v, steamID)
		finish()
		if refreshErr != nil {
			if reason, ok := refreshFailureReason(refreshErr); ok {
				serviceLogger().Info("Steam session could not be renewed",
					"steamId64", accountID, "reason", reason)
				return SteamSessionRefreshState{SteamSessionState: SteamSessionState{NeedsLogin: true, Reason: reason}}, nil
			}
			serviceLogger().Warn("Steam session renewal failed", "steamId64", accountID, "error", refreshErr)
			return SteamSessionRefreshState{}, refreshErr
		}
		serviceLogger().Info("Steam session renewed from the stored refresh token", "steamId64", accountID)
		return SteamSessionRefreshState{CapabilityRefreshRequired: true}, nil
	}
}

// sessionVerdict reports the stored session's shape without keeping tokens.
func sessionVerdict(v *vault.Vault, accountID string) (live, hasAccess, hasRefresh bool, err error) {
	record, err := recordForSteamID64(v, accountID)
	if err != nil {
		return false, false, false, err
	}
	defer record.destroy()
	accessToken := record.AccessToken()
	hasAccess = accessToken != ""
	live = hasAccess && !sessionrefresh.AccessTokenExpired(accessToken, time.Now(), accessTokenSkew)
	hasRefresh = record.RefreshToken() != ""
	return live, hasAccess, hasRefresh, nil
}

// refreshSession is the one door every renewal goes through, serialized
// across accounts as well as within one: renewals write the whole vault
// generation, so two at once can lose each other's record update.
func (s *Service) refreshSession(ctx context.Context, v *vault.Vault, steamID uint64) (sessionrefresh.Result, error) {
	if s.newSessionRefresher == nil {
		return sessionrefresh.Result{}, ErrSteamAuthenticationState
	}
	s.sessionRefreshMu.Lock()
	defer s.sessionRefreshMu.Unlock()
	return s.newSessionRefresher(v).Refresh(ctx, steamID)
}
