//go:build windows

package winutil

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// protocolScheme is the only URL scheme this app registers.
// staleProtocolScheme is never registered or parsed; it is only deleted by
// UnregisterProtocol so an entry left by an older install does not linger.
const (
	protocolScheme      = "xss"
	staleProtocolScheme = "tcno"
)

// RegisterProtocol writes HKCR\xss with Shell\Open\Command pointing at exe
// with "%1".
func RegisterProtocol(exePath string) error {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return fmt.Errorf("empty exe path")
	}

	return registerProtocolScheme(protocolScheme, exePath)
}

func registerProtocolScheme(scheme, exePath string) error {
	k, _, err := registry.CreateKey(registry.CLASSES_ROOT, scheme, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if err := k.SetStringValue("", "URL:XinSteamSwitcher"); err != nil {
		return err
	}
	if err := k.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}

	sub := scheme + `\shell\open\command`
	cmdKey, _, err := registry.CreateKey(registry.CLASSES_ROOT, sub, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmdKey.Close()

	cmd := fmt.Sprintf("\"%s\" \"%%1\"", exePath)
	return cmdKey.SetStringValue("", cmd)
}

// UnregisterProtocol removes HKCR\xss, plus any stale HKCR\tcno entry an
// older install left behind (best-effort; delete children first). Called
// only when the user turns the protocol handler off, so no scheme is left
// pointing at this exe.
func UnregisterProtocol() error {
	for _, scheme := range []string{protocolScheme, staleProtocolScheme} {
		_ = registry.DeleteKey(registry.CLASSES_ROOT, scheme+`\shell\open\command`)
		_ = registry.DeleteKey(registry.CLASSES_ROOT, scheme+`\shell\open`)
		_ = registry.DeleteKey(registry.CLASSES_ROOT, scheme+`\shell`)
		_ = registry.DeleteKey(registry.CLASSES_ROOT, scheme)
	}
	return nil
}
