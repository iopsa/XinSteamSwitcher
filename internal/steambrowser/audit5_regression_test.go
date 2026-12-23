package steambrowser

import "testing"

// Audit 5 High: CloseAll only closed windows that already existed; an
// open still in flight landed afterwards, signed in, behind the lock.
// The generation bump is what refuses it.
func TestCloseAllInvalidatesInFlightOpens(t *testing.T) {
	s := NewService(nil, t.TempDir(), false)
	gen := s.currentLockGeneration()
	if !s.lockGenerationCurrent(gen) {
		t.Fatal("fresh generation should be current")
	}
	s.CloseAll()
	if s.lockGenerationCurrent(gen) {
		t.Fatal("open begun before CloseAll still current after it")
	}
	if !s.lockGenerationCurrent(s.currentLockGeneration()) {
		t.Fatal("opens after CloseAll (post-unlock) should be allowed")
	}
}
