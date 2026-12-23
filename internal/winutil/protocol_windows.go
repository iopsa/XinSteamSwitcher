//go:build windows

package winutil

import (
	"errors"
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

// Per-user class registration: HKCU\Software\Classes is merged into HKCR
// for this user and is writable without elevation, unlike HKCR itself
// (which writes through to HKLM and fails for standard users).
const classesPath = `Software\Classes\`

// RegisterProtocol writes HKCU\Software\Classes\xss with
// Shell\Open\Command pointing at exe with "%1".
func RegisterProtocol(exePath string) error {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return fmt.Errorf("empty exe path")
	}
	return registerProtocolScheme(protocolScheme, exePath)
}

// RegisterProtocolIfMissingOrOwned is the every-launch sync variant: if
// xss:// already points at another existing copy, that copy keeps it -
// two copies with the setting on used to steal the scheme from each
// other on every start. An explicit settings toggle uses
// RegisterProtocol and takes ownership.
func RegisterProtocolIfMissingOrOwned(exePath string) error {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return fmt.Errorf("empty exe path")
	}
	if !protocolRegistrationOwned(registry.CURRENT_USER, classesPath+protocolScheme, protocolScheme, exePath) {
		return nil
	}
	return registerProtocolScheme(protocolScheme, exePath)
}

func registerProtocolScheme(scheme, exePath string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, classesPath+scheme, registry.SET_VALUE)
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
	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, classesPath+scheme+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", fmt.Sprintf("\"%s\" \"%%1\"", exePath))
}

// UnregisterProtocol removes the per-user xss entry (and stale tcno),
// but only when the registration belongs to exePath (or is stale): a
// portable copy that registered xss:// for itself must keep working
// when the installed copy syncs its own protocol-off setting, and vice
// versa. Missing keys are success; real failures are reported, never
// swallowed. A legacy HKCR entry from an old elevated install is
// cleaned best-effort under the same ownership rule: a standard user
// cannot delete it, and the per-user entry above is the one this build
// owns.
func UnregisterProtocol(exePath string) error {
	var errs []error
	for _, scheme := range []string{protocolScheme, staleProtocolScheme} {
		if protocolRegistrationOwned(registry.CURRENT_USER, classesPath+scheme, scheme, exePath) {
			for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ``} {
				err := registry.DeleteKey(registry.CURRENT_USER, classesPath+scheme+sub)
				if err != nil && !errors.Is(err, registry.ErrNotExist) {
					errs = append(errs, fmt.Errorf("delete %s%s: %w", scheme, sub, err))
				}
			}
		}
		// Legacy machine-wide entry: best-effort only.
		if protocolRegistrationOwned(registry.CLASSES_ROOT, scheme, scheme, exePath) {
			for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ``} {
				_ = registry.DeleteKey(registry.CLASSES_ROOT, scheme+sub)
			}
		}
	}
	return errors.Join(errs...)
}

// protocolRegistrationOwned reports whether the scheme registration at
// root\keyPath may be deleted by this copy. A missing registration is
// trivially owned (deleting it is a no-op success).
func protocolRegistrationOwned(root registry.Key, keyPath, scheme, exePath string) bool {
	k, err := registry.OpenKey(root, keyPath+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return errors.Is(err, registry.ErrNotExist)
	}
	defer k.Close()
	cmd, _, err := k.GetStringValue("")
	if err != nil {
		return errors.Is(err, registry.ErrNotExist)
	}
	if scheme == staleProtocolScheme {
		return commandOwnedByExeNames(cmd, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe")
	}
	return commandOwnedByExe(cmd, exePath)
}
