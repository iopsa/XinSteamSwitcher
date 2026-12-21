package platform

import (
	"bytes"
	"encoding/json"
	"sync"
)

// catalogIndex holds one catalog's per-platform JSON, split out once.
//
// The index is keyed on the catalog bytes rather than on a path or a
// generation counter, so a rewritten or swapped-out Platforms.json rebuilds it
// on the next lookup without anything having to remember to invalidate.
var catalogIndex struct {
	mu      sync.RWMutex
	raw     []byte
	entries map[string]json.RawMessage
	names   []string
}

// indexCatalog returns the per-platform JSON and the sorted platform names for
// raw, splitting the catalog only when it is not the one already indexed.
//
// The returned map must be treated as read-only: it is the cached one, and the
// json.RawMessage values in it hold copies of the catalog bytes, so callers
// unmarshal from them into their own values and nothing shared escapes.
func indexCatalog(raw []byte) (map[string]json.RawMessage, []string, error) {
	catalogIndex.mu.RLock()
	if catalogIndex.entries != nil && bytes.Equal(catalogIndex.raw, raw) {
		entries, names := catalogIndex.entries, catalogIndex.names
		catalogIndex.mu.RUnlock()
		return entries, names, nil
	}
	catalogIndex.mu.RUnlock()

	var top struct {
		Platforms map[string]json.RawMessage `json:"Platforms"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, nil, err
	}
	if top.Platforms == nil {
		return nil, nil, nil
	}

	// Steam-only, even for a catalog handed straight to a descriptor lookup:
	// entries for other platforms never enter the index.
	entries := make(map[string]json.RawMessage, 1)
	var names []string
	if steam, ok := steamCatalogEntry(top.Platforms); ok {
		entries[SteamPlatformName] = steam
		names = []string{SteamPlatformName}
	}

	catalogIndex.mu.Lock()
	catalogIndex.raw = bytes.Clone(raw)
	catalogIndex.entries = entries
	catalogIndex.names = names
	catalogIndex.mu.Unlock()

	return entries, names, nil
}
