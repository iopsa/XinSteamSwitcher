package platform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var (
	platformsJSONCache struct {
		mu     sync.RWMutex
		exeDir string
		data   []byte
		loaded bool
	}
)

// LoadPlatformsJSON returns the effective platforms configuration: the base
// Platforms.json after optional merge with {UserDataDir}/Platforms.custom.json.
// A Steam entry in the custom file replaces the base Steam entry. Custom file
// must be valid JSON with a top-level "Platforms" object.
//
// This build is Steam-only: whatever the base or custom catalog contains, the
// result holds exactly one platform, Steam (restored from the embedded
// catalog when the file on disk has no Steam entry). Entries for other
// platforms are dropped, never honoured.
//
// When the default base Platforms.json is missing under the user data folder,
// it is created from the embedded catalog (first run). An existing file is
// replaced only when the embedded catalog carries a newer Version; otherwise
// it is left alone. Keep local edits in Platforms.custom.json, which merges
// over the base and is never overwritten. There is no catalog auto-update.
//
// The returned slice is cached internally and shared across callers; it must be
// treated as read-only. Callers that need to mutate the bytes should make a copy.
func LoadPlatformsJSON(exeDir string) ([]byte, error) {
	exeDir = filepath.Clean(exeDir)

	platformsJSONCache.mu.RLock()
	if platformsJSONCache.loaded && platformsJSONCache.exeDir == exeDir {
		data := platformsJSONCache.data
		platformsJSONCache.mu.RUnlock()
		return data, nil
	}
	platformsJSONCache.mu.RUnlock()

	readOnly := dataPathsReadOnly.Load()
	if !readOnly {
		if err := seedEmbeddedPlatforms(exeDir); err != nil {
			return nil, err
		}
	}
	s, err := loadSettings(exeDir)
	if err != nil {
		return nil, err
	}
	basePath := resolvePlatformsPath(exeDir, s)
	base, err := os.ReadFile(basePath)
	if err != nil {
		if readOnly && errors.Is(err, os.ErrNotExist) && len(embeddedPlatformsJSON) > 0 {
			// Alongside the running instance: use the embedded catalog
			// in memory instead of seeding it to disk.
			base = embeddedPlatformsJSON
		} else {
			return nil, fmt.Errorf("read %s: %w", basePath, err)
		}
	}
	if s.PlatformsJSONPath == "" {
		if merged, changed, err := addEmbeddedSteamPlatform(base, embeddedPlatformsJSON); err != nil {
			return nil, fmt.Errorf("restore embedded Steam platform: %w", err)
		} else if changed {
			if !readOnly {
				if err := atomicWriteBytes(basePath, merged, 0o644); err != nil {
					return nil, fmt.Errorf("write %s: %w", basePath, err)
				}
			}
			base = merged
		}
	}

	effective := base
	customPath := filepath.Join(UserDataDir(exeDir), "Platforms.custom.json")
	custom, err := os.ReadFile(customPath)
	switch {
	case err == nil:
		effective, err = mergePlatformsJSON(base, custom)
		if err != nil {
			return nil, fmt.Errorf("merge Platforms.custom.json: %w", err)
		}
	case errors.Is(err, os.ErrNotExist):
		// No custom overlay.
	default:
		return nil, fmt.Errorf("read %s: %w", customPath, err)
	}

	out, err := filterPlatformsJSONToSteam(effective)
	if err != nil {
		return nil, err
	}
	platformsJSONCache.mu.Lock()
	platformsJSONCache.exeDir = exeDir
	platformsJSONCache.data = bytes.Clone(out)
	platformsJSONCache.loaded = true
	platformsJSONCache.mu.Unlock()
	return platformsJSONCache.data, nil
}

// filterPlatformsJSONToSteam reduces a catalog to its Steam entry alone,
// canonicalising the key to "Steam". A catalog with no Steam entry gets the
// embedded one (or a minimal identifiers-only entry when nothing is embedded),
// so the result always describes the one supported platform.
func filterPlatformsJSONToSteam(raw []byte) ([]byte, error) {
	var file platformsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	if file.Platforms == nil {
		return nil, errors.New("invalid Platforms.json: missing Platforms")
	}
	steam, ok := steamCatalogEntry(file.Platforms)
	if !ok {
		steam = embeddedSteamCatalogEntry()
	}
	file.Platforms = map[string]json.RawMessage{SteamPlatformName: steam}
	return json.Marshal(file)
}

// steamCatalogEntry finds the Steam entry under any casing, preferring the
// canonical key when several casings are present.
func steamCatalogEntry(platforms map[string]json.RawMessage) (json.RawMessage, bool) {
	if entry, ok := platforms[SteamPlatformName]; ok {
		return entry, true
	}
	for name, entry := range platforms {
		if IsSteamPlatformKey(name) {
			return entry, true
		}
	}
	return nil, false
}

func embeddedSteamCatalogEntry() json.RawMessage {
	if len(embeddedPlatformsJSON) > 0 {
		var defaults platformsFile
		if err := json.Unmarshal(embeddedPlatformsJSON, &defaults); err == nil {
			if entry, ok := steamCatalogEntry(defaults.Platforms); ok {
				return entry
			}
		}
	}
	return json.RawMessage(`{"Identifiers":["s","steam","valve"]}`)
}

func seedEmbeddedPlatforms(exeDir string) error {
	if len(embeddedPlatformsJSON) == 0 {
		return nil
	}
	ud := UserDataDir(exeDir)
	if err := os.MkdirAll(ud, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(ud, PlatformsFileName())
	st, err := os.Stat(dest)
	switch {
	case err == nil && !st.IsDir():
		if !embeddedPlatformsSupersede(dest) {
			return nil
		}
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}
	return atomicWriteBytes(dest, bytes.Clone(embeddedPlatformsJSON), 0o644)
}

// embeddedPlatformsSupersede reports whether the embedded catalog is newer than
// the copy already at path.
//
// A local file that is unreadable or carries no Version counts as older on
// purpose: the pre-v4 C# releases wrote their catalog to this same location
// without a Version field, so an in-place upgrade would otherwise pin the user
// to a pre-rewrite catalog forever and no descriptor fix would ever reach them.
func embeddedPlatformsSupersede(path string) bool {
	embeddedVer, err := parsePlatformsJSONVersion(embeddedPlatformsJSON)
	if err != nil {
		return false
	}
	local, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	localVer, _ := parsePlatformsJSONVersion(local)
	return catalogVersionNewer(embeddedVer, localVer)
}

// parsePlatformsJSONVersion reads the top-level Version field from a catalog.
func parsePlatformsJSONVersion(data []byte) (string, error) {
	var file platformsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return "", err
	}
	v := strings.TrimSpace(file.Version)
	if v == "" {
		return "", errors.New("Platforms.json missing Version")
	}
	return v, nil
}

// catalogVersionNewer reports whether latest is strictly newer than current.
// Versions are dotted numbers ("4.0.11"); anything else (a missing version, a
// legacy date tag) counts as older than a dotted version.
func catalogVersionNewer(latest, current string) bool {
	latestParts, latestOK := parseCatalogVersion(latest)
	if !latestOK {
		return false
	}
	currentParts, currentOK := parseCatalogVersion(current)
	if !currentOK {
		return true
	}
	for i := range latestParts {
		if latestParts[i] != currentParts[i] {
			return latestParts[i] > currentParts[i]
		}
	}
	return false
}

func parseCatalogVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// mergePlatformsJSON overlays the custom catalog's Steam entry on the base.
// Non-Steam entries in either file are dropped by the caller-visible filter;
// they are not merged in here either.
func mergePlatformsJSON(base, overlay []byte) ([]byte, error) {
	var main, over platformsFile
	if err := json.Unmarshal(base, &main); err != nil {
		return nil, err
	}
	if main.Platforms == nil {
		main.Platforms = map[string]json.RawMessage{}
	}
	if err := json.Unmarshal(overlay, &over); err != nil {
		return nil, err
	}
	if over.Platforms == nil {
		return base, nil
	}
	if steam, ok := steamCatalogEntry(over.Platforms); ok {
		main.Platforms[SteamPlatformName] = steam
	}
	return json.Marshal(main)
}

// addEmbeddedSteamPlatform restores the embedded Steam entry into a catalog
// file that has none, reporting whether it changed anything. Other entries
// are left in the file; LoadPlatformsJSON filters them out of the result.
func addEmbeddedSteamPlatform(base, embedded []byte) ([]byte, bool, error) {
	var current platformsFile
	if err := json.Unmarshal(base, &current); err != nil {
		return nil, false, err
	}
	if current.Platforms == nil {
		return nil, false, errors.New("Platforms.json missing Platforms")
	}
	if _, ok := steamCatalogEntry(current.Platforms); ok {
		return base, false, nil
	}
	current.Platforms[SteamPlatformName] = embeddedSteamCatalogEntryFrom(embedded)
	merged, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return nil, false, err
	}
	return merged, true, nil
}

func embeddedSteamCatalogEntryFrom(embedded []byte) json.RawMessage {
	if len(embedded) > 0 {
		var defaults platformsFile
		if err := json.Unmarshal(embedded, &defaults); err == nil {
			if entry, ok := steamCatalogEntry(defaults.Platforms); ok {
				return entry
			}
		}
	}
	return json.RawMessage(`{"Identifiers":["s","steam","valve"]}`)
}
