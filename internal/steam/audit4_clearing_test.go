package steam

import "testing"

func TestAdvancedClearingRegistryNeedsSteamStopped(t *testing.T) {
	for _, action := range []string{acRegAutoLogin, acRegLastGame, acRegPseudoUUID, acRegRememberPass, acClearLogs} {
		if !advancedClearingNeedsSteamStopped(action) {
			t.Fatalf("%s exempt from Steam-running guard", action)
		}
	}
	if advancedClearingNeedsSteamStopped(acCloseSteam) {
		t.Fatal("close_steam must be allowed while Steam runs")
	}
}
