package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Steam-only build: the auto-updater must stay removed so an update
// can never overwrite this build with a multi-platform release.
func TestNoUpstreamUpdater(t *testing.T) {
	src, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	for _, banned := range []string{"updater.HandleHelperMode", "internal/updatecheck", "internal/discordrpc", "internal/basic", "internal/battlenetauth", "internal/stability", "SubmitPending", "CrashSubmitted"} {
		if strings.Contains(body, banned) {
			t.Fatalf("main.go references %q; Steam-only build must not", banned)
		}
	}
}

// XSS sends no usage stats, crash reports, or feedback to TcNo/upstream.
// The api package must not regain those endpoints.
func TestNoUpstreamTelemetryEndpoints(t *testing.T) {
	src, err := os.ReadFile("../api/api.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	for _, banned := range []string{"api.tcno.co", "/stats/", "/crash/", "/feedback/", "stability/rate", "VersionCheckURL"} {
		if strings.Contains(body, banned) {
			t.Fatalf("internal/api/api.go references %q; telemetry/feedback endpoints must stay removed", banned)
		}
	}
}

// XSS contacts no TcNo runtime endpoints anywhere: app names come from
// Steam's store API, CS2 stats from Steam/Leetify, and translator credits
// are static attribution. The one allowed tcno.co string in Go source is
// the Steam Guard vault RPID, a crypto domain separator that must not
// change or existing vaults stop opening. Attribution links in docs
// (README) is not an endpoint and are not scanned.
func TestNoTcNoRuntimeEndpoints(t *testing.T) {
	const allowedRPID = "steamguard.tcno.co"
	check := func(path string, body []byte) {
		scrubbed := strings.ReplaceAll(string(body), allowedRPID, "")
		if strings.Contains(scrubbed, "tcno.co") {
			t.Fatalf("%s references a tcno.co endpoint; XSS must not contact TcNo", path)
		}
	}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// This file names the banned endpoint in its own assertions.
		if d.IsDir() || !strings.HasSuffix(path, ".go") || d.Name() == "main_guard_test.go" {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		check(path, body)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../main.go", "../assets/GameStats.json"} {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		check(path, body)
	}
}
