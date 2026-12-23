package steam

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseLoginUsersDedupesAndPreservesUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "loginusers.vdf")
	data := "\"users\"\n{\n" +
		"\t\"76561198000000001\"\n\t{\n\t\t\"AccountName\"\t\t\"alice\"\n\t\t\"PersonaName\"\t\t\"Alice\"\n\t\t\"AllowAutoLogin\"\t\t\"1\"\n\t\t\"FutureField\"\t\t\"keep-me\"\n\t}\n" +
		"\t\"76561198000000001\"\n\t{\n\t\t\"AccountName\"\t\t\"alice\"\n\t\t\"AutoLogin\"\t\t\"1\"\n\t\t\"MostRecent\"\t\t\"1\"\n\t}\n}\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	users, err := ParseLoginUsers(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 {
		t.Fatalf("users = %d, want 1 deduped", len(users))
	}
	if users[0].AutoLogin != "1" || users[0].PersonaName != "Alice" {
		t.Fatalf("merged user = %+v", users[0])
	}
	out := string(KeyValueToText(LoginUsersToKeyValue(users)))
	if !strings.Contains(out, "FutureField") || !strings.Contains(out, "keep-me") || !strings.Contains(out, "AllowAutoLogin") {
		t.Fatalf("unknown fields stripped:\n%s", out)
	}
	if strings.Count(out, "76561198000000001") != 1 {
		t.Fatalf("duplicate row written back:\n%s", out)
	}
}

func TestLaunchSteamVerifiedRelaunchesOnceThenFails(t *testing.T) {
	starts := 0
	err := launchSteamVerifiedWith(func() bool { return false }, func() error {
		starts++
		return nil
	}, func(time.Duration) {})
	if err == nil || starts != 2 {
		t.Fatalf("err=%v starts=%d, want failure after 2 starts", err, starts)
	}
	starts = 0
	err = launchSteamVerifiedWith(func() bool { return starts > 0 }, func() error {
		starts++
		return nil
	}, func(time.Duration) {})
	if err != nil || starts != 1 {
		t.Fatalf("err=%v starts=%d, want success after 1 start", err, starts)
	}
	launchErr := errors.New("nope")
	err = launchSteamVerifiedWith(func() bool { return false }, func() error { return launchErr }, func(time.Duration) {})
	if !errors.Is(err, launchErr) {
		t.Fatalf("err=%v, want launch error", err)
	}
}

func TestSwitchHelperArgsCarryPersonaSkipAndExtraArgs(t *testing.T) {
	args := switchHelperArgs("76561198000000001", -2, []string{"-offline"})
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "+s:76561198000000001:-2") || !strings.Contains(joined, "-offline") {
		t.Fatalf("args = %v", args)
	}
	if args[len(args)-1] != gameModeSwitchFlag {
		t.Fatalf("flag not last: %v", args)
	}
}
