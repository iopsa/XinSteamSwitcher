package accounttags

import "testing"

// Audit 5 Low: clearing a managed tag whose definition had no assignments
// left the orphan definition behind, still listed and counted.
func TestClearManagedTagPrunesOrphanDefinition(t *testing.T) {
	useManagedTagRoot(t)
	if err := withIdsFile(managedTagPlatform, func(f *idsFile) (bool, error) {
		f.Tags["orphan-managed"] = tagFileEntry{
			Name: ManagedTagCS2Cooldown, Color: managedTagColors[ManagedTagCS2Cooldown], Managed: true,
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ClearManagedTag(managedTagPlatform, ManagedTagCS2Cooldown); err != nil {
		t.Fatal(err)
	}
	if err := withIdsFile(managedTagPlatform, func(f *idsFile) (bool, error) {
		if _, ok := f.Tags["orphan-managed"]; ok {
			t.Fatal("orphan managed tag definition survived ClearManagedTag")
		}
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
}
