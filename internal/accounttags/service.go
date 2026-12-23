package accounttags

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"XinSteamSwitcher/internal/paths"
	"XinSteamSwitcher/internal/platform"
	"XinSteamSwitcher/internal/security"
	"XinSteamSwitcher/internal/stats"
)

// Service exposes Steam account tags, notes, renaming and ordering to the UI.
// It is the Steam-only successor of the tag/note slice of the old generic
// BasicService; on-disk formats (ids.json, platform settings) are unchanged.
//
// Every ids.json read-modify-write goes through withIdsFile (idsFileMu), not
// just b.mu: the CS2 sweep and the expiry prune write the same file from
// background goroutines, and a UI edit read before a sweep write used to
// overwrite it (and vice versa).
type Service struct {
	mu sync.Mutex
}

func NewService() *Service { return &Service{} }

func (b *Service) SaveAccountOrder(platformKey string, order []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	return writeOrder(strings.TrimSpace(platformKey), order)
}

func (b *Service) SetAccountNote(platformKey, uniqueID, note string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	uniqueID = strings.TrimSpace(uniqueID)
	if uniqueID == "" {
		return nil
	}
	return platform.UpdatePlatformSettings(strings.TrimSpace(platformKey), func(ps *platform.PlatformSettings) error {
		if ps.AccountNotes == nil {
			ps.AccountNotes = map[string]string{}
		}
		ps.AccountNotes[uniqueID] = note
		return nil
	})
}

func (b *Service) RenameAccount(platformKey, uniqueID, newName string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	newName = paths.WindowsFileName(strings.TrimSpace(newName), 200)
	if platformKey == "" || uniqueID == "" || newName == "" {
		return fmt.Errorf("invalid rename parameters")
	}
	oldName := ""
	found := false
	if err := withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		oldName, found = f.IDs[uniqueID]
		if !found || oldName == newName {
			return false, nil
		}
		f.IDs[uniqueID] = newName
		return true, nil
	}); err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("unknown account")
	}
	if oldName == newName {
		return nil
	}
	if !security.SavedAccountDataEncrypted() && strings.TrimSpace(oldName) != "" {
		oldDir, err := accountCacheDir(platformKey, oldName)
		if err == nil {
			newDir, err2 := accountCacheDir(platformKey, newName)
			if err2 == nil && oldDir != newDir {
				_ = os.Rename(oldDir, newDir)
			}
		}
	}
	return nil
}

func (b *Service) GetAccountNote(platformKey, uniqueID string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return "", err
	}
	ps, err := platform.LoadPlatformSettings(strings.TrimSpace(platformKey))
	if err != nil {
		return "", err
	}
	if ps.AccountNotes == nil {
		return "", nil
	}
	return ps.AccountNotes[strings.TrimSpace(uniqueID)], nil
}

func (b *Service) ListTagDefinitions(platformKey string) ([]TagDefinitionDTO, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return nil, err
	}
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return nil, nil
	}
	f, err := readIdsFile(platformKey)
	if err != nil {
		return nil, err
	}
	return listTagDefinitionsSorted(f), nil
}

func syncTagCounts(platformKey string, f *idsFile) {
	_ = stats.SyncPlatformTagCounts(platformKey, len(f.Tags), countTaggedAccounts(*f))
}

func (b *Service) AddTagToAccount(platformKey, uniqueID, tagID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	tagID = strings.TrimSpace(tagID)
	if platformKey == "" || uniqueID == "" || tagID == "" {
		return fmt.Errorf("invalid tag parameters")
	}
	return withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		def, ok := f.Tags[tagID]
		if !ok {
			return false, fmt.Errorf("unknown tag id")
		}
		if isSweepManagedDef(def) {
			return false, fmt.Errorf("tag %q is managed by the app", def.Name)
		}
		if !containsTagID(f.AccountTags[uniqueID], tagID) {
			f.AccountTags[uniqueID] = append(f.AccountTags[uniqueID], tagID)
		}
		clearAccountTagExpiry(f, uniqueID, tagID)
		syncTagCounts(platformKey, f)
		return true, nil
	})
}

func (b *Service) AddTagToAccounts(platformKey string, uniqueIDs []string, name string) (TagDefinitionDTO, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var zero TagDefinitionDTO
	if err := security.RequireUnlocked(); err != nil {
		return zero, err
	}
	platformKey = strings.TrimSpace(platformKey)
	name, err := tagNameOK(name)
	if err != nil {
		return zero, err
	}
	if platformKey == "" {
		return zero, fmt.Errorf("invalid tag parameters")
	}
	var out TagDefinitionDTO
	err = withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		tagID := ""
		var tag tagFileEntry
		for id, def := range f.Tags {
			// A user tag sharing a managed name is still the user's;
			// the managed definition itself is never adopted here.
			if strings.EqualFold(strings.TrimSpace(def.Name), name) && !isSweepManagedDef(def) && !def.Managed {
				tagID = id
				tag = def
				break
			}
		}
		created := false
		if tagID == "" {
			if reservedTagName(name) {
				return false, fmt.Errorf("tag name %q is reserved for app-managed tags", name)
			}
			tagID, err = newTagID()
			if err != nil {
				return false, err
			}
			color, err := randomSaturatedColorHex()
			if err != nil {
				return false, err
			}
			tag = tagFileEntry{Name: name, Color: color}
			f.Tags[tagID] = tag
			created = true
		}
		addedToAny := false
		seen := map[string]struct{}{}
		for _, uid := range uniqueIDs {
			uid = strings.TrimSpace(uid)
			if uid == "" {
				continue
			}
			if _, ok := seen[uid]; ok {
				continue
			}
			seen[uid] = struct{}{}
			if _, ok := f.IDs[uid]; !ok {
				continue
			}
			if !containsTagID(f.AccountTags[uid], tagID) {
				f.AccountTags[uid] = append(f.AccountTags[uid], tagID)
			}
			clearAccountTagExpiry(f, uid, tagID)
			addedToAny = true
		}
		if !addedToAny {
			if created && len(uniqueIDs) == 0 {
				delete(f.Tags, tagID)
			}
			return created && len(uniqueIDs) == 0, fmt.Errorf("no matching accounts")
		}
		syncTagCounts(platformKey, f)
		out = TagDefinitionDTO{
			ID:        tagID,
			Name:      strings.TrimSpace(tag.Name),
			Color:     strings.TrimSpace(tag.Color),
			ExpiresAt: strings.TrimSpace(tag.ExpiresAt),
		}
		return true, nil
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

func (b *Service) ClearAccountTags(platformKey string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return fmt.Errorf("invalid tag parameters")
	}
	return withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		// Managed assignments survive: the sweep owns them, and clearing
		// them here would only fight the next refresh.
		for uid, ids := range f.AccountTags {
			kept := ids[:0]
			for _, id := range ids {
				if def, ok := f.Tags[id]; ok && isSweepManagedDef(def) {
					kept = append(kept, id)
				} else {
					clearAccountTagExpiry(f, uid, id)
				}
			}
			if len(kept) == 0 {
				delete(f.AccountTags, uid)
				delete(f.AccountTagExpiries, uid)
			} else {
				f.AccountTags[uid] = kept
			}
		}
		pruneUnusedTagDefinitions(f)
		syncTagCounts(platformKey, f)
		return true, nil
	})
}

func (b *Service) RemoveTagFromAccount(platformKey, uniqueID, tagID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	tagID = strings.TrimSpace(tagID)
	if platformKey == "" || uniqueID == "" || tagID == "" {
		return fmt.Errorf("invalid tag parameters")
	}
	return withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		if def, ok := f.Tags[tagID]; ok && isSweepManagedDef(def) {
			return false, fmt.Errorf("tag %q is managed by the app", def.Name)
		}
		cur := f.AccountTags[uniqueID]
		if len(cur) == 0 {
			return false, nil
		}
		next := cur[:0]
		for _, x := range cur {
			if strings.EqualFold(strings.TrimSpace(x), tagID) {
				continue
			}
			next = append(next, x)
		}
		if len(next) == 0 {
			delete(f.AccountTags, uniqueID)
		} else {
			f.AccountTags[uniqueID] = next
		}
		clearAccountTagExpiry(f, uniqueID, tagID)
		pruneUnusedTagDefinitions(f)
		syncTagCounts(platformKey, f)
		return true, nil
	})
}

func (b *Service) CreateTagAndAddToAccount(platformKey, uniqueID, name string) (TagDefinitionDTO, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var zero TagDefinitionDTO
	if err := security.RequireUnlocked(); err != nil {
		return zero, err
	}
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	name, err := tagNameOK(name)
	if err != nil {
		return zero, err
	}
	if platformKey == "" || uniqueID == "" {
		return zero, fmt.Errorf("invalid tag parameters")
	}
	if reservedTagName(name) {
		return zero, fmt.Errorf("tag name %q is reserved for app-managed tags", name)
	}
	var out TagDefinitionDTO
	err = withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		id, err := newTagID()
		if err != nil {
			return false, err
		}
		color, err := randomSaturatedColorHex()
		if err != nil {
			return false, err
		}
		f.Tags[id] = tagFileEntry{Name: name, Color: color}
		if !containsTagID(f.AccountTags[uniqueID], id) {
			f.AccountTags[uniqueID] = append(f.AccountTags[uniqueID], id)
		}
		syncTagCounts(platformKey, f)
		out = TagDefinitionDTO{ID: id, Name: name, Color: color}
		return true, nil
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

func (b *Service) RemoveTagFromAllAccounts(platformKey, tagID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	tagID = strings.TrimSpace(tagID)
	if platformKey == "" || tagID == "" {
		return fmt.Errorf("invalid tag parameters")
	}
	return withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		if def, ok := f.Tags[tagID]; ok && isSweepManagedDef(def) {
			return false, fmt.Errorf("tag %q is managed by the app", def.Name)
		}
		for uid, cur := range f.AccountTags {
			next := cur[:0]
			for _, id := range cur {
				if strings.EqualFold(strings.TrimSpace(id), tagID) {
					continue
				}
				next = append(next, id)
			}
			if len(next) == 0 {
				delete(f.AccountTags, uid)
			} else {
				f.AccountTags[uid] = next
			}
			clearAccountTagExpiry(f, uid, tagID)
		}
		pruneUnusedTagDefinitions(f)
		syncTagCounts(platformKey, f)
		return true, nil
	})
}

func (b *Service) SetTagExpiry(platformKey, uniqueID, tagID, scope, expiresAt string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return fmt.Errorf("invalid tag parameters")
	}
	return withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		if def, ok := f.Tags[strings.TrimSpace(tagID)]; ok && isSweepManagedDef(def) {
			return false, fmt.Errorf("tag %q is managed by the app", def.Name)
		}
		if err := setTagExpiryOnFile(f, uniqueID, tagID, scope, expiresAt); err != nil {
			return false, err
		}
		return true, nil
	})
}

func (b *Service) PruneExpiredTags(platformKey string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := security.RequireUnlocked(); err != nil {
		return false, err
	}
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return false, fmt.Errorf("invalid tag parameters")
	}
	pruned := false
	err := withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		pruned = pruneExpiredTagsInFile(f, time.Now().UTC())
		if pruned {
			syncTagCounts(platformKey, f)
		}
		return pruned, nil
	})
	return pruned, err
}

func (b *Service) ApplySpecialTag(platformKey, uniqueID, specialID string) (TagDefinitionDTO, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var zero TagDefinitionDTO
	if err := security.RequireUnlocked(); err != nil {
		return zero, err
	}
	platformKey = strings.TrimSpace(platformKey)
	uniqueID = strings.TrimSpace(uniqueID)
	specialID = strings.TrimSpace(specialID)
	if platformKey == "" || uniqueID == "" {
		return zero, fmt.Errorf("invalid tag parameters")
	}
	if specialID != "cs2-drop-claimed" {
		return zero, fmt.Errorf("unknown special tag")
	}
	var out TagDefinitionDTO
	err := withIdsFile(platformKey, func(f *idsFile) (bool, error) {
		// Only the app-created definition is adopted: setting a definition
		// expiry on a user tag with the same name would prune it from
		// every account at the reset.
		tagID := findManagedTagID(f, SpecialTagCS2DropClaimed)
		var tag tagFileEntry
		if tagID != "" {
			tag = f.Tags[tagID]
		} else {
			var err error
			tagID, err = newTagID()
			if err != nil {
				return false, err
			}
			color, err := randomSaturatedColorHex()
			if err != nil {
				return false, err
			}
			tag = tagFileEntry{Name: SpecialTagCS2DropClaimed, Color: color, Managed: true}
		}
		tag.ExpiresAt = nextCS2DropReset(time.Now().UTC()).Format(time.RFC3339)
		f.Tags[tagID] = tag
		if !containsTagID(f.AccountTags[uniqueID], tagID) {
			f.AccountTags[uniqueID] = append(f.AccountTags[uniqueID], tagID)
		}
		clearAccountTagExpiry(f, uniqueID, tagID)
		syncTagCounts(platformKey, f)
		out = TagDefinitionDTO{
			ID:        tagID,
			Name:      strings.TrimSpace(tag.Name),
			Color:     strings.TrimSpace(tag.Color),
			ExpiresAt: strings.TrimSpace(tag.ExpiresAt),
		}
		return true, nil
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}
