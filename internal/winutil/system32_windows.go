//go:build windows

package winutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// systemBinaryPath resolves a Windows system binary to its absolute
// System32 (or Windows, for explorer) path. Bare names resolved
// through PATH - and the current directory on Windows - let a
// planted cmd.exe/powershell.exe/schtasks.exe beside a portable
// copy run in our place, elevated included (audit6 Medium/Low).
func systemBinaryPath(name string) (string, error) {
	root := strings.TrimSpace(os.Getenv("SystemRoot"))
	if root == "" || !filepath.IsAbs(root) {
		return "", errors.New("SystemRoot is not set; refusing to resolve " + name + " through PATH")
	}
	switch strings.ToLower(name) {
	case "explorer.exe":
		return filepath.Join(root, "explorer.exe"), nil
	case "powershell.exe":
		return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), nil
	default:
		return filepath.Join(root, "System32", name), nil
	}
}

func isSystemBinaryName(name string) bool {
	switch strings.ToLower(name) {
	case "cmd.exe", "powershell.exe", "schtasks.exe", "taskkill.exe", "explorer.exe", "reg.exe", "rundll32.exe":
		return true
	}
	return false
}
