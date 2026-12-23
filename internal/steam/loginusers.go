package steam

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"XinSteamSwitcher/internal/vdfsafe"

	"github.com/Jleagle/steam-go/steamvdf"
)

type LoginUser struct {
	SteamID64    string
	PersonaName  string
	AccountName  string
	Timestamp    string
	WantsOffline string
	// MostRecent is "1" when Steam marks this row as the active session (when present).
	MostRecent string
	// AutoLogin is the active-session marker in current Steam loginusers.vdf files.
	AutoLogin        string
	RememberPassword string
	SkipOfflineWarn  string // SkipOfflineModeWarning
	// Extra carries fields this build does not model (Steam adds them
	// over time), preserved verbatim so a rewrite does not strip them.
	Extra []steamvdf.KeyValue
}

var loginUserKnownFields = map[string]bool{
	"accountname": true, "personaname": true, "timestamp": true,
	"wantsofflinemode": true, "mostrecent": true, "autologin": true,
	"rememberpassword": true, "skipofflinemodewarning": true,
}

// markerChildStringCI reads a session marker, OR-ing duplicate keys: a
// row carrying AutoLogin "0" and later "1" (hand edit, Steam rewrite
// race) is marked, and first-wins read it as unmarked.
func markerChildStringCI(kv steamvdf.KeyValue, key string) string {
	value := ""
	for _, ch := range kv.Children {
		if strings.EqualFold(ch.Key, key) && strings.TrimSpace(ch.Value) != "" {
			if strings.TrimSpace(ch.Value) == "1" {
				return "1"
			}
			value = ch.Value
		}
	}
	return value
}

func childStringCI(kv steamvdf.KeyValue, key string) string {
	klow := strings.ToLower(key)
	for _, ch := range kv.Children {
		if strings.ToLower(ch.Key) == klow {
			if ch.Value != "" {
				return ch.Value
			}
			if len(ch.Children) > 0 {
				return ch.String()
			}
		}
	}
	return ""
}

// ParseLoginUsers tries the file, then a sibling with .vdf_last extension.
func ParseLoginUsers(path string) ([]LoginUser, error) {
	try := func(p string) ([]LoginUser, error) {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
		kv, err := readLoginUsersVDF(raw)
		if err != nil {
			return nil, err
		}
		usersKV, ok := kv.GetChild("users")
		if !ok {
			for _, ch := range kv.Children {
				if strings.EqualFold(ch.Key, "users") {
					usersKV = ch
					ok = true
					break
				}
			}
		}
		if !ok && len(kv.Children) > 0 && looksLikeSteamID64(kv.Children[0].Key) {
			usersKV = steamvdf.KeyValue{Children: kv.Children}
			ok = true
		}
		if !ok {
			return nil, nil
		}
		var out []LoginUser
		for _, u := range usersKV.Children {
			sid := strings.TrimSpace(u.Key)
			if sid == "" {
				continue
			}
			persona := childStringCI(u, "PersonaName")
			if persona == "" {
				persona = childStringCI(u, "personaname")
			}
			acc := childStringCI(u, "AccountName")
			if acc == "" {
				acc = childStringCI(u, "accountname")
			}
			ts := childStringCI(u, "Timestamp")
			off := childStringCI(u, "WantsOfflineMode")
			mr := markerChildStringCI(u, "MostRecent")
			auto := markerChildStringCI(u, "AutoLogin")
			rem := childStringCI(u, "RememberPassword")
			if rem == "" {
				rem = childStringCI(u, "rememberpassword")
			}
			skip := childStringCI(u, "SkipOfflineModeWarning")
			if skip == "" {
				skip = childStringCI(u, "skipofflinemodewarning")
			}
			var extra []steamvdf.KeyValue
			for _, ch := range u.Children {
				if !loginUserKnownFields[strings.ToLower(strings.TrimSpace(ch.Key))] {
					extra = append(extra, ch)
				}
			}
			out = append(out, LoginUser{
				SteamID64:        sid,
				PersonaName:      persona,
				AccountName:      acc,
				Timestamp:        ts,
				WantsOffline:     off,
				MostRecent:       mr,
				AutoLogin:        auto,
				RememberPassword: rem,
				SkipOfflineWarn:  skip,
				Extra:            extra,
			})
		}
		return dedupeLoginUsers(out), nil
	}

	out, err := try(path)
	if err == nil && len(out) > 0 {
		return out, nil
	}
	alt := strings.TrimSuffix(path, ".vdf") + ".vdf_last"
	if st, e := os.Stat(alt); e == nil && !st.IsDir() {
		out2, err2 := try(alt)
		if err2 == nil && len(out2) > 0 {
			return out2, nil
		}
		if err == nil {
			err = err2
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ActiveSessionSteamID64 prefers current Steam's AutoLogin marker, then legacy MostRecent.
func ActiveSessionSteamID64(users []LoginUser) string {
	var autoLoginID string
	nAutoLogin := 0
	hasAutoLogin := false
	for _, u := range users {
		autoLogin := strings.TrimSpace(u.AutoLogin)
		if autoLogin != "" {
			hasAutoLogin = true
		}
		if autoLogin == "1" {
			nAutoLogin++
			autoLoginID = u.SteamID64
		}
	}
	if hasAutoLogin {
		if nAutoLogin == 1 && autoLoginID != "" {
			return autoLoginID
		}
		return ""
	}

	var mostRecentID string
	nMost := 0
	for _, u := range users {
		if strings.TrimSpace(u.MostRecent) == "1" {
			nMost++
			mostRecentID = u.SteamID64
		}
	}
	if nMost == 1 && mostRecentID != "" {
		return mostRecentID
	}
	return ""
}

func looksLikeSteamID64(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 15 || len(s) > 20 {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

func LoginUsersFileExists(steamRoot string) bool {
	p := filepath.Join(steamRoot, "config", "loginusers.vdf")
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// dedupeLoginUsers collapses duplicate SteamID64 rows into one. Steam
// or a hand edit can leave the same account twice; keeping both made
// the active-session markers ambiguous and every rewrite carried the
// duplication forward. The row carrying a session marker wins, empty
// fields fill from the other, and unknown fields union. Nameless rows
// are dropped only after merging, so a nameless duplicate's markers
// are not lost.
func dedupeLoginUsers(users []LoginUser) []LoginUser {
	var out []LoginUser
	index := map[string]int{}
	for _, u := range users {
		id := strings.TrimSpace(u.SteamID64)
		if id == "" {
			continue
		}
		u.SteamID64 = id
		if at, ok := index[id]; ok {
			out[at] = mergeLoginUsers(out[at], u)
			continue
		}
		index[id] = len(out)
		out = append(out, u)
	}
	kept := out[:0]
	for _, u := range out {
		if u.PersonaName == "" && u.AccountName == "" {
			continue
		}
		kept = append(kept, u)
	}
	return kept
}

func mergeLoginUsers(a, b LoginUser) LoginUser {
	// The marked row is the live one; it wins field by field.
	if loginUserMarked(b) && !loginUserMarked(a) {
		a, b = b, a
	}
	fill := func(dst *string, src string) {
		if strings.TrimSpace(*dst) == "" {
			*dst = src
		}
	}
	fill(&a.PersonaName, b.PersonaName)
	fill(&a.AccountName, b.AccountName)
	fill(&a.Timestamp, b.Timestamp)
	fill(&a.WantsOffline, b.WantsOffline)
	// Markers OR across duplicates: fill-if-empty kept a "0" from one
	// row over the "1" in the other, and the merged row then read as
	// nobody's session (AutoLogin present but unmarked also suppresses
	// the MostRecent fallback in ActiveSessionSteamID64).
	a.MostRecent = orMarker(a.MostRecent, b.MostRecent)
	a.AutoLogin = orMarker(a.AutoLogin, b.AutoLogin)
	fill(&a.RememberPassword, b.RememberPassword)
	fill(&a.SkipOfflineWarn, b.SkipOfflineWarn)
	seen := map[string]bool{}
	for _, extra := range a.Extra {
		seen[strings.ToLower(strings.TrimSpace(extra.Key))] = true
	}
	for _, extra := range b.Extra {
		if !seen[strings.ToLower(strings.TrimSpace(extra.Key))] {
			a.Extra = append(a.Extra, extra)
		}
	}
	return a
}

func orMarker(a, b string) string {
	if strings.TrimSpace(a) == "1" || strings.TrimSpace(b) == "1" {
		return "1"
	}
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func loginUserMarked(u LoginUser) bool {
	return strings.TrimSpace(u.AutoLogin) == "1" || strings.TrimSpace(u.MostRecent) == "1"
}

// readLoginUsersVDF parses loginusers.vdf preserving duplicate keys.
// The upstream text parser collapses duplicates last-wins, so a file
// with the same SteamID64 twice lost the first row's fields (persona,
// unknown fields) before dedupeLoginUsers could merge them.
func readLoginUsersVDF(raw []byte) (steamvdf.KeyValue, error) {
	if steamvdf.IsBinary(raw) {
		return vdfsafe.ReadBytes(raw)
	}
	tokens, err := tokenizeTextVDF(string(raw))
	if err != nil {
		return steamvdf.KeyValue{}, err
	}
	pos := 0
	children, err := parseTextVDFBlock(tokens, &pos, 0)
	if err != nil {
		return steamvdf.KeyValue{}, err
	}
	if pos != len(tokens) {
		return steamvdf.KeyValue{}, errMalformedLoginUsers
	}
	return steamvdf.KeyValue{Children: children}, nil
}

var errMalformedLoginUsers = errorString("malformed loginusers.vdf")

type errorString string

func (e errorString) Error() string { return string(e) }

type vdfToken struct {
	text  string
	brace byte // '{' or '}', 0 for a string token
}

func tokenizeTextVDF(input string) ([]vdfToken, error) {
	var tokens []vdfToken
	for i := 0; i < len(input); {
		c := input[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '/' && i+1 < len(input) && input[i+1] == '/':
			for i < len(input) && input[i] != '\n' {
				i++
			}
		case c == '{' || c == '}':
			tokens = append(tokens, vdfToken{brace: c})
			i++
		case c == '"':
			var b strings.Builder
			i++
			closed := false
			for i < len(input) {
				if input[i] == '\\' && i+1 < len(input) {
					b.WriteString(input[i : i+2])
					i += 2
					continue
				}
				if input[i] == '"' {
					closed = true
					i++
					break
				}
				b.WriteByte(input[i])
				i++
			}
			if !closed {
				return nil, errMalformedLoginUsers
			}
			tokens = append(tokens, vdfToken{text: vdfsafe.Unescape(b.String())})
		default:
			start := i
			for i < len(input) && !strings.ContainsRune(" \t\r\n{}", rune(input[i])) {
				i++
			}
			if start == i {
				return nil, errMalformedLoginUsers
			}
			tokens = append(tokens, vdfToken{text: input[start:i]})
		}
		if len(tokens) > 1_000_000 {
			return nil, errMalformedLoginUsers
		}
	}
	return tokens, nil
}

func parseTextVDFBlock(tokens []vdfToken, pos *int, depth int) ([]steamvdf.KeyValue, error) {
	if depth > 32 {
		return nil, errMalformedLoginUsers
	}
	var children []steamvdf.KeyValue
	for *pos < len(tokens) {
		token := tokens[*pos]
		if token.brace == '}' {
			if depth == 0 {
				return nil, errMalformedLoginUsers
			}
			*pos++
			return children, nil
		}
		if token.brace != 0 {
			return nil, errMalformedLoginUsers
		}
		key := token.text
		*pos++
		if *pos >= len(tokens) {
			return nil, errMalformedLoginUsers
		}
		next := tokens[*pos]
		if next.brace == '{' {
			*pos++
			inner, err := parseTextVDFBlock(tokens, pos, depth+1)
			if err != nil {
				return nil, err
			}
			children = append(children, steamvdf.KeyValue{Key: key, Children: inner})
		} else if next.brace == 0 {
			children = append(children, steamvdf.KeyValue{Key: key, Value: next.text})
			*pos++
		} else {
			return nil, errMalformedLoginUsers
		}
		// A conditional tag ([$WIN32]) may follow a pair; it is not data.
		if *pos < len(tokens) && tokens[*pos].brace == 0 &&
			strings.HasPrefix(tokens[*pos].text, "[") {
			*pos++
		}
	}
	if depth != 0 {
		return nil, errMalformedLoginUsers
	}
	return children, nil
}
