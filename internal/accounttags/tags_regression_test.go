package accounttags

import (
	"sync"
	"testing"
)

// A user tag that shares a managed name is the user's: the sweep must
// create its own definition beside it, and clearing the managed tag must
// leave the user's assignment alone.
func TestManagedTagDoesNotAdoptUserTagWithSameName(t *testing.T) {
	useManagedTagRoot(t)
	const userTagID = "usertag00000000000000000000001"
	if err := withIdsFile(managedTagPlatform, func(f *idsFile) (bool, error) {
		f.IDs[managedTagAccount] = "account"
		f.Tags[userTagID] = tagFileEntry{Name: ManagedTagCS2Cooldown, Color: "#123456"}
		f.AccountTags[managedTagAccount] = []string{userTagID}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := SetManagedTag(managedTagPlatform, managedTagAccount, ManagedTagCS2Cooldown, true, ""); err != nil {
		t.Fatal(err)
	}
	f, err := readIdsFile(managedTagPlatform)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Tags) != 2 {
		t.Fatalf("definitions = %#v, want user and managed side by side", f.Tags)
	}
	if len(f.AccountTags[managedTagAccount]) != 2 {
		t.Fatalf("assignments = %v, want both tags", f.AccountTags[managedTagAccount])
	}
	// DTO identity: only the sweep's own definition is managed.
	for _, dto := range resolveTagsForAccount(f, managedTagAccount) {
		if dto.ID == userTagID && dto.Managed {
			t.Fatal("user tag reported as managed")
		}
		if dto.ID != userTagID && !dto.Managed {
			t.Fatal("sweep tag not reported as managed")
		}
	}

	if err := ClearManagedTag(managedTagPlatform, ManagedTagCS2Cooldown); err != nil {
		t.Fatal(err)
	}
	f, err = readIdsFile(managedTagPlatform)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.AccountTags[managedTagAccount]; len(got) != 1 || got[0] != userTagID {
		t.Fatalf("after clear assignments = %v, want only the user tag", got)
	}
	if _, ok := f.Tags[userTagID]; !ok {
		t.Fatal("user tag definition was removed by the managed clear")
	}
}

func TestCreateTagRejectsReservedManagedName(t *testing.T) {
	useManagedTagRoot(t)
	svc := NewService()
	if _, err := svc.CreateTagAndAddToAccount(managedTagPlatform, managedTagAccount, "cs2 prime"); err == nil {
		t.Fatal("creating a user tag with a managed name succeeded")
	}
	if _, err := svc.AddTagToAccounts(managedTagPlatform, []string{managedTagAccount}, ManagedTagCS2NonPrime); err == nil {
		t.Fatal("bulk-adding a managed name as a user tag succeeded")
	}
}

// UI edits and sweep writes share ids.json; neither may lose the other.
func TestConcurrentUserAndManagedTagWrites(t *testing.T) {
	useManagedTagRoot(t)
	svc := NewService()
	if err := withIdsFile(managedTagPlatform, func(f *idsFile) (bool, error) {
		f.IDs[managedTagAccount] = "account"
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := SetManagedTag(managedTagPlatform, managedTagAccount, ManagedTagCS2Prime, true, ""); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := svc.CreateTagAndAddToAccount(managedTagPlatform, managedTagAccount, "Main"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	f, err := readIdsFile(managedTagPlatform)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	for _, id := range f.AccountTags[managedTagAccount] {
		names[f.Tags[id].Name]++
	}
	if names[ManagedTagCS2Prime] != 1 {
		t.Fatalf("managed assignments = %v, want exactly one CS2 Prime", names)
	}
	if names["Main"] != 8 {
		t.Fatalf("user assignments = %v, want all 8 Main tags kept", names)
	}
}
