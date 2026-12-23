//go:build windows

package platform

import "errors"

func makeFIFOForTest(path string) error { return errors.New("no FIFO on Windows") }
