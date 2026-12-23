package steamguard

import (
	"testing"

	"XinSteamSwitcher/internal/steamguard/vault"
)

// The list poll must not cancel an in-flight Decide/DecideBatch.
func TestConfirmationPollDoesNotCancelDecision(t *testing.T) {
	service := &Service{}
	decisionCtx, decisionOperation := service.beginConfirmationDecision()
	listCtx, _ := service.beginConfirmationOperation()
	if decisionCtx.Err() != nil {
		t.Fatal("list poll cancelled the decision")
	}
	if _, _ = service.beginConfirmationOperation(); decisionCtx.Err() != nil {
		t.Fatal("second list poll cancelled the decision")
	}
	if listCtx.Err() == nil {
		t.Fatal("superseded list poll was not cancelled")
	}
	service.resetConfirmationSession(false)
	if decisionCtx.Err() == nil {
		t.Fatal("teardown left the decision running")
	}
	service.endConfirmationDecision(decisionOperation)
}

// A password+backup slot is not a standalone backup key, and a
// key-only combination counts every losable factor it contains.
func TestSummariseFactorsJudgesWholeFactorSets(t *testing.T) {
	status := summariseFactors([]vault.SlotInfo{
		{ID: "a", Label: "Password and backup", Factors: []string{vault.FactorPassword, vault.FactorRecoveryCode}},
		{ID: "b", Label: "Keys", Factors: []string{vault.FactorKeyfile, vault.FactorSecurityKey}},
	})
	if status.HasBackupKey {
		t.Fatal("password+backup slot counted as a standalone backup key")
	}
	if status.KeyfileCount != 1 || status.SecurityKeyCount != 1 {
		t.Fatalf("key counts = %d/%d, want 1/1", status.KeyfileCount, status.SecurityKeyCount)
	}
	if status.PasswordOpens {
		t.Fatal("password+backup slot counted as password-only")
	}
	// Removing the key combination would leave only a slot needing the
	// paper code, so it is the last interactive way in.
	for _, factor := range status.Factors {
		if factor.ID == "b" && factor.Removable {
			t.Fatalf("last interactive way in removable: %+v", factor)
		}
	}
	ids := backupKeySlotIDs([]vault.SlotInfo{
		{ID: "a", Factors: []string{vault.FactorPassword, vault.FactorRecoveryCode}},
		{ID: "b", Factors: []string{vault.FactorPassword}},
	})
	if len(ids) != 1 || ids[0] != "a" {
		t.Fatalf("backupKeySlotIDs = %v, want [a]", ids)
	}
}
