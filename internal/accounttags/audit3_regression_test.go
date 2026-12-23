package accounttags

import "testing"

// Duplicate managed definitions (legacy beside canonical) collapse to
// one assignment on apply and both come off on clear.
func TestDuplicateManagedTagDefinitionsCollapse(t *testing.T) {
	useManagedTagRoot(t)
	if err := withIdsFile(managedTagPlatform, func(f *idsFile) (bool, error) {
		f.IDs[managedTagAccount] = "account"
		f.Tags["aaa-managed"] = tagFileEntry{Name: ManagedTagCS2Prime, Color: managedTagColors[ManagedTagCS2Prime], Managed: true}
		f.Tags["bbb-managed"] = tagFileEntry{Name: "cs2 prime", Color: managedTagColors[ManagedTagCS2Prime]}
		f.AccountTags[managedTagAccount] = []string{"aaa-managed", "bbb-managed"}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := SetManagedTag(managedTagPlatform, managedTagAccount, ManagedTagCS2Prime, true, ""); err != nil {
		t.Fatal(err)
	}
	if got := accountTagNames(t, managedTagAccount); len(got) != 1 || got[0] != ManagedTagCS2Prime {
		t.Fatalf("duplicate managed tag assignments = %#v", got)
	}
	// Re-seed the duplicate and clear: both definitions must come off.
	if err := withIdsFile(managedTagPlatform, func(f *idsFile) (bool, error) {
		f.Tags["bbb-managed"] = tagFileEntry{Name: ManagedTagCS2Prime, Color: managedTagColors[ManagedTagCS2Prime], Managed: true}
		f.AccountTags[managedTagAccount] = append(f.AccountTags[managedTagAccount], "bbb-managed")
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ClearManagedTag(managedTagPlatform, ManagedTagCS2Prime); err != nil {
		t.Fatal(err)
	}
	if got := accountTagNames(t, managedTagAccount); len(got) != 0 {
		t.Fatalf("clear left duplicate managed tags: %#v", got)
	}
	if err := SetManagedTag(managedTagPlatform, managedTagAccount, ManagedTagCS2Prime, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := SetManagedTag(managedTagPlatform, managedTagAccount, ManagedTagCS2Prime, false, ""); err != nil {
		t.Fatal(err)
	}
	if got := accountTagNames(t, managedTagAccount); len(got) != 0 {
		t.Fatalf("remove left managed tags: %#v", got)
	}
}
