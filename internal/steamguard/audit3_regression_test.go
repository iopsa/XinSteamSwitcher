package steamguard

import (
	"bytes"
	"context"
	"encoding/base64"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"XinSteamSwitcher/internal/steamguard/mafile"
	"XinSteamSwitcher/internal/steamguard/sessionrefresh"
	"XinSteamSwitcher/internal/steamguard/vault"
)

// The list refresh's abort path must not cancel a Decide submission or a
// detail fetch: Steam may or may not have acted on a cancelled decision.
func TestCancelConfirmationsOnlyCancelsListRefresh(t *testing.T) {
	service, _ := setupQRService(t)
	token := issueConfirmationCapability(t, service)
	listCtx, _ := service.beginConfirmationOperation()
	detailCtx, _ := service.beginConfirmationDetail()
	decisionCtx, _ := service.beginConfirmationDecision()
	if err := service.CancelConfirmations(token); err != nil {
		t.Fatal(err)
	}
	if listCtx.Err() == nil {
		t.Fatal("list refresh was not cancelled")
	}
	if decisionCtx.Err() != nil {
		t.Fatal("refresh abort cancelled an in-flight decision")
	}
	if detailCtx.Err() != nil {
		t.Fatal("refresh abort cancelled a detail fetch")
	}
	service.resetConfirmationSession(false)
	if decisionCtx.Err() == nil || detailCtx.Err() == nil {
		t.Fatal("window teardown must still cancel decision and detail")
	}
}

// A recovery-code combination slot is not a standalone backup, but
// removing it while only a losable factor remains strands the vault.
// One of two standalone backups may be removed.
func TestBackupKeyComboRemovalRules(t *testing.T) {
	status := summariseFactors([]vault.SlotInfo{
		{ID: "combo", Factors: []string{vault.FactorPassword, vault.FactorRecoveryCode}},
		{ID: "keyfile", Factors: []string{vault.FactorKeyfile}},
	})
	for _, factor := range status.Factors {
		if factor.ID == "combo" && factor.Removable {
			t.Fatalf("recovery combo removable leaving only a keyfile: %+v", factor)
		}
	}
	status = summariseFactors([]vault.SlotInfo{
		{ID: "backup-a", Factors: []string{vault.FactorRecoveryCode}},
		{ID: "backup-b", Factors: []string{vault.FactorRecoveryCode}},
		{ID: "keyfile", Factors: []string{vault.FactorKeyfile}},
	})
	for _, factor := range status.Factors {
		if factor.ID == "backup-a" && !factor.Removable {
			t.Fatalf("one of two standalone backups not removable: %+v", factor)
		}
	}
}

type audit3Refresher struct{ calls int }

func (r *audit3Refresher) Refresh(context.Context, uint64) (sessionrefresh.Result, error) {
	r.calls++
	return sessionrefresh.Result{}, nil
}

// The window gets one silent renewal attempt per failure stretch; a busy
// answer burned it. The renewal waits for the bound operation instead.
func TestSilentRefreshWaitsOutBusy(t *testing.T) {
	service, _ := setupQRService(t)
	token := issueConfirmationCapability(t, service)
	refresher := &audit3Refresher{}
	service.newSessionRefresher = func(*vault.Vault) steamSessionRefresher { return refresher }
	_, finish, err := service.startBoundSteamOperation(qrTestAccountID)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		finish()
	}()
	result, err := service.RefreshConfirmationsSession(token)
	if err != nil {
		t.Fatalf("silent refresh answered busy instead of waiting: %v", err)
	}
	// Refreshed either by this call or by the operation it waited for
	// (whose renewal made a second exchange unnecessary).
	if !result.Refreshed || refresher.calls > 1 {
		t.Fatalf("result = %+v, refresh calls = %d", result, refresher.calls)
	}
}

func audit3MergePlaintext(t *testing.T, accountName string, steamID uint64) []byte {
	t.Helper()
	account := mafile.Account{
		SharedSecret:   base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 20)),
		IdentitySecret: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x24}, 20)),
		DeviceID:       "android:01234567-89ab-cdef-0123-456789abcdef",
		AccountName:    accountName, FullyEnrolled: true,
		Session: &mafile.SessionData{SteamID: steamID},
	}
	plaintext, err := mafile.ExportPlaintext(account, mafile.ExportOptions{IncludeTokens: true})
	if err != nil {
		t.Fatal(err)
	}
	return plaintext
}

func audit3MergeBackup(t *testing.T, password string, steamID uint64, name string) string {
	t.Helper()
	source := filepath.Join(tempDir(t), "verified-backup")
	backup, err := vault.Create(source, password)
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.Unlock(password, vault.FixedLease); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.PutRecord(strconv.FormatUint(steamID, 10), audit3MergePlaintext(t, name, steamID)); err != nil {
		t.Fatal(err)
	}
	if err := backup.Lock(); err != nil {
		t.Fatal(err)
	}
	return source
}

// A stage left by a partial commit must not be reused for the next plan:
// choosing a new backup planned the old copy.
func TestRestoreMergePlanAfterPartialStagesNewBackup(t *testing.T) {
	useSettingsRoot(t)
	service := newServiceForTest()
	const password = "audit3 merge password"
	if _, err := service.Initialize(password, ""); err != nil {
		t.Fatal(err)
	}
	const firstID, secondID = uint64(76561198000000011), uint64(76561198000000012)
	first := audit3MergeBackup(t, password, firstID, "first_backup")
	plan, err := service.PlanRestoreMerge(first, password, "", "")
	if err != nil || plan.State != "ok" || len(plan.Accounts) != 1 {
		t.Fatalf("first plan = %+v, %v", plan, err)
	}
	// Partial commit: one selected id is not in the backup, so the stage
	// is kept for a re-commit.
	result, err := service.CommitRestoreMerge(password, "", "", "",
		[]string{strconv.FormatUint(firstID, 10), strconv.FormatUint(secondID, 10)})
	if err != nil || result.Failed != 1 {
		t.Fatalf("partial commit = %+v, %v", result, err)
	}
	if service.restoreMergeStage == "" {
		t.Fatal("stage discarded after partial commit")
	}
	second := audit3MergeBackup(t, password, secondID, "second_backup")
	plan, err = service.PlanRestoreMerge(second, password, "", "")
	if err != nil || plan.State != "ok" || len(plan.Accounts) != 1 {
		t.Fatalf("second plan = %+v, %v", plan, err)
	}
	if plan.Accounts[0].SteamID64 != strconv.FormatUint(secondID, 10) ||
		plan.Accounts[0].AccountName != "second_backup" {
		t.Fatalf("plan reused the partial stage instead of the new backup: %+v", plan.Accounts)
	}
	if err := service.CancelRestoreMerge(); err != nil {
		t.Fatal(err)
	}
}
