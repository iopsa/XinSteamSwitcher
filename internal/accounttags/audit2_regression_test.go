package accounttags

import "testing"

func TestExclusiveManagedTagsAndCaseCanonicalisation(t *testing.T) {
	useManagedTagRoot(t)
	names := []string{ManagedTagCS2Prime, ManagedTagCS2NonPrime}
	if err := SetExclusiveManagedTags(managedTagPlatform, managedTagAccount, names, ManagedTagCS2Prime); err != nil {
		t.Fatal(err)
	}
	if got := accountTagNames(t, managedTagAccount); len(got) != 1 || got[0] != ManagedTagCS2Prime {
		t.Fatalf("tags = %v, want [CS2 Prime]", got)
	}
	// Switching state replaces, never accumulates both.
	if err := SetExclusiveManagedTags(managedTagPlatform, managedTagAccount, names, ManagedTagCS2NonPrime); err != nil {
		t.Fatal(err)
	}
	if got := accountTagNames(t, managedTagAccount); len(got) != 1 || got[0] != ManagedTagCS2NonPrime {
		t.Fatalf("tags = %v, want [CS2 Non-Prime]", got)
	}
	// A differently-cased name is the same managed tag, not a second one.
	if err := SetManagedTag(managedTagPlatform, managedTagAccount, "cs2 prime", true, ""); err != nil {
		t.Fatal(err)
	}
	f, err := readIdsFile(managedTagPlatform)
	if err != nil {
		t.Fatal(err)
	}
	primeDefs := 0
	for _, def := range f.Tags {
		if canonical, ok := canonicalManagedTagName(def.Name); ok && canonical == ManagedTagCS2Prime {
			primeDefs++
			if def.Name != ManagedTagCS2Prime {
				t.Fatalf("definition name = %q, want canonical", def.Name)
			}
		}
	}
	if primeDefs != 1 {
		t.Fatalf("prime definitions = %d, want 1", primeDefs)
	}
}
