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
