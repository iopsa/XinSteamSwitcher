//go:build !windows

package winutil

func SetStartupTrayTask(exePath string, enabled, force bool) error { return nil }
