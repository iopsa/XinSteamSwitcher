package platform

import (
	"encoding/json"
	"testing"
)

func TestApplySettingsBatchUpdateCommandPaletteHotkey(t *testing.T) {
	hotkey := "Control + p"
	settings := AppSettings{CommandPaletteHotkey: "Ctrl+K"}

	effects := applySettingsBatchUpdate(&settings, SettingsBatchUpdate{CommandPaletteHotkey: &hotkey})

	if settings.CommandPaletteHotkey != "Ctrl+P" {
		t.Fatalf("CommandPaletteHotkey = %q, want Ctrl+P", settings.CommandPaletteHotkey)
	}
	if !effects.dirty || effects.controllerSupport != nil {
		t.Fatalf("hotkey update effects = %#v", effects)
	}
}

func TestControllerSupportDefaultsOnWhenMissing(t *testing.T) {
	settings := AppSettings{}

	normalizeAppSettingsDefaults(&settings, map[string]json.RawMessage{})

	if !settings.ControllerSupportEnabled {
		t.Fatal("ControllerSupportEnabled should default to true when the key is absent")
	}
}

func TestControllerSupportPreservesExplicitFalse(t *testing.T) {
	settings := AppSettings{ControllerSupportEnabled: false}

	normalizeAppSettingsDefaults(&settings, map[string]json.RawMessage{
		"controllerSupportEnabled": json.RawMessage("false"),
	})

	if settings.ControllerSupportEnabled {
		t.Fatal("ControllerSupportEnabled should preserve explicit false")
	}
}

func TestApplySettingsBatchUpdateControllerSupport(t *testing.T) {
	off := false
	settings := AppSettings{ControllerSupportEnabled: true}

	effects := applySettingsBatchUpdate(&settings, SettingsBatchUpdate{ControllerSupportEnabled: &off})

	if settings.ControllerSupportEnabled {
		t.Fatal("ControllerSupportEnabled should be false")
	}
	if !effects.dirty {
		t.Fatal("controller support update should mark settings dirty")
	}
	if effects.controllerSupport == nil || *effects.controllerSupport {
		t.Fatalf("controller support effect = %#v, want explicit false", effects.controllerSupport)
	}
}

func TestNormalizeCommandPaletteHotkey(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "default for empty", value: "", want: "Ctrl+K"},
		{name: "legacy control alias", value: "Control + p", want: "Ctrl+P"},
		{name: "multiple modifiers", value: "ctrl+shift+k", want: "Ctrl+Shift+K"},
		{name: "function key", value: "Alt+F4", want: "Alt+F4"},
		{name: "single key rejected", value: "K", want: "Ctrl+K"},
		{name: "escape rejected", value: "Ctrl+Escape", want: "Ctrl+K"},
		{name: "duplicate modifier rejected", value: "Ctrl+Control+K", want: "Ctrl+K"},
		{name: "extra key rejected", value: "Ctrl+K+P", want: "Ctrl+K"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeCommandPaletteHotkey(tt.value); got != tt.want {
				t.Fatalf("normalizeCommandPaletteHotkey(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestAddToSteamManagedInheritsAnAlreadyEnabledOption(t *testing.T) {
	// Upgraders' files predate the flag. Reading them as never-managed would
	// stop the background pass for the people who already use the feature.
	settings := AppSettings{AddToSteam: true}

	normalizeAppSettingsDefaults(&settings, map[string]json.RawMessage{
		"addToSteam": json.RawMessage("true"),
	})

	if !settings.AddToSteamManaged {
		t.Fatal("an option already turned on should read as managed")
	}
}

func TestAddToSteamManagedSurvivesTheOptionBeingOff(t *testing.T) {
	// Turning the option off is exactly when the pass has to keep running, so a
	// stored true must not be recomputed from AddToSteam.
	settings := AppSettings{AddToSteamManaged: true}

	normalizeAppSettingsDefaults(&settings, map[string]json.RawMessage{
		"addToSteamManaged": json.RawMessage("true"),
	})

	if !settings.AddToSteamManaged {
		t.Fatal("a stored AddToSteamManaged should survive the option being off")
	}
}
