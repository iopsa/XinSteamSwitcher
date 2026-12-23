package winutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DesktopSearchDirs returns the user's candidate Desktop directories, most
// likely first: the real Known Folder location on Windows, then the
// historical guesses, which are still searched so shortcuts written by
// older builds (or left by a since-undone redirection) are found and
// removed instead of duplicated.
func DesktopSearchDirs() []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		key := strings.ToLower(filepath.Clean(p))
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	if known, ok := knownDesktopDir(); ok {
		add(known)
	}
	for _, dir := range guessedDesktopDirs() {
		add(dir)
	}
	return out
}

func guessedDesktopDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	add(filepath.Join(home, "Desktop"))
	add(filepath.Join(home, "OneDrive", "Desktop"))
	return out
}

// DesktopWriteDir returns the first Desktop directory that already exists on disk.
// It never falls back to a path it would have to create: once Known Folder Move has taken
// %UserProfile%\Desktop away, re-creating it produces a folder no shell surface shows, so writing a
// shortcut there succeeds while the user sees nothing.
func DesktopWriteDir() (string, error) {
	for _, dir := range DesktopSearchDirs() {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("no Desktop folder found for the current user")
}
