package steambrowser

import (
	"errors"
	"testing"
)

func TestBrowserRefusesMissingStorage(t *testing.T) {
	if !Supported() {
		t.Skip("native browser unavailable")
	}
	s := NewService(nil, "", false)
	if s.Available() {
		t.Fatal("missing browser storage reported available")
	}
	if _, err := s.OpenBrowser("account", "store", "token"); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal("missing storage did not stop browser creation", err)
	}
}
