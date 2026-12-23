package steambrowser

import (
	"fmt"
	"sync"
	"testing"
)

// Audit 6 Medium: the final lock-generation check and the registry add
// were separate steps. A CloseAll landing between them bumped the
// generation and swept a registry the session was not in yet, and the
// add then landed a signed-in window behind the lock. Registration is
// atomic against the bump now: whichever order the two run in, no
// session registered under the old generation survives CloseAll.
func TestRegisterIfCurrentAtomicAgainstCloseAll(t *testing.T) {
	for round := 0; round < 200; round++ {
		s := NewService(nil, t.TempDir(), false)
		gen := s.currentLockGeneration()
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.registerIfCurrent(gen, &session{id: fmt.Sprintf("w%d", round)})
		}()
		go func() {
			defer wg.Done()
			s.CloseAll()
		}()
		wg.Wait()
		if count := s.sessions.count(); count != 0 {
			t.Fatalf("round %d: %d sessions survived CloseAll", round, count)
		}
	}
}
