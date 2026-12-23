// Package paths resolves the app's data directory layout.
package paths

import (
	"XinSteamSwitcher/internal/authenticatorstorage"
	"errors"
	"path/filepath"
	"strings"
	"sync"
)

var (
	dataRootMu  sync.RWMutex
	dataRoot    string
	dataRootSet bool
)

// InitDataRoot sets the resolved user data directory. Call once at startup from platform.InitDataPaths.
func InitDataRoot(dir string) {
	dataRootMu.Lock()
	dataRoot = filepath.Clean(dir)
	dataRootSet = true
	dataRootMu.Unlock()
}

// DataRoot returns the resolved user data directory set by [InitDataRoot].
func DataRoot() (string, error) {
	dataRootMu.RLock()
	defer dataRootMu.RUnlock()
	if !dataRootSet || dataRoot == "" {
		return "", errors.New("data root not initialized")
	}
	return dataRoot, nil
}

func SettingsDir() (string, error) { return dataSubDir("Settings") }

// LogDir returns the directory holding the app's on-disk logs.
func LogDir() (string, error) { return dataSubDir("Logs") }

// dataSubDir derives a fixed subdirectory of the data root on each call.
// Caching these behind sync.Once singletons meant ResetForTest rewrote them
// unsynchronized, racing background goroutines still resolving paths from
// the previous test - the DATA RACE go test -race reported in internal/steam.
func dataSubDir(name string) (string, error) {
	r, err := DataRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(r, name), nil
}

func SanitizePathSegment(name string) string {
	out := WindowsFileName(name, 0)
	if out == "" {
		return ""
	}
	return out
}

func windowsReservedFileStem(s string) bool {
	u := strings.ToUpper(strings.TrimSpace(s))
	switch u {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(u) == 4 {
		c := u[3]
		if c >= '0' && c <= '9' {
			if strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT") {
				return true
			}
		}
	}
	return false
}

// ResetForTest points the data root at a test directory. Derived dirs follow
// DataRoot on every call, so nothing else needs resetting.
func ResetForTest(dataDir string) {
	InitDataRoot(dataDir)
}

func LoginCacheDir(platformKey string) (string, error) {
	base, err := dataSubDir("LoginCache")
	if err != nil {
		return "", err
	}
	seg := SanitizePathSegment(platformKey)
	if seg == "" {
		seg = "platform"
	}
	return filepath.Join(base, seg), nil
}

func WwwrootDir() (string, error) { return dataSubDir("wwwroot") }

// WebViewCacheDir returns {DataRoot}/WebViewCache/ (WebView2 user-data folder on Windows).
func WebViewCacheDir() (string, error) { return dataSubDir("WebViewCache") }

func AccountBrowserDir() (string, error) {
	root, err := DataRoot()
	if err != nil {
		return "", err
	}
	return authenticatorstorage.Directory(root, "SteamBrowser", "AccountBrowser")
}
