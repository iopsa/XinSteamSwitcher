package buildinfo

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// build/config.yml is the single source of truth for the version: the Go
// binary embeds it and the NSIS task reads it. The generated/platform
// files below still carry literal copies (wails build-assets, nfpm,
// MSIX, plists, package.json, README) that cannot read config.yml, so
// this test fails when any of them drifts from it instead of the drift
// shipping silently. Bump config.yml, then update every file named here.
func TestVersionConsistency(t *testing.T) {
	version := Version()
	if version == "dev" || version == "" {
		t.Fatalf("Version() = %q, want the config.yml version", version)
	}
	cases := []struct {
		path    string
		pattern string
		want    string
	}{
		{"../README.md", `Current version: \*\*v([0-9.]+)\*\*`, version},
		{"../frontend/package.json", `"version": "([0-9.]+)"`, version},
		{"darwin/Info.plist", `<key>CFBundleVersion</key>\s*<string>([0-9.]+)</string>`, version},
		{"darwin/Info.plist", `<key>CFBundleShortVersionString</key>\s*<string>([0-9.]+)</string>`, version},
		{"darwin/Info.dev.plist", `<key>CFBundleVersion</key>\s*<string>([0-9.]+)</string>`, version},
		{"darwin/Info.dev.plist", `<key>CFBundleShortVersionString</key>\s*<string>([0-9.]+)</string>`, version},
		{"linux/nfpm/nfpm.yaml", `(?m)^version: "([0-9.]+)"`, version},
		{"windows/info.json", `"file_version": "([0-9.]+)"`, version + ".0"},
		{"windows/info.json", `"ProductVersion": "([0-9.]+)"`, version},
		{"windows/msix/app_manifest.xml", `(?m)^\s+Version="([0-9.]+)"`, version + ".0"},
		{"windows/msix/template.xml", `(?m)^\s+Version="([0-9.]+)"`, version + ".0"},
		{"windows/nsis/wails_tools.nsh", `!define INFO_PRODUCTVERSION "([0-9.]+)"`, version},
		{"windows/wails.exe.manifest", `assemblyIdentity[^>]*version="([0-9.]+)"`, version + ".0"},
	}
	for _, tc := range cases {
		data, err := os.ReadFile(filepath.FromSlash(tc.path))
		if err != nil {
			t.Errorf("%s: %v", tc.path, err)
			continue
		}
		m := regexp.MustCompile(tc.pattern).FindSubmatch(data)
		if m == nil {
			t.Errorf("%s: version pattern %q not found", tc.path, tc.pattern)
			continue
		}
		if got := string(m[1]); got != tc.want {
			t.Errorf("%s: version = %s, want %s (from build/config.yml)", tc.path, got, tc.want)
		}
	}
}
