package steam

import (
	"XinSteamSwitcher/internal/security"
)

func (s *SteamService) currentActiveSteamID64() (string, error) {
	if err := security.RequireUnlocked(); err != nil {
		return "", err
	}
	root, err := s.steamInstallRoot()
	if err != nil {
		return "", err
	}
	users, err := ParseLoginUsers(LoginUsersPath(root))
	if err != nil {
		return "", err
	}
	return ActiveSessionSteamID64(users), nil
}

// CurrentLiveSteamID64 returns the SteamID64 with MostRecent=="1" in loginusers.vdf, or "" if none/ambiguous.
func CurrentLiveSteamID64() (string, error) {
	var s SteamService
	return s.currentActiveSteamID64()
}
