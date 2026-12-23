package ipc

import (
	"strings"
	"testing"
)

func TestValidateArgvLimits(t *testing.T) {
	if err := validateArgv([]string{"+s:123"}); err != nil {
		t.Fatal(err)
	}
	if err := validateArgv(make([]string, maxArgvCount+1)); err == nil {
		t.Fatal("too many args accepted")
	}
	if err := validateArgv([]string{strings.Repeat("x", maxArgBytes+1)}); err == nil {
		t.Fatal("oversized arg accepted")
	}
}
