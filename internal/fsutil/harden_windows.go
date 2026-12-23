//go:build windows

package fsutil

import (
	"fmt"
	"os"
	"os/user"

	"golang.org/x/sys/windows"
)

// HardenPrivatePath restricts path to its owner plus SYSTEM with a
// protected (non-inheriting) DACL. Unix permission bits are meaningless on
// Windows, so a file written 0o600 there still inherits whatever ACL its
// folder carries - on a shared or custom location that can be every local
// user. Directories get inheritable ACEs so children created later are
// covered too.
func HardenPrivatePath(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	inherit := ""
	if st.IsDir() {
		inherit = "OICI"
	}
	sddl := "D:P(A;" + inherit + ";FA;;;SY)(A;" + inherit + ";FA;;;" + u.Uid + ")"
	// Preserve the existing owner's access: when a different admin
	// account runs the app first against a folder the real user owns
	// (portable/shared location), an owner-only DACL for the admin
	// locked the actual user out of their own data (audit5 Medium).
	if sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION); err == nil {
		if owner, _, err := sd.Owner(); err == nil && owner != nil {
			if ownerSID := owner.String(); ownerSID != "" && ownerSID != u.Uid {
				sddl += "(A;" + inherit + ";FA;;;" + ownerSID + ")"
			}
		}
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("build DACL: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read DACL: %w", err)
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
}
