package accounttags

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"

	"XinSteamSwitcher/internal/stats"
)

const maxTagNameLen = 64

// AccountTagDTO is a resolved tag on an account row (matches TagDefinitionDTO shape).
type AccountTagDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	// Managed marks an app-managed (CS2 sweep) tag by identity, not by
	// name: a user tag that happens to share the name stays editable.
	Managed bool `json:"managed,omitempty"`
}

// TagDefinitionDTO is one row in the global tag list for a platform.
type TagDefinitionDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	Managed   bool   `json:"managed,omitempty"`
}

type tagFileEntry struct {
	Name      string `json:"name"`
	Color     string `json:"color"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	// Managed distinguishes an app-created definition from a user tag with
	// the same name. Without it the CS2 sweep adopted (and removed) a user
	// tag named e.g. "CS2 Cooldown" as its own.
	Managed bool `json:"managed,omitempty"`
}

func normalizeTagMaps(f *idsFile) {
	if f.Tags == nil {
		f.Tags = map[string]tagFileEntry{}
	}
	if f.AccountTags == nil {
		f.AccountTags = map[string][]string{}
	}
	if f.AccountTagExpiries == nil {
		f.AccountTagExpiries = map[string]map[string]string{}
	}
}

func pruneUnusedTagDefinitions(f *idsFile) {
	normalizeTagMaps(f)
	used := make(map[string]struct{})
	for uid, ids := range f.AccountTags {
		clean := ids[:0]
		seen := make(map[string]struct{}, len(ids))
		expiryMap := f.AccountTagExpiries[uid]
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			if _, ok := f.Tags[id]; !ok {
				continue
			}
			seen[id] = struct{}{}
			if _, seen := used[id]; !seen {
				used[id] = struct{}{}
			}
			clean = append(clean, id)
		}
		if len(clean) == 0 {
			delete(f.AccountTags, uid)
			delete(f.AccountTagExpiries, uid)
		} else {
			f.AccountTags[uid] = clean
			if len(expiryMap) > 0 {
				for id := range expiryMap {
					if !containsTagID(clean, id) {
						delete(expiryMap, id)
					}
				}
			}
			if len(expiryMap) == 0 {
				delete(f.AccountTagExpiries, uid)
			} else {
				f.AccountTagExpiries[uid] = expiryMap
			}
		}
	}
	for uid := range f.AccountTagExpiries {
		if len(f.AccountTags[uid]) == 0 {
			delete(f.AccountTagExpiries, uid)
		}
	}
	for id := range f.Tags {
		if _, ok := used[id]; !ok {
			delete(f.Tags, id)
		}
	}
}

func newTagID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func randomSaturatedColorHex() (string, error) {
	var rb [3]byte
	if _, err := rand.Read(rb[:]); err != nil {
		return "", err
	}
	h := float64(uint16(rb[0])|uint16(rb[1])<<8) / 65535.0 * 360.0
	s := 0.75 + (float64(rb[2])/255.0)*0.25 // 0.75–1.0
	l := 0.42 + (float64(rb[2])/255.0)*0.10 // 0.42–0.52
	r, g, b := hslToRGB(h, s, l)
	return fmt.Sprintf("#%02x%02x%02x", r, g, b), nil
}

func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s = clamp01(s)
	l = clamp01(l)
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var rp, gp, bp float64
	switch {
	case h < 60:
		rp, gp, bp = c, x, 0
	case h < 120:
		rp, gp, bp = x, c, 0
	case h < 180:
		rp, gp, bp = 0, c, x
	case h < 240:
		rp, gp, bp = 0, x, c
	case h < 300:
		rp, gp, bp = x, 0, c
	default:
		rp, gp, bp = c, 0, x
	}
	return uint8(math.Round((rp + m) * 255)), uint8(math.Round((gp + m) * 255)), uint8(math.Round((bp + m) * 255))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func resolveTagsForAccount(f idsFile, uniqueID string) []AccountTagDTO {
	normalizeTagMaps(&f)
	uniqueID = strings.TrimSpace(uniqueID)
	ids := f.AccountTags[uniqueID]
	if len(ids) == 0 {
		return nil
	}
	out := make([]AccountTagDTO, 0, len(ids))
	for _, tid := range ids {
		tid = strings.TrimSpace(tid)
		if tid == "" {
			continue
		}
		def, ok := f.Tags[tid]
		if !ok {
			continue
		}
		out = append(out, AccountTagDTO{
			ID:        tid,
			Name:      strings.TrimSpace(def.Name),
			Color:     strings.TrimSpace(def.Color),
			ExpiresAt: effectiveAccountTagExpiry(f, uniqueID, tid),
			Managed:   isSweepManagedDef(def),
		})
	}
	return out
}

func listTagDefinitionsSorted(f idsFile) []TagDefinitionDTO {
	normalizeTagMaps(&f)
	type pair struct {
		id string
		t  tagFileEntry
	}
	var pairs []pair
	for id, t := range f.Tags {
		pairs = append(pairs, pair{id: id, t: t})
	}
	sort.Slice(pairs, func(i, j int) bool {
		ni := strings.ToLower(strings.TrimSpace(pairs[i].t.Name))
		nj := strings.ToLower(strings.TrimSpace(pairs[j].t.Name))
		if ni != nj {
			return ni < nj
		}
		return pairs[i].id < pairs[j].id
	})
	out := make([]TagDefinitionDTO, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, TagDefinitionDTO{
			ID:        p.id,
			Name:      strings.TrimSpace(p.t.Name),
			Color:     strings.TrimSpace(p.t.Color),
			ExpiresAt: strings.TrimSpace(p.t.ExpiresAt),
			Managed:   isSweepManagedDef(p.t),
		})
	}
	return out
}

// ForgetAccountTagAssignments removes accountTags[uniqueID] from ids.json.
func ForgetAccountTagAssignments(platformKey, uniqueID string) error {
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	if platformKey == "" || uniqueID == "" {
		return nil
	}
	var tagCount, tagged int
	if err := withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		delete(f.AccountTags, uniqueID)
		delete(f.AccountTagExpiries, uniqueID)
		pruneUnusedTagDefinitions(f)
		tagCount, tagged = len(f.Tags), countTaggedAccounts(*f)
		return true, nil
	}); err != nil {
		return err
	}
	_ = stats.SyncPlatformTagCounts(platformKey, tagCount, tagged)
	return nil
}

// ManagedTagCS2Cooldown is applied and removed by the CS2 cooldown sweep, never
// by the user. It exists so the tag filter can answer "which accounts can I
// actually queue on right now" across the whole list.
const ManagedTagCS2Cooldown = "CS2 Cooldown"

// ManagedTagCS2Prime and ManagedTagCS2NonPrime mark CS2 Prime ownership. They
// are tags rather than a tile badge so the list can be filtered by them, the
// same reason the cooldown is a tag. Exactly one of the pair is ever assigned;
// an account whose Prime state is not known carries neither.
const (
	ManagedTagCS2Prime    = "CS2 Prime"
	ManagedTagCS2NonPrime = "CS2 Non-Prime"
)

// managedTagColors are fixed rather than random. RemoveTagFromAccount prunes a
// definition the moment its last account loses it, so a managed tag is created
// and destroyed repeatedly - a colour that changed each time would look broken.
var managedTagColors = map[string]string{
	ManagedTagCS2Cooldown: "#c94f4f",
	ManagedTagCS2Prime:    "#c8a11e",
	ManagedTagCS2NonPrime: "#6b7280",
}

const managedTagFallbackColor = "#c94f4f"

// SpecialTagCS2DropClaimed is applied by the user through ApplySpecialTag.
// Its name is reserved for new user tags so the special definition and a
// user tag cannot collide, but it stays user-removable.
const SpecialTagCS2DropClaimed = "CS2 Drop Claimed"

// isSweepManagedDef reports whether a definition is one of the CS2 sweep's
// own. Identity is the Managed flag; a pre-flag definition is recognised
// by the sweep's fixed colour for its name, which a user tag sharing the
// name would not normally carry.
// canonicalManagedTagName maps any casing of a managed tag's name to
// the canonical one. Exact-case map lookups let a legacy "cs2 prime"
// definition slip past recognition and a second, canonical definition
// be created beside it, leaving the account with both.
func canonicalManagedTagName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	for managed := range managedTagColors {
		if strings.EqualFold(name, managed) {
			return managed, true
		}
	}
	return name, false
}

func isSweepManagedDef(def tagFileEntry) bool {
	canonical, ok := canonicalManagedTagName(def.Name)
	if !ok {
		return false
	}
	return def.Managed || strings.EqualFold(strings.TrimSpace(def.Color), managedTagColors[canonical])
}

// reservedTagName reports a name new user tags may not take.
func reservedTagName(name string) bool {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, SpecialTagCS2DropClaimed) {
		return true
	}
	for managed := range managedTagColors {
		if strings.EqualFold(name, managed) {
			return true
		}
	}
	return false
}

// findManagedTagID finds the app-managed definition for name, never a user
// tag that merely shares it.
func findManagedTagID(f *idsFile, name string) string {
	ids := findManagedTagIDs(f, name)
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// findManagedTagIDs finds every app-managed definition for name. A file
// can hold duplicates - a legacy definition beside the canonical one,
// both recognised as the sweep's - and acting on only one (whichever the
// map yielded) left the other assigned, displayed twice, and impossible
// to clear. Sorted so the keeper is stable across calls.
func findManagedTagIDs(f *idsFile, name string) []string {
	var ids []string
	for id, def := range f.Tags {
		// Managed flag is identity (it also covers the special
		// drop-claimed tag, which is not a sweep tag); the colour
		// recognises pre-flag sweep definitions.
		if strings.EqualFold(strings.TrimSpace(def.Name), name) && (def.Managed || isSweepManagedDef(def)) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func managedTagColorFor(name string) string {
	if canonical, ok := canonicalManagedTagName(name); ok {
		return managedTagColors[canonical]
	}
	return managedTagFallbackColor
}

// ClearManagedTag removes an app-managed tag from every account on a platform.
//
// The switch that turns such a tag off has to undo it everywhere, not just stop
// applying it: the tag is not removable by hand, so anything left behind would
// be stuck on the account until the feature was turned back on.
func ClearManagedTag(platformKey, name string) error {
	platformKey = strings.TrimSpace(platformKey)
	name, _ = canonicalManagedTagName(name)
	if platformKey == "" || name == "" {
		return nil
	}
	return withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		tagIDs := findManagedTagIDs(f, name)
		if len(tagIDs) == 0 {
			return false, nil
		}
		changed := false
		for uid, ids := range f.AccountTags {
			remaining := make([]string, 0, len(ids))
			for _, id := range ids {
				if !containsTagID(tagIDs, id) {
					remaining = append(remaining, id)
				}
			}
			if len(remaining) == len(ids) {
				continue
			}
			changed = true
			if len(remaining) == 0 {
				delete(f.AccountTags, uid)
			} else {
				f.AccountTags[uid] = remaining
			}
			for _, tagID := range tagIDs {
				clearAccountTagExpiry(f, uid, tagID)
			}
		}
		// Prune even when no assignment changed: a definition left with
		// no assignments is an orphan that kept the managed tag listed
		// (and counted) after its feature was switched off.
		before := len(f.Tags)
		pruneUnusedTagDefinitions(f)
		return changed || len(f.Tags) != before, nil
	})
}

// SetManagedTag applies or removes an app-managed tag on one account.
//
// Package-level because the callers are background sweeps that hold no
// *BasicService; ForgetAccountTagAssignments above is the same shape. uniqueID
// is whatever the platform's account list keys by - for Steam, the SteamID64.
//
// expiresAt is an RFC3339 instant written to AccountTagExpiries, i.e. scoped to
// THIS account. It must never be written to the definition: a definition-level
// expiry is shared, and pruneExpiredTagsInFile strips such a tag from every
// account at once. Empty means the tag stays until removed.
// ManagedTagEnabled, when set, reports whether a managed tag's feature is
// currently switched on. The steam package registers it (this package cannot
// import steam settings without a cycle). It exists because the CS2 sweep
// runs when any of cooldown/rank/Prime is on and re-applied the cooldown tag
// even with cooldown collection off, resurrecting a tag the settings save
// had just cleared.
var ManagedTagEnabled func(name string) bool

func SetManagedTag(platformKey, uniqueID, name string, on bool, expiresAt string) error {
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	name, _ = canonicalManagedTagName(name)
	if platformKey == "" || uniqueID == "" || name == "" {
		return nil
	}
	normalizedExpiry, err := normalizeExpiryString(expiresAt)
	if err != nil {
		return err
	}
	var tagCount, tagged int
	if err := withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		// Checked inside the file lock, against the settings as they are
		// now: checked before it, a settings save could disable the
		// feature and clear the tag, and this call then re-applied it.
		if on && ManagedTagEnabled != nil && !ManagedTagEnabled(name) {
			return false, nil
		}
		changed, err := setManagedTagInFile(f, uniqueID, name, on, normalizedExpiry)
		if changed {
			tagCount, tagged = len(f.Tags), countTaggedAccounts(*f)
		}
		return changed, err
	}); err != nil {
		return err
	}
	if tagCount > 0 || tagged > 0 {
		_ = stats.SyncPlatformTagCounts(platformKey, tagCount, tagged)
	}
	return nil
}

// SetExclusiveManagedTags applies active ("" for none) and removes every
// other name in names, in one file transaction. The Prime pair was two
// separate SetManagedTag calls in map order, so an account could carry
// both Prime and Non-Prime - or a settings clear could land between
// them and leave the wrong one standing.
func SetExclusiveManagedTags(platformKey, uniqueID string, names []string, active string) error {
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	active, _ = canonicalManagedTagName(active)
	if platformKey == "" || uniqueID == "" || len(names) == 0 {
		return nil
	}
	var tagCount, tagged int
	if err := withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		changed := false
		for _, name := range names {
			name, _ = canonicalManagedTagName(name)
			on := name == active && active != ""
			if on && ManagedTagEnabled != nil && !ManagedTagEnabled(name) {
				on = false
			}
			c, err := setManagedTagInFile(f, uniqueID, name, on, "")
			if err != nil {
				return changed, err
			}
			changed = changed || c
		}
		if changed {
			tagCount, tagged = len(f.Tags), countTaggedAccounts(*f)
		}
		return changed, nil
	}); err != nil {
		return err
	}
	if tagCount > 0 || tagged > 0 {
		_ = stats.SyncPlatformTagCounts(platformKey, tagCount, tagged)
	}
	return nil
}

func setManagedTagInFile(f *idsFile, uniqueID, name string, on bool, normalizedExpiry string) (bool, error) {
	tagIDs := findManagedTagIDs(f, name)
	tagID := ""
	if len(tagIDs) > 0 {
		tagID = tagIDs[0]
	}
	for _, id := range tagIDs {
		if f.Tags[id].Managed {
			continue
		}
		def := f.Tags[id]
		def.Managed = true
		// Adopt under the canonical name too, so the list shows one
		// spelling however the legacy definition was cased.
		if canonical, ok := canonicalManagedTagName(def.Name); ok {
			def.Name = canonical
		}
		f.Tags[id] = def
	}

	if !on {
		if len(tagIDs) == 0 {
			return false, nil
		}
		remaining := make([]string, 0, len(f.AccountTags[uniqueID]))
		for _, id := range f.AccountTags[uniqueID] {
			if !containsTagID(tagIDs, id) {
				remaining = append(remaining, id)
			}
		}
		if len(remaining) == len(f.AccountTags[uniqueID]) {
			before := len(f.Tags)
			pruneUnusedTagDefinitions(f)
			return len(f.Tags) != before, nil
		}
		if len(remaining) == 0 {
			delete(f.AccountTags, uniqueID)
		} else {
			f.AccountTags[uniqueID] = remaining
		}
		for _, id := range tagIDs {
			clearAccountTagExpiry(f, uniqueID, id)
		}
		pruneUnusedTagDefinitions(f)
		return true, nil
	}

	if tagID == "" {
		var err error
		tagID, err = newTagID()
		if err != nil {
			return false, err
		}
		f.Tags[tagID] = tagFileEntry{Name: name, Color: managedTagColorFor(name), Managed: true}
	}
	// One keeper assignment: duplicate definitions of the same managed
	// tag come off this account, so it never displays twice.
	kept := make([]string, 0, len(f.AccountTags[uniqueID])+1)
	for _, id := range f.AccountTags[uniqueID] {
		if containsTagID(tagIDs, id) && !strings.EqualFold(strings.TrimSpace(id), tagID) {
			clearAccountTagExpiry(f, uniqueID, id)
			continue
		}
		kept = append(kept, id)
	}
	f.AccountTags[uniqueID] = kept
	if !containsTagID(f.AccountTags[uniqueID], tagID) {
		f.AccountTags[uniqueID] = append(f.AccountTags[uniqueID], tagID)
	}
	clearAccountTagExpiry(f, uniqueID, tagID)
	if normalizedExpiry != "" {
		if f.AccountTagExpiries[uniqueID] == nil {
			f.AccountTagExpiries[uniqueID] = map[string]string{}
		}
		f.AccountTagExpiries[uniqueID][tagID] = normalizedExpiry
	}
	pruneUnusedTagDefinitions(f)
	return true, nil
}

func tagNameOK(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("empty tag name")
	}
	if len(name) > maxTagNameLen {
		name = name[:maxTagNameLen]
	}
	return name, nil
}

func containsTagID(slice []string, id string) bool {
	for _, x := range slice {
		if strings.EqualFold(strings.TrimSpace(x), id) {
			return true
		}
	}
	return false
}

func countTaggedAccounts(f idsFile) int {
	normalizeTagMaps(&f)
	return len(f.AccountTags)
}

func normalizeExpiryString(expiresAt string) (string, error) {
	expiresAt = strings.TrimSpace(expiresAt)
	if expiresAt == "" {
		return "", nil
	}
	ts, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return "", err
	}
	return ts.UTC().Format(time.RFC3339), nil
}

func isExpiredAt(expiresAt string, now time.Time) (bool, bool) {
	expiresAt = strings.TrimSpace(expiresAt)
	if expiresAt == "" {
		return false, false
	}
	ts, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return false, true
	}
	return !ts.UTC().After(now.UTC()), false
}

func earlierExpiry(a, b string) string {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	at, aerr := time.Parse(time.RFC3339, a)
	bt, berr := time.Parse(time.RFC3339, b)
	if aerr != nil {
		return b
	}
	if berr != nil {
		return a
	}
	if bt.Before(at) {
		return bt.UTC().Format(time.RFC3339)
	}
	return at.UTC().Format(time.RFC3339)
}

func effectiveAccountTagExpiry(f idsFile, uniqueID, tagID string) string {
	defExpiry := ""
	if def, ok := f.Tags[tagID]; ok {
		defExpiry = strings.TrimSpace(def.ExpiresAt)
	}
	accountExpiry := ""
	if f.AccountTagExpiries != nil {
		accountExpiry = strings.TrimSpace(f.AccountTagExpiries[uniqueID][tagID])
	}
	return earlierExpiry(defExpiry, accountExpiry)
}

func clearAccountTagExpiry(f *idsFile, uniqueID, tagID string) {
	if f.AccountTagExpiries == nil {
		return
	}
	expiryMap := f.AccountTagExpiries[uniqueID]
	if len(expiryMap) == 0 {
		delete(f.AccountTagExpiries, uniqueID)
		return
	}
	delete(expiryMap, tagID)
	if len(expiryMap) == 0 {
		delete(f.AccountTagExpiries, uniqueID)
		return
	}
	f.AccountTagExpiries[uniqueID] = expiryMap
}

func pruneExpiredTagsInFile(f *idsFile, now time.Time) bool {
	normalizeTagMaps(f)
	changed := false
	expiredEverywhere := make(map[string]struct{})
	for id, def := range f.Tags {
		def.Name = strings.TrimSpace(def.Name)
		def.Color = strings.TrimSpace(def.Color)
		if expired, invalid := isExpiredAt(def.ExpiresAt, now); invalid {
			def.ExpiresAt = ""
			f.Tags[id] = def
			changed = true
			continue
		} else if expired {
			expiredEverywhere[id] = struct{}{}
		}
		f.Tags[id] = def
	}
	for uid, ids := range f.AccountTags {
		expiryMap := f.AccountTagExpiries[uid]
		next := ids[:0]
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" {
				changed = true
				continue
			}
			if _, ok := f.Tags[id]; !ok {
				changed = true
				continue
			}
			if _, ok := expiredEverywhere[id]; ok {
				changed = true
				clearAccountTagExpiry(f, uid, id)
				continue
			}
			expiresAt := ""
			if expiryMap != nil {
				expiresAt = expiryMap[id]
			}
			if expired, invalid := isExpiredAt(expiresAt, now); invalid {
				clearAccountTagExpiry(f, uid, id)
				changed = true
			} else if expired {
				clearAccountTagExpiry(f, uid, id)
				changed = true
				continue
			}
			next = append(next, id)
		}
		if len(next) != len(ids) {
			changed = true
		}
		if len(next) == 0 {
			delete(f.AccountTags, uid)
			delete(f.AccountTagExpiries, uid)
			continue
		}
		f.AccountTags[uid] = next
	}
	beforeTags := len(f.Tags)
	beforeAccounts := len(f.AccountTags)
	beforeExpiries := len(f.AccountTagExpiries)
	pruneUnusedTagDefinitions(f)
	if len(f.Tags) != beforeTags || len(f.AccountTags) != beforeAccounts || len(f.AccountTagExpiries) != beforeExpiries {
		changed = true
	}
	return changed
}

func setTagExpiryOnFile(f *idsFile, uniqueID, tagID, scope, expiresAt string) error {
	normalizeTagMaps(f)
	tagID = strings.TrimSpace(tagID)
	uniqueID = strings.TrimSpace(uniqueID)
	scope = strings.TrimSpace(scope)
	normalized, err := normalizeExpiryString(expiresAt)
	if err != nil {
		return err
	}
	if _, ok := f.Tags[tagID]; !ok {
		return fmt.Errorf("unknown tag id")
	}
	switch scope {
	case "account":
		if uniqueID == "" {
			return fmt.Errorf("invalid tag parameters")
		}
		if !containsTagID(f.AccountTags[uniqueID], tagID) {
			return fmt.Errorf("tag not assigned to account")
		}
		if normalized == "" {
			clearAccountTagExpiry(f, uniqueID, tagID)
			return nil
		}
		expiryMap := f.AccountTagExpiries[uniqueID]
		if expiryMap == nil {
			expiryMap = map[string]string{}
		}
		expiryMap[tagID] = normalized
		f.AccountTagExpiries[uniqueID] = expiryMap
		return nil
	case "all":
		def := f.Tags[tagID]
		def.ExpiresAt = normalized
		f.Tags[tagID] = def
		return nil
	default:
		return fmt.Errorf("invalid tag expiry scope")
	}
}

func nextCS2DropReset(now time.Time) time.Time {
	now = now.UTC()
	reset := time.Date(now.Year(), now.Month(), now.Day(), 1, 0, 0, 0, time.UTC)
	daysUntil := (int(time.Wednesday) - int(reset.Weekday()) + 7) % 7
	reset = reset.AddDate(0, 0, daysUntil)
	if !reset.After(now) {
		reset = reset.AddDate(0, 0, 7)
	}
	return reset
}

// BuildAccountTagMap returns resolved tag DTOs per unique account id (platform cache key).
func BuildAccountTagMap(platformKey string) (map[string][]AccountTagDTO, error) {
	// The expiry prune is a read-modify-write like any other: running it
	// outside idsFileMu let a stale snapshot overwrite a tag edit (or a
	// CS2 sweep update) that landed between the read and the write.
	idsFileMu.Lock()
	defer idsFileMu.Unlock()
	f, err := readIdsFile(platformKey)
	if err != nil {
		return nil, err
	}
	normalizeTagMaps(&f)
	if pruneExpiredTagsInFile(&f, time.Now().UTC()) {
		if err := writeIdsFile(platformKey, f); err != nil {
			// Housekeeping only: the pruned copy is already correct, and
			// a transient write failure must not empty the account list.
			slog.Warn("tag expiry prune could not be persisted; continuing with pruned data",
				"platform", platformKey, "err", err)
		} else {
			_ = stats.SyncPlatformTagCounts(platformKey, len(f.Tags), countTaggedAccounts(f))
		}
	}
	m := make(map[string][]AccountTagDTO)
	for uid := range f.AccountTags {
		t := resolveTagsForAccount(f, uid)
		if len(t) > 0 {
			m[uid] = t
		}
	}
	return m, nil
}
