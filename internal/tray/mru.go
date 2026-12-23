package tray

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"XinSteamSwitcher/internal/fsutil"
	"XinSteamSwitcher/internal/paths"
)

const trayUsersFile = "Tray_Users.json"

// testTrayUsersPath, when non-empty, overrides the tray JSON path (for unit tests only).
var testTrayUsersPath string

var trayUsersMu sync.Mutex

// TrayUser is one remembered account entry (compatible shape with legacy Tray_Users.json).
type TrayUser struct {
	Name string `json:"Name"`
	Arg  string `json:"Arg"`
}

func trayUsersPath() (string, error) {
	if strings.TrimSpace(testTrayUsersPath) != "" {
		return testTrayUsersPath, nil
	}
	root, err := paths.DataRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, trayUsersFile), nil
}

// LoadUsers reads Tray_Users.json into a map platform -> list (may be empty).
func LoadUsers() (map[string][]TrayUser, error) {
	trayUsersMu.Lock()
	defer trayUsersMu.Unlock()
	return loadUsersUnlocked()
}

func loadUsersUnlocked() (map[string][]TrayUser, error) {
	p, err := trayUsersPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string][]TrayUser{}, nil
		}
		return nil, err
	}
	var raw map[string][]TrayUser
	if err := json.Unmarshal(data, &raw); err != nil {
		recovered := steamOnlyTrayUsers(recoverMalformedTrayUsers(data))
		if len(recovered) > 0 {
			_ = saveUsersUnlocked(recovered)
			return recovered, nil
		}
		return map[string][]TrayUser{}, nil
	}
	if raw == nil {
		raw = map[string][]TrayUser{}
	}
	return steamOnlyTrayUsers(raw), nil
}

// steamOnlyTrayUsers keeps only the Steam list, under its canonical key, and
// only entries whose arg is a Steam swap. A Tray_Users.json written by a
// multi-platform build therefore shows (and, on the next save, keeps) Steam
// accounts alone.
func steamOnlyTrayUsers(raw map[string][]TrayUser) map[string][]TrayUser {
	out := map[string][]TrayUser{}
	for platformKey, list := range raw {
		if !strings.EqualFold(strings.TrimSpace(platformKey), "Steam") {
			continue
		}
		for _, u := range list {
			if _, ok := steamIDFromTrayArg(u.Arg); ok {
				out["Steam"] = append(out["Steam"], u)
			}
		}
	}
	return out
}

var (
	keyRe = regexp.MustCompile(`"((?:\\.|[^"\\])*)"\s*:\s*\[`)
	objRe = regexp.MustCompile(`(?s)\{.*?\}`)
)

func recoverMalformedTrayUsers(data []byte) map[string][]TrayUser {
	s := string(data)
	out := map[string][]TrayUser{}

	for _, loc := range keyRe.FindAllStringSubmatchIndex(s, -1) {
		if len(loc) < 4 {
			continue
		}
		nameRaw := s[loc[2]:loc[3]]
		platformKey, err := strconv.Unquote(`"` + nameRaw + `"`)
		if err != nil {
			platformKey = nameRaw
		}
		platformKey = strings.TrimSpace(platformKey)
		if platformKey == "" {
			continue
		}

		openBracket := strings.LastIndex(s[loc[0]:loc[1]], "[")
		if openBracket < 0 {
			continue
		}
		arrayStart := loc[0] + openBracket
		arrayEnd := matchingBracketIndex(s, arrayStart)
		if arrayEnd <= arrayStart {
			continue
		}

		arrayBody := s[arrayStart+1 : arrayEnd]
		for _, objLoc := range objRe.FindAllStringIndex(arrayBody, -1) {
			obj := arrayBody[objLoc[0]:objLoc[1]]
			var u TrayUser
			if err := json.Unmarshal([]byte(obj), &u); err != nil {
				continue
			}
			u.Name = strings.TrimSpace(u.Name)
			u.Arg = strings.TrimSpace(u.Arg)
			if u.Arg == "" {
				continue
			}
			out[platformKey] = append(out[platformKey], u)
		}
	}
	return out
}

func matchingBracketIndex(s string, open int) int {
	if open < 0 || open >= len(s) || s[open] != '[' {
		return -1
	}
	depth := 0
	inString := false
	escaped := false
	for i := open; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// saveUsersUnlocked writes the MRU file. Callers must hold trayUsersMu:
// loadUsersUnlocked calls it while recovering a malformed file, and the
// read-modify-write entry points hold the lock across load and save so a
// concurrent writer cannot be overwritten by a stale snapshot.
func saveUsersUnlocked(m map[string][]TrayUser) error {
	p, err := trayUsersPath()
	if err != nil {
		return err
	}
	if m == nil {
		m = map[string][]TrayUser{}
	}
	data, err := json.MarshalIndent(sortedTrayMap(m), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, data, 0o644)
}

func sortedTrayMap(m map[string][]TrayUser) map[string][]TrayUser {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string][]TrayUser, len(keys))
	for _, k := range keys {
		out[k] = m[k]
	}
	return out
}

// SyncPlatformUsers removes stale/duplicate entries for a platform and refreshes
// names for entries that are still valid. It does not add accounts that are not
// already present in the tray MRU. maxAccounts <= 0 means no tray accounts:
// the list is cleared, not left showing forever.
func SyncPlatformUsers(platformKey string, argNames map[string]string, maxAccounts int) error {
	platformKey = strings.TrimSpace(platformKey)
	if !strings.EqualFold(platformKey, "Steam") {
		return fmt.Errorf("unsupported platform %q: only Steam is supported", platformKey)
	}
	platformKey = "Steam"

	valid := make(map[string]string, len(argNames))
	for arg, name := range argNames {
		arg = strings.TrimSpace(arg)
		if arg == "" {
			continue
		}
		valid[arg] = strings.TrimSpace(name)
		// By account as well as exact arg: a legacy entry
		// (+steam:<id>, +s:<id>:<persona>) for a still-known account
		// matched nothing here and was dropped by the sync, so the
		// account silently vanished from the tray instead of being
		// rewritten in canonical form. Forget already matched by
		// account; the sync now agrees with it.
		if id, ok := steamIDFromTrayArg(arg); ok {
			valid["+s:"+id] = strings.TrimSpace(name)
		}
	}

	trayUsersMu.Lock()
	defer trayUsersMu.Unlock()
	trayUsers, err := loadUsersUnlocked()
	if err != nil {
		return err
	}
	list := trayUsers[platformKey]
	if len(list) == 0 {
		return nil
	}
	if maxAccounts <= 0 {
		trayUsers[platformKey] = []TrayUser{}
		return saveUsersUnlocked(trayUsers)
	}

	filtered := make([]TrayUser, 0, len(list))
	seen := map[string]struct{}{}
	for _, u := range list {
		arg := strings.TrimSpace(u.Arg)
		// Canonicalise a legacy spelling to +s:<id> for the lookup
		// and the stored entry, deduping by account so a legacy and
		// a canonical entry for one account collapse to one row.
		if id, ok := steamIDFromTrayArg(arg); ok {
			arg = "+s:" + id
		}
		name, ok := valid[arg]
		if !ok {
			continue
		}
		if _, ok := seen[arg]; ok {
			continue
		}
		seen[arg] = struct{}{}
		if name == "" {
			name = strings.TrimSpace(u.Name)
		}
		filtered = append(filtered, TrayUser{Name: name, Arg: arg})
	}
	for len(filtered) > maxAccounts {
		filtered = filtered[:len(filtered)-1]
	}
	trayUsers[platformKey] = filtered
	return saveUsersUnlocked(trayUsers)
}

// PruneToMax trims the platform list to maxAccounts entries (<= 0 clears it)
// without needing account data, so a lowered tray max applies immediately
// even when the Steam folder cannot be resolved for a full sync.
func PruneToMax(platformKey string, maxAccounts int) error {
	if !strings.EqualFold(strings.TrimSpace(platformKey), "Steam") {
		return fmt.Errorf("unsupported platform %q: only Steam is supported", platformKey)
	}
	trayUsersMu.Lock()
	defer trayUsersMu.Unlock()
	trayUsers, err := loadUsersUnlocked()
	if err != nil {
		return err
	}
	list := trayUsers["Steam"]
	if maxAccounts <= 0 {
		if len(list) == 0 {
			return nil
		}
		trayUsers["Steam"] = []TrayUser{}
		return saveUsersUnlocked(trayUsers)
	}
	if len(list) <= maxAccounts {
		return nil
	}
	trayUsers["Steam"] = list[:maxAccounts]
	return saveUsersUnlocked(trayUsers)
}

// AddUser inserts or moves an account to the front of the platform list and
// trims to max. max<=0 records nothing and clears what was there.
func AddUser(platformKey, arg, name string, maxAccounts int) error {
	platformKey = strings.TrimSpace(platformKey)
	arg = strings.TrimSpace(arg)
	name = strings.TrimSpace(name)
	if arg == "" {
		return nil
	}
	if maxAccounts <= 0 {
		return PruneToMax(platformKey, 0)
	}
	if !strings.EqualFold(platformKey, "Steam") {
		return fmt.Errorf("unsupported platform %q: only Steam is supported", platformKey)
	}
	if _, ok := steamIDFromTrayArg(arg); !ok {
		return fmt.Errorf("unsupported tray arg %q: only Steam (+s:<steamId64>) is supported", arg)
	}
	platformKey = "Steam"

	trayUsersMu.Lock()
	defer trayUsersMu.Unlock()
	trayUsers, err := loadUsersUnlocked()
	if err != nil {
		return err
	}
	list := trayUsers[platformKey]
	filtered := list[:0]
	newID, _ := steamIDFromTrayArg(arg)
	for _, u := range list {
		// By account, not by exact arg: a legacy entry (+steam:<id>,
		// +s:<id>:<persona>) for the same account survived beside the
		// canonical one and showed the account twice.
		if id, ok := steamIDFromTrayArg(u.Arg); ok && id == newID {
			continue
		}
		if strings.TrimSpace(u.Arg) != arg {
			filtered = append(filtered, u)
		}
	}
	nu := TrayUser{Name: name, Arg: arg}
	list = append([]TrayUser{nu}, filtered...)
	for len(list) > maxAccounts {
		list = list[:len(list)-1]
	}
	trayUsers[platformKey] = list
	return saveUsersUnlocked(trayUsers)
}

// RemoveUser drops one account from the tray list, e.g. when it is forgotten:
// leaving it behind kept offering a switch to an account the switcher no
// longer knows, and clicking it recreated a loginusers row for it.
func RemoveUser(platformKey, arg string) error {
	if !strings.EqualFold(strings.TrimSpace(platformKey), "Steam") {
		return fmt.Errorf("unsupported platform %q: only Steam is supported", platformKey)
	}
	arg = strings.TrimSpace(arg)
	// Matched by account, not exact arg: legacy spellings (+steam:<id>,
	// +valve:<id>, +s:<id>:<persona>) survived a Forget that removed
	// only the canonical +s:<id>, and kept offering the forgotten
	// account in the tray.
	removeID, hasID := steamIDFromTrayArg(arg)
	trayUsersMu.Lock()
	defer trayUsersMu.Unlock()
	trayUsers, err := loadUsersUnlocked()
	if err != nil {
		return err
	}
	list := trayUsers["Steam"]
	kept := make([]TrayUser, 0, len(list))
	for _, u := range list {
		if hasID {
			if id, ok := steamIDFromTrayArg(u.Arg); ok && id == removeID {
				continue
			}
		}
		if strings.TrimSpace(u.Arg) != arg {
			kept = append(kept, u)
		}
	}
	if len(kept) == len(list) {
		return nil
	}
	trayUsers["Steam"] = kept
	return saveUsersUnlocked(trayUsers)
}
