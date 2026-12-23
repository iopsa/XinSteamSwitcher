package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The packaged build has no resource JSON on disk; the QR overlay and tray
// must still show words, not raw keys.
func TestBuiltinFallbacksCoverNativeKeys(t *testing.T) {
	for _, key := range []string{
		"SteamGuard_QROverlay_Instruction",
		"Tray_Switch",
		"Tray_Unlock",
		"Tray_Exit",
	} {
		if builtinFallbacks[key] == "" || builtinFallbacks[key] == key {
			t.Errorf("builtinFallbacks[%q] = %q, want real text", key, builtinFallbacks[key])
		}
	}
	if got := T(t.TempDir(), "en-US", "SteamGuard_QROverlay_Instruction", nil); got == "SteamGuard_QROverlay_Instruction" {
		t.Errorf("T with no resources on disk returned the raw key: %q", got)
	}
}

// The fallbacks duplicate en-US.json strings; fail loudly if either side moves.
func TestBuiltinFallbacksMatchEnUS(t *testing.T) {
	path := filepath.Join("..", "..", "frontend", "src", "Resources", "en-US.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("en-US.json not reachable from test: %v", err)
	}
	var messages map[string]string
	if err := json.Unmarshal(data, &messages); err != nil {
		t.Fatal(err)
	}
	for key, fallback := range builtinFallbacks {
		if messages[key] != fallback {
			t.Errorf("%s: fallback %q != en-US.json %q", key, fallback, messages[key])
		}
	}
}
