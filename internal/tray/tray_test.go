package tray

import (
	"reflect"
	"testing"
)

func TestTrayTextFallsBackWhenTranslationMissing(t *testing.T) {
	tests := []struct {
		name string
		tr   func(string, map[string]string) string
	}{
		{
			name: "translation key returned",
			tr:   func(key string, _ map[string]string) string { return key },
		},
		{
			name: "empty translation returned",
			tr:   func(string, map[string]string) string { return "" },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := trayText(tt.tr, "Tray_Switch", map[string]string{"account": "Marc"}, "Switch to: {account}")
			if got != "Switch to: Marc" {
				t.Fatalf("tray text = %q, want %q", got, "Switch to: Marc")
			}
		})
	}
}

func TestTrayTextUsesTranslation(t *testing.T) {
	tr := func(_ string, _ map[string]string) string { return "Cambiar a: Marc" }
	got := trayText(tr, "Tray_Switch", map[string]string{"account": "Marc"}, "Switch to: {account}")
	if got != "Cambiar a: Marc" {
		t.Fatalf("tray text = %q, want %q", got, "Cambiar a: Marc")
	}
}

func TestTrayImageCandidateIDs(t *testing.T) {
	if got, want := trayImageCandidateIDs("7656119"), []string{"7656119", "7656119_static"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Steam candidates = %#v, want %#v", got, want)
	}
}

func TestSteamIDFromTrayArg(t *testing.T) {
	for arg, want := range map[string]string{
		"+s:76561197960287930":     "76561197960287930",
		"+steam:76561197960287930": "76561197960287930",
		"+valve:76561197960287930": "76561197960287930",
	} {
		if got, ok := steamIDFromTrayArg(arg); !ok || got != want {
			t.Errorf("steamIDFromTrayArg(%q) = %q, %v; want %q, true", arg, got, ok, want)
		}
	}
	for _, arg := range []string{"+d:123", "+e:someid", "76561197960287930", "+s:", ""} {
		if got, ok := steamIDFromTrayArg(arg); ok {
			t.Errorf("steamIDFromTrayArg(%q) = %q, true; want rejection", arg, got)
		}
	}
}

func TestSteamOnlyTrayUsers(t *testing.T) {
	raw := map[string][]TrayUser{
		"Steam":   {{Name: "Main", Arg: "+s:76561197960287930"}, {Name: "Stale", Arg: "+d:123"}},
		"Discord": {{Name: "Other", Arg: "+d:123"}},
		"steam":   {{Name: "Alt", Arg: "+valve:76561197960287931"}},
	}
	got := steamOnlyTrayUsers(raw)
	if len(got) != 1 || len(got["Steam"]) != 2 {
		t.Fatalf("steamOnlyTrayUsers = %#v, want only the two Steam entries", got)
	}
}
