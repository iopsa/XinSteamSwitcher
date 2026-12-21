package shortcuts

import (
	"strings"
	"testing"
)

// Every shortcut entry point rejects a non-Steam platform with a clear error
// instead of touching a removed platform's account store.
func TestShortcutsRejectNonSteamPlatform(t *testing.T) {
	checks := map[string]func() error{
		"CreateAccountShortcut": func() error {
			_, err := CreateAccountShortcut("Discord", "123", "Name", "", "", "")
			return err
		},
		"CreatePlatformShortcut": func() error {
			_, err := CreatePlatformShortcut("Discord")
			return err
		},
		"DeletePlatformShortcut": func() error { return DeletePlatformShortcut("Discord") },
		"PlatformShortcutExists": func() error {
			_, err := PlatformShortcutExists("Discord")
			return err
		},
	}
	for name, check := range checks {
		if err := check(); err == nil || !strings.Contains(err.Error(), "only Steam is supported") {
			t.Errorf("%s(Discord) error = %v, want unsupported-platform error", name, err)
		}
	}
	if stem := ResolvedAccountShortcutStem("Discord", "123", "Name", ""); stem != "" {
		t.Errorf("ResolvedAccountShortcutStem(Discord) = %q, want empty", stem)
	}
}
