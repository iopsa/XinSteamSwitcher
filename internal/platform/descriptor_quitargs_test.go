package platform

import "testing"

// QuitArgs is the only way to close Steam when it ignores WM_CLOSE, and a renamed or dropped field regresses silently rather than failing the build.
func TestDescriptorQuitArgsParse(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want []string
	}{
		{"with quit", `{"Platforms":{"Steam":{"ExesToEnd":["steam.exe"],"Extras":{"QuitArgs":"-shutdown"}}}}`, []string{"-shutdown"}},
		{"multi arg", `{"Platforms":{"Steam":{"ExesToEnd":["steam.exe"],"Extras":{"QuitArgs":"  --quit  --now "}}}}`, []string{"--quit", "--now"}},
		{"no quit", `{"Platforms":{"Steam":{"ExesToEnd":["steam.exe"],"Extras":{"CachePaths":["x"]}}}}`, nil},
	} {
		d, err := ParseDescriptor([]byte(tc.raw), SteamPlatformName)
		if err != nil {
			t.Fatalf("%s: ParseDescriptor: %v", tc.name, err)
		}
		got := LaunchArgTokens(d.Extras.QuitArgs)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
			}
		}
	}
}

// A catalog that still lists other platforms must not make them reachable:
// descriptor lookups for them are rejected, Steam's still works.
func TestParseDescriptorRejectsNonSteamPlatform(t *testing.T) {
	raw := []byte(`{"Platforms":{"Steam":{"Identifiers":["s"]},"Discord":{"Identifiers":["d"]}}}`)
	if _, err := ParseDescriptor(raw, "Discord"); err == nil {
		t.Fatal("ParseDescriptor(Discord) succeeded, want unsupported-platform error")
	}
	if _, err := ParsePlatformEntry(raw, "Discord"); err == nil {
		t.Fatal("ParsePlatformEntry(Discord) succeeded, want unsupported-platform error")
	}
	if _, err := ParseDescriptor(raw, SteamPlatformName); err != nil {
		t.Fatalf("ParseDescriptor(Steam): %v", err)
	}
	names, err := parsePlatformNames(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != SteamPlatformName {
		t.Fatalf("names = %v, want [Steam]", names)
	}
}
