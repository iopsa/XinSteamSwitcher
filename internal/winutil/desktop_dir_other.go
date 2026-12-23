//go:build !windows

package winutil

func knownDesktopDir() (string, bool) { return "", false }
