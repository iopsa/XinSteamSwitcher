package cli

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

func TestParsePassthroughLaunchArgs(t *testing.T) {
	idx := &PlatformIndex{
		Names: map[string]string{"steam": "Steam"},
	}
	argv := []string{"+s:76561197960287930", "-dev", "-x", "-y"}
	p, err := Parse(argv, idx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindSwapSteam {
		t.Fatalf("kind: got %v want KindSwapSteam", p.Kind)
	}
	if p.SteamID64 != "76561197960287930" {
		t.Fatalf("steam id: got %q", p.SteamID64)
	}
	want := []string{"-dev", "-x", "-y"}
	if !reflect.DeepEqual(p.PassthroughLaunchArgs, want) {
		t.Fatalf("passthrough: got %#v want %#v", p.PassthroughLaunchArgs, want)
	}
}

func TestParseProtocolSteamSwap(t *testing.T) {
	for _, tc := range []struct {
		name  string
		argv  []string
		state int
	}{
		{"legacy single backslash", []string{`xss:\s:76561197960287930`}, -1},
		{"legacy double backslash", []string{`xss:\\s:76561197960287930`}, -1},
		{"modern quoted payload", []string{"xss://s:76561197960287930"}, -1},
		{"persona", []string{"xss://s:76561197960287930:3"}, 3},
		{"case and whitespace", []string{" XSS:///s:76561197960287930:0 "}, 0},
		{"explicit plus", []string{"xss://+s:76561197960287930"}, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(tc.argv, nil)
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != KindSwapSteam || p.PlatformKey != "Steam" ||
				p.SteamID64 != "76561197960287930" || p.PersonaState != tc.state {
				t.Fatalf("got %#v", p)
			}
			if len(p.PassthroughLaunchArgs) != 0 || !p.NeedsHeadlessMutex() {
				t.Fatalf("expected a swap with no passthrough arguments, got %#v", p)
			}
		})
	}
}

// Game launching was removed with the game-reading menu. Every form an old
// game-account shortcut may carry is rejected by name, never forwarded to
// steam.exe as a passthrough argument and never silently dropped after a swap.
func TestParseRejectsRemovedGameLaunch(t *testing.T) {
	for _, argv := range [][]string{
		{"+s:76561197960287930", "--run-appid=945360"},
		{"+s:76561197960287930", "-run-appid=945360"},
		{"+s:76561197960287930", "--run-shortcut=My%20Game.lnk"},
		{"+s:76561197960287930", "steam://rungameid/730"},
		{"steam://rungameid/730"},
		{"xss://s:76561197960287930 steam://rungameid/730"},
		{`xss:\s:76561197960287930 steam://rungameid/730`},
		{"xss://s:76561197960287930:3%20steam://rungameid/730"},
	} {
		p, err := Parse(argv, nil)
		if err == nil {
			t.Errorf("Parse(%q) = %#v, want removed-game-launch error", argv, p)
		} else if !strings.Contains(err.Error(), "game launching was removed") {
			t.Errorf("Parse(%q) error = %q, want it to say game launching was removed", argv, err)
		}
	}
}

func TestParseProtocolCommands(t *testing.T) {
	idx := &PlatformIndex{
		Names:             map[string]string{"steam": "Steam", "discord": "Discord"},
		IdentifierAliases: map[string]string{"d": "Discord", "valve": "Steam"},
	}
	for _, tc := range []struct {
		arg      string
		kind     Kind
		platform string
	}{
		{"xss://s:76561197960287930", KindSwapSteam, "Steam"},
		{`xss:\valve:76561197960287930`, KindSwapSteam, "Steam"},
		{"xss://logout:Steam", KindLogout, ""},
		{"xss://Steam", KindOpenPage, ""},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			p, err := Parse([]string{tc.arg}, idx)
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != tc.kind || p.PlatformKey != tc.platform {
				t.Fatalf("got %#v", p)
			}
		})
	}
}

// Non-Steam platform arguments are rejected with a clear error, however they
// arrive: swap prefix, protocol link, page, list filter or logout target.
func TestParseRejectsNonSteamPlatforms(t *testing.T) {
	idx := &PlatformIndex{
		Names:             map[string]string{"steam": "Steam", "discord": "Discord", "epic games": "Epic Games"},
		IdentifierAliases: map[string]string{"d": "Discord", "e": "Epic Games", "valve": "Steam"},
	}
	for _, argv := range [][]string{
		{"+d:123456789012345678"},
		{"+e:someid"},
		{"+discord:123"},
		{"xss://d:123456789012345678"},
		{"xss://Discord"},
		{"--page=Discord"},
		{"--page=Epic Games"},
		{"Discord"},
		{"--list-accounts=Discord"},
		{"--list-accounts=e"},
		{"logout:Discord"},
		{"xss://logout:Discord"},
		{"+unknown:123"},
	} {
		p, err := Parse(argv, idx)
		if err == nil {
			t.Errorf("Parse(%q) = %#v, want unsupported-platform error", argv, p)
		} else if !strings.Contains(err.Error(), "only Steam is supported") {
			t.Errorf("Parse(%q) error = %q, want it to say only Steam is supported", argv, err)
		}
	}
	// Steam spellings still work without a loaded catalog.
	for _, argv := range [][]string{
		{"+s:76561197960287930"},
		{"+steam:76561197960287930"},
		{"+valve:76561197960287930"},
		{"--page=Steam"},
		{"--list-accounts=valve"},
		{"logout:steam"},
		{"Steam"},
	} {
		if _, err := Parse(argv, nil); err != nil {
			t.Errorf("Parse(%q, nil) = %v, want success", argv, err)
		}
	}
}

func TestParsePlusTokenAcceptsAnyIdentifierAlias(t *testing.T) {
	idx := &PlatformIndex{
		Names:             map[string]string{"steam": "Steam"},
		FirstIdentifier:   map[string]string{"s": "Steam"},
		IdentifierAliases: map[string]string{"s": "Steam", "steam": "Steam", "valve": "Steam"},
	}
	p, err := Parse([]string{"+valve:76561197960287930"}, idx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindSwapSteam || p.PlatformKey != "Steam" || p.SteamID64 != "76561197960287930" {
		t.Fatalf("got %#v", p)
	}
}

func TestParseOpenPageAcceptsIdentifierAlias(t *testing.T) {
	idx := &PlatformIndex{
		Names:             map[string]string{"steam": "Steam"},
		IdentifierAliases: map[string]string{"steam": "Steam", "valve": "Steam"},
	}
	p, err := Parse([]string{"--page=valve"}, idx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindOpenPage || p.OpenPage != "Steam" {
		t.Fatalf("got %#v", p)
	}
}

func TestParseOpenPageFlag(t *testing.T) {
	idx := &PlatformIndex{
		Names: map[string]string{"steam": "Steam"},
	}
	p, err := Parse([]string{"--page=steam"}, idx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindOpenPage || p.OpenPage != "Steam" {
		t.Fatalf("got %#v", p)
	}
	j := p.RouteJSONForOpenPage()
	if j == "" || !strings.Contains(j, "Steam") {
		t.Fatalf("route json: %q", j)
	}
}

// A restart-as-admin from the settings pane has to land back on it, not on the
// platform page a bare name would resolve to.
func TestParseOpenPageSubPageRoute(t *testing.T) {
	idx := &PlatformIndex{Names: map[string]string{"steam": "Steam"}}
	p, err := Parse([]string{"--open-page=settings"}, idx)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.RouteJSONForOpenPage(); got != `{"page":"settings"}` {
		t.Fatalf("route json: %q", got)
	}
}

func TestParseLogLevel(t *testing.T) {
	idx := &PlatformIndex{Names: map[string]string{"steam": "Steam"}}
	p, err := Parse([]string{"--log-level=warn", "Steam"}, idx)
	if err != nil {
		t.Fatal(err)
	}
	if !p.LogLevelSet || p.LogLevel != slog.LevelWarn {
		t.Fatalf("log level: got set=%v level=%v", p.LogLevelSet, p.LogLevel)
	}
	if p.EffectiveSlogLevel() != slog.LevelWarn {
		t.Fatalf("effective: %v", p.EffectiveSlogLevel())
	}
}

func TestParseVerboseSetsDebug(t *testing.T) {
	p, err := Parse([]string{"-v"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Verbose != true || p.EffectiveSlogLevel() != slog.LevelDebug {
		t.Fatalf("got %#v effective=%v", p, p.EffectiveSlogLevel())
	}
}

func TestParseLogLevelOverridesVerbose(t *testing.T) {
	p, err := Parse([]string{"-v", "--log-level=error"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.EffectiveSlogLevel() != slog.LevelError {
		t.Fatalf("want error, got %v", p.EffectiveSlogLevel())
	}
}

func TestParseDuplicateLogLevel(t *testing.T) {
	_, err := Parse([]string{"--log-level=info", "--log-level=debug"}, nil)
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("want duplicate error, got %v", err)
	}
}

func TestParseAllowSteamGuardCapture(t *testing.T) {
	for _, arg := range []string{"--allow-steamguard-capture", "-allow-steamguard-capture"} {
		parsed, err := Parse([]string{arg}, nil)
		if err != nil || !parsed.AllowSteamGuardCapture {
			t.Fatalf("%s: parsed = %#v, err = %v", arg, parsed.AllowSteamGuardCapture, err)
		}
	}
	// Absent by default: capture stays blocked unless it is asked for.
	parsed, err := Parse([]string{"--verbose"}, nil)
	if err != nil || parsed.AllowSteamGuardCapture {
		t.Fatalf("parsed = %#v, err = %v", parsed.AllowSteamGuardCapture, err)
	}
}
