package shortcuts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/winutil"
)

// CreateAccountShortcut builds a Desktop .lnk; for Steam, stateSuffix is persona argv index and stateTitle is an optional filename segment.
func CreateAccountShortcut(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin string) (ShortcutResult, error) {
	var err error
	platformKey, err = requireSteam(platformKey)
	if err != nil {
		return ShortcutResult{}, err
	}
	uniqueID = strings.TrimSpace(uniqueID)
	if uniqueID == "" {
		return ShortcutResult{}, fmt.Errorf("missing account id")
	}

	self, err := os.Executable()
	if err != nil {
		return ShortcutResult{}, err
	}
	self = filepath.Clean(self)

	desktop, err := winutil.DesktopWriteDir()
	if err != nil {
		return ShortcutResult{}, err
	}

	title := accountShortcutDesktopBaseName(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin)

	outPath := filepath.Join(desktop, title+".lnk")

	argv := "+s:" + uniqueID
	if strings.TrimSpace(stateSuffix) != "" {
		argv += ":" + strings.TrimSpace(stateSuffix)
	}

	icon := buildAccountShortcutIcon(platformKey, uniqueID)

	workDir := filepath.Dir(self)
	desc := fmt.Sprintf("XinSteamSwitcher - %s - %s", platformKey, title)
	appID := winutil.ShortcutAppUserModelID(platformKey, uniqueID, stateSuffix)
	if shortcutAlreadyMatches(outPath, self, argv, icon) {
		return ShortcutResult{Path: outPath, AlreadyExisted: true}, nil
	}
	// Two accounts can share a display name: the second shortcut must not
	// silently overwrite the first account's. Fall back to a
	// login/id-qualified name, then a numbered one. An existing file that
	// is not a shortcut to us at all is likewise left alone.
	if _, err := os.Lstat(outPath); err == nil {
		qualifier := shellShortcutStem(accountLogin)
		if qualifier == "" {
			qualifier = shellShortcutStem(uniqueID)
		}
		candidates := []string{}
		if qualifier != "" {
			candidates = append(candidates, sanitizeShortcutFileName(fmt.Sprintf("%s (%s)", title, qualifier)))
		}
		for i := 2; i <= 99; i++ {
			candidates = append(candidates, sanitizeShortcutFileName(fmt.Sprintf("%s (%d)", title, i)))
		}
		found := false
		for _, candidate := range candidates {
			p := filepath.Join(desktop, candidate+".lnk")
			if shortcutAlreadyMatches(p, self, argv, icon) {
				return ShortcutResult{Path: p, AlreadyExisted: true}, nil
			}
			if _, err := os.Lstat(p); os.IsNotExist(err) {
				outPath = p
				found = true
				break
			}
		}
		if !found {
			return ShortcutResult{}, fmt.Errorf("a different shortcut named %q already exists on the Desktop", title+".lnk")
		}
	}
	if err := winutil.WriteShortcutLnk(outPath, self, argv, workDir, desc, icon, appID); err != nil {
		return ShortcutResult{}, err
	}
	return ShortcutResult{Path: outPath}, nil
}

func shortcutFilenameFallback(platformKey, uniqueID, accountLogin string) string {
	_ = platformKey
	login := strings.TrimSpace(accountLogin)
	if login != "" {
		if s := shellShortcutStem(login); s != "" && !isDegenerateShortcutBasename(s) {
			return sanitizeShortcutFileName(s)
		}
	}
	if s := shellShortcutStem(uniqueID); s != "" && !isDegenerateShortcutBasename(s) {
		return sanitizeShortcutFileName(s)
	}
	return "XinSteamSwitcherShortcut"
}

func shellShortcutStem(s string) string {
	return strings.TrimSpace(paths.ShellShortcutBaseName(strings.TrimSpace(s), 180))
}

func resolvedAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin string) string {
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	base := strings.TrimSpace(displayName)
	if base == "" {
		base = uniqueID
	}
	sanBase := shellShortcutStem(base)
	if sanBase == "" || isDegenerateShortcutBasename(sanBase) {
		return shortcutFilenameFallback(platformKey, uniqueID, accountLogin)
	}
	return sanitizeShortcutFileName(sanBase)
}

func ResolvedAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin string) string {
	if _, err := requireSteam(platformKey); err != nil {
		return ""
	}
	return resolvedAccountShortcutStem(platform.SteamPlatformName, uniqueID, displayName, accountLogin)
}

func accountShortcutDesktopBaseName(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin string) string {
	var stateLabel string
	steamState := strings.EqualFold(platformKey, "Steam") && strings.TrimSpace(stateSuffix) != ""
	if steamState {
		stateLabel = strings.TrimSpace(stateTitle)
		if stateLabel == "" {
			stateLabel = steamPersonaStateFileLabel(strings.TrimSpace(stateSuffix))
		}
	}

	sanBase := resolvedAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin)
	if steamState && stateLabel != "" {
		return sanitizeShortcutFileName(fmt.Sprintf("%s (%s)", sanBase, stateLabel))
	}
	return sanBase
}

func isDegenerateShortcutBasename(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func steamPersonaStateFileLabel(numeric string) string {
	switch strings.TrimSpace(numeric) {
	case "0":
		return "Offline"
	case "1":
		return "Online"
	case "2":
		return "Busy"
	case "3":
		return "Away"
	case "4":
		return "Snooze"
	case "5":
		return "Looking to trade"
	case "6":
		return "Looking to play"
	case "7":
		return "Invisible"
	default:
		return numeric
	}
}

func sanitizeShortcutFileName(name string) string {
	out := paths.ShellShortcutBaseName(name, 180)
	if out == "" {
		return "XinSteamSwitcherShortcut"
	}
	return out
}
