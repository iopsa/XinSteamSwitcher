package vault

import "testing"

// Records from a provider this build does not own must be skipped, never
// surfaced as Steam accounts, while bare SteamID64 identities pass through.
func TestSteamRecordsSkipsPrefixedIdentities(t *testing.T) {
	records := []RecordInfo{
		{ID: "steam", SteamID64: "76561198000000000"},
		{ID: "legacy", SteamID64: "other-provider:US-1234-5678-9012"},
		{ID: "unknown", SteamID64: "future:123"},
	}
	filtered := steamRecords(records)
	if len(filtered) != 1 || filtered[0].ID != "steam" {
		t.Fatalf("steamRecords = %+v, want only the Steam record", filtered)
	}
	if got := steamRecords(nil); len(got) != 0 {
		t.Fatalf("steamRecords(nil) = %+v, want empty", got)
	}
}
