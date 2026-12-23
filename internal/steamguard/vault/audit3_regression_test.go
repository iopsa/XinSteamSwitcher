package vault

import (
	"os"
	"path/filepath"
	"testing"
)

// A poison legacy slot must not brick a vault whose password slot is
// fine: it is dropped on open and gone after the next commit. Crypto
// for the surviving slot is unchanged.
func TestPoisonSlotDoesNotBrickVault(t *testing.T) {
	root := filepath.Join(t.TempDir(), "vault")
	v, err := Create(root, slotTestPassword, WithKDFParams(slotTestKDF()))
	if err != nil {
		t.Fatal(err)
	}
	genPath, err := generationPath(root, v.active)
	if err != nil {
		t.Fatal(err)
	}
	var h header
	if err := readJSONFile(filepath.Join(genPath, headerName), maxHeader, &h); err != nil {
		t.Fatal(err)
	}
	poisonID, err := randomID()
	if err != nil {
		t.Fatal(err)
	}
	poison := keySlot{
		ID:    poisonID,
		Label: "legacy poison",
		Factors: []slotFactor{
			{Type: "legacy-unknown-factor", Salt: "not-a-salt"},
		},
	}
	h.Slots = append([]keySlot{poison}, h.Slots...)
	raw, err := marshalJSON(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(genPath, headerName), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if info, err := Inspect(root); err != nil || len(info.WaysIn) != 1 {
		t.Fatalf("inspect with poison slot = %+v, %v", info, err)
	}
	reopened, err := Open(root, WithKDFParams(slotTestKDF()))
	if err != nil {
		t.Fatalf("open with poison slot: %v", err)
	}
	if slots := reopened.ListSlots(); len(slots) != 1 {
		t.Fatalf("slots after sanitize = %+v", slots)
	}
	if err := reopened.Unlock(slotTestPassword, FixedLease); err != nil {
		t.Fatalf("unlock through surviving slot: %v", err)
	}
}

// A header whose only slot is poison is still refused.
func TestAllPoisonSlotsRefused(t *testing.T) {
	h := newSlotTestHeader(t)
	id, err := randomID()
	if err != nil {
		t.Fatal(err)
	}
	h.Slots = []keySlot{{ID: id, Label: "poison", Factors: []slotFactor{{Type: "nope", Salt: "x"}}}}
	if _, err := validateHeaderForOpen(h); err == nil {
		t.Fatal("all-poison header accepted")
	}
}
