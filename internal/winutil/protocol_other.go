//go:build !windows

package winutil

// RegisterProtocol is a no-op outside Windows.
func RegisterProtocol(exePath string) error { return nil }

// RegisterProtocolIfMissingOrOwned is a no-op outside Windows.
func RegisterProtocolIfMissingOrOwned(exePath string) error { return nil }

// UnregisterProtocol is a no-op outside Windows.
func UnregisterProtocol(exePath string) error { return nil }
