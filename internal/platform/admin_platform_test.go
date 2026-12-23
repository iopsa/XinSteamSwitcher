package platform

import (
	"strings"
	"testing"
)

// The admin preflight list must match steam.steamKillNames and must not
// demand administrator rights for the Steam Client Service: switching
// accounts leaves that service running.
func TestSteamKillNamesForAdminExcludeClientService(t *testing.T) {
	for _, name := range steamKillNamesForAdmin {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(name)), "SERVICE:") {
			t.Fatalf("steamKillNamesForAdmin contains service target %q", name)
		}
	}
}
