//go:build !windows

package platform

import "syscall"

func makeFIFOForTest(path string) error { return syscall.Mkfifo(path, 0o600) }
