package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/platform"
)

func setShowSteamSwitcher(steamRoot string, show bool) error {
	path := filepath.Join(steamRoot, "config", "config.vdf")
	platform.EmitActionBarStatusI18nVars("Status_UpdatingFile", map[string]string{"file": "config.vdf"})
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	val := "0"
	if show {
		val = "1"
	}
	out, changed, err := setAlwaysShowUserChooser(string(raw), val)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	return fsutil.WriteFileAtomic(path, []byte(out), 0o644)
}

// setAlwaysShowUserChooser sets AlwaysShowUserChooser in config.vdf text,
// creating the key (and the Software/Valve/Steam section around it) when it
// is absent. Steam only writes the key after the chooser preference has been
// touched once, so replacing an existing line alone silently no-opped on
// exactly the installs that had never set it.
func setAlwaysShowUserChooser(s, val string) (string, bool, error) {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if strings.Contains(line, `"AlwaysShowUserChooser"`) {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			next := indent + "\"AlwaysShowUserChooser\"\t\t\"" + val + "\""
			if next == line {
				return s, false, nil
			}
			lines[i] = next
			return strings.Join(lines, "\n"), true, nil
		}
	}
	// No key: insert it just before the closing brace of the "Steam" section.
	if _, end, ok := vdfSectionRange(lines, "Steam"); ok {
		indent := lines[end][:len(lines[end])-len(strings.TrimLeft(lines[end], " \t"))] + "\t"
		entry := indent + "\"AlwaysShowUserChooser\"\t\t\"" + val + "\""
		lines = append(lines[:end:end], append([]string{entry}, lines[end:]...)...)
		return strings.Join(lines, "\n"), true, nil
	}
	// No Steam section either: add the whole chain inside the root section.
	if _, end, ok := vdfRootRange(lines); ok {
		indent := lines[end][:len(lines[end])-len(strings.TrimLeft(lines[end], " \t"))]
		block := []string{
			indent + "\t\"Software\"",
			indent + "\t{",
			indent + "\t\t\"Valve\"",
			indent + "\t\t{",
			indent + "\t\t\t\"Steam\"",
			indent + "\t\t\t{",
			indent + "\t\t\t\t\"AlwaysShowUserChooser\"\t\t\"" + val + "\"",
			indent + "\t\t\t}",
			indent + "\t\t}",
			indent + "\t}",
		}
		lines = append(lines[:end:end], append(block, lines[end:]...)...)
		return strings.Join(lines, "\n"), true, nil
	}
	if strings.TrimSpace(s) == "" {
		return "\"InstallConfigStore\"\n{\n\t\"Software\"\n\t{\n\t\t\"Valve\"\n\t\t{\n\t\t\t\"Steam\"\n\t\t\t{\n\t\t\t\t\"AlwaysShowUserChooser\"\t\t\"" + val + "\"\n\t\t\t}\n\t\t}\n\t}\n}\n", true, nil
	}
	return s, false, fmt.Errorf("config.vdf: no section to hold AlwaysShowUserChooser")
}

// vdfSectionRange finds a `"name" { ... }` section and returns the line
// indexes of its opening key line and its matching closing brace. Braces
// inside quoted strings are not counted.
func vdfSectionRange(lines []string, name string) (int, int, bool) {
	for i, line := range lines {
		if strings.TrimSpace(line) != `"`+name+`"` {
			continue
		}
		open := -1
		for j := i; j < len(lines) && j <= i+2; j++ {
			if strings.Contains(lines[j], "{") {
				open = j
				break
			}
			if j > i && strings.TrimSpace(lines[j]) != "" {
				break
			}
		}
		if open < 0 {
			continue
		}
		if end, ok := vdfMatchingBrace(lines, open); ok {
			return i, end, true
		}
	}
	return 0, 0, false
}

// vdfRootRange returns the closing-brace line of the first top-level section.
func vdfRootRange(lines []string) (int, int, bool) {
	for i, line := range lines {
		if strings.Contains(line, "{") {
			if end, ok := vdfMatchingBrace(lines, i); ok {
				return i, end, true
			}
			return 0, 0, false
		}
	}
	return 0, 0, false
}

func vdfMatchingBrace(lines []string, open int) (int, bool) {
	depth := 0
	for i := open; i < len(lines); i++ {
		depth += vdfBraceDelta(lines[i])
		if depth == 0 {
			return i, true
		}
		if depth < 0 {
			return 0, false
		}
	}
	return 0, false
}

func vdfBraceDelta(line string) int {
	delta := 0
	inQuote := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if inQuote {
				i++
			}
		case '"':
			inQuote = !inQuote
		case '{':
			if !inQuote {
				delta++
			}
		case '}':
			if !inQuote {
				delta--
			}
		}
	}
	return delta
}
