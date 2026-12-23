//go:build windows

package winutil

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

func currentUserForTask() (name, sid string, err error) {
	u, err := user.Current()
	if err != nil {
		return "", "", err
	}
	return u.Username, u.Uid, nil
}

// legacyStartupTaskFolder is the pre-rename Task Scheduler folder. Its task
// is deleted whenever the new one is synced so sign-in never launches both.
const legacyStartupTaskFolder = `\TcNo Account Switcher`

// SetStartupTrayTask registers or removes the logon task that starts
// the tray elevated. Both creating and deleting a HighestAvailable
// task require the current process to be elevated. With force=false (the
// every-launch sync) a task already pointing at another existing copy
// is left alone: syncing this copy must not steal autostart from the
// copy the user actually registered. An explicit settings toggle
// passes force=true.
func SetStartupTrayTask(exePath string, enabled, force bool) error {
	name, sid, err := currentUserForTask()
	if err != nil {
		return err
	}
	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "" {
		return fmt.Errorf("empty executable path")
	}
	// One canonical task name (SID-based). The username-named and
	// pre-rename-folder variants are aliases to clean up under the
	// same ownership gate, never parallel registrations.
	taskName := startupTrayTaskName(sid)
	aliases := []string{
		startupTaskFolder + `\Start Tray - ` + sanitizeTaskNameComponent(name),
		legacyStartupTaskFolder + strings.TrimPrefix(taskName, startupTaskFolder),
		legacyStartupTaskFolder + `\Start Tray - ` + sanitizeTaskNameComponent(name),
	}
	deletable := func(cmd string) bool { return autostartEntryDeletable(cmd, exePath, force) }
	cleanAliases := func() error {
		var errs []error
		seen := map[string]bool{taskName: true}
		for _, alias := range aliases {
			if seen[alias] {
				continue
			}
			seen[alias] = true
			cmd, found, qErr := registeredStartupTrayTaskCommand(alias)
			if qErr != nil {
				// Ownership unknown: never delete blind, and
				// never claim the alias is cleaned up.
				errs = append(errs, fmt.Errorf("check startup task %s: %w", alias, qErr))
				continue
			}
			if found && deletable(cmd) {
				if err := deleteStartupTask(alias); err != nil {
					errs = append(errs, err)
				}
			}
		}
		return errors.Join(errs...)
	}

	if !enabled {
		// Off removes the canonical task and every alias this copy
		// may remove; a query failure is an error, not a licence to
		// delete (or to report success while a task remains).
		var errs []error
		cmd, found, qErr := registeredStartupTrayTaskCommand(taskName)
		switch {
		case qErr != nil:
			errs = append(errs, fmt.Errorf("check startup task %s: %w", taskName, qErr))
		case found && deletable(cmd):
			if err := deleteStartupTask(taskName); err != nil {
				errs = append(errs, err)
			}
		}
		if err := cleanAliases(); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}

	cur, found, qErr := registeredStartupTrayTaskCommand(taskName)
	if qErr != nil {
		return fmt.Errorf("check startup task %s: %w", taskName, qErr)
	}
	if found {
		if strings.EqualFold(cur, exePath) {
			if err := cleanAliases(); err != nil {
				return fmt.Errorf("%w: %v", ErrAutostartCleanupIncomplete, err)
			}
			return nil
		}
		if !force && !commandOwnedByExe(cur, exePath) {
			// Another existing copy owns this account's task.
			return nil
		}
		if !deletable(cur) {
			return fmt.Errorf("startup task %s already points at another program (%s); remove it manually to enable autostart", taskName, cur)
		}
	}

	xmlPath, err := writeStartupTrayTaskXML(exePath, sid)
	if err != nil {
		return err
	}
	defer os.Remove(xmlPath)

	if _, err := runSchtasks("/Create", "/TN", taskName, "/XML", xmlPath, "/F"); err != nil {
		return err
	}
	// Verify the registration that actually landed; schtasks success
	// alone used to mask a task pointing elsewhere.
	after, found, qErr := registeredStartupTrayTaskCommand(taskName)
	if qErr != nil {
		return fmt.Errorf("verify startup task %s: %w", taskName, qErr)
	}
	if !found || !strings.EqualFold(after, exePath) {
		return fmt.Errorf("startup task %s does not point at %s after registration", taskName, exePath)
	}
	if err := cleanAliases(); err != nil {
		return fmt.Errorf("%w: %v", ErrAutostartCleanupIncomplete, err)
	}
	return nil
}

// StartupTrayTaskOwnedByOther reports whether the canonical task (or
// an alias) points at a different existing copy. A query failure is
// returned as an error so the caller can leave registrations alone
// instead of guessing ownership (audit6 Medium).
func StartupTrayTaskOwnedByOther(exePath string) (bool, error) {
	name, sid, err := currentUserForTask()
	if err != nil {
		return false, err
	}
	taskName := startupTrayTaskName(sid)
	names := []string{
		taskName,
		startupTaskFolder + `\Start Tray - ` + sanitizeTaskNameComponent(name),
		legacyStartupTaskFolder + strings.TrimPrefix(taskName, startupTaskFolder),
		legacyStartupTaskFolder + `\Start Tray - ` + sanitizeTaskNameComponent(name),
	}
	seen := map[string]bool{}
	for _, task := range names {
		if seen[task] {
			continue
		}
		seen[task] = true
		cmd, found, qErr := registeredStartupTrayTaskCommand(task)
		if qErr != nil {
			return false, qErr
		}
		if found && !commandOwnedByExe(cmd, exePath) {
			return true, nil
		}
	}
	return false, nil
}

// registeredStartupTrayTaskCommand returns the executable the
// registered task runs. found=false with err=nil means the task does
// not exist; any other failure (access denied, unparseable
// definition) is an error, because callers gate deletion/overwrite
// on ownership and "could not read it" must never read as "not ours,
// delete freely" or "nothing there, success" (audit6 Medium).
func registeredStartupTrayTaskCommand(taskName string) (cmd string, found bool, err error) {
	out, err := runSchtasks("/Query", "/TN", taskName, "/XML", "ONE")
	if err != nil {
		if isTaskNotFound(err) {
			return "", false, nil
		}
		if path := taskFilePathFor(os.Getenv("SystemRoot"), taskName); path != "" {
			if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
				return "", false, nil
			}
		}
		return "", false, err
	}
	var def struct {
		Actions struct {
			Exec []struct {
				Command string `xml:"Command"`
			} `xml:"Exec"`
		} `xml:"Actions"`
	}
	dec := xml.NewDecoder(strings.NewReader(out))
	// The declaration says UTF-16; runSchtasks already decoded the bytes, so the
	// reader hands the decoder the UTF-8 it actually wants.
	dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := dec.Decode(&def); err != nil {
		return "", false, fmt.Errorf("parse task definition: %w", err)
	}
	if len(def.Actions.Exec) == 0 {
		return "", false, errors.New("task definition has no exec action")
	}
	// Task Scheduler keeps whatever quoting the definition was registered with.
	c := strings.Trim(strings.TrimSpace(def.Actions.Exec[0].Command), `"`)
	if c == "" {
		return "", false, errors.New("task definition has an empty command")
	}
	return filepath.Clean(c), true, nil
}

func writeStartupTrayTaskXML(exePath, userID string) (string, error) {
	f, err := os.CreateTemp("", "xss-startup-task-*.xml")
	if err != nil {
		return "", err
	}
	path := f.Name()
	_, err = f.Write(utf16LEWithBOM(startupTrayTaskXML(exePath, userID)))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// startupTrayTaskXML builds the Task Scheduler definition. It is written out in
// full rather than assembled from /Create flags because those default to giving
// the task a three-day time limit and refusing to start on battery, neither of
// which suits something that lives in the tray.
func startupTrayTaskXML(exePath, userID string) string {
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Starts XinSteamSwitcher in the tray, as administrator, when you sign in.</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>` + escapeXML(userID) + `</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + escapeXML(userID) + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>false</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + escapeXML(exePath) + `</Command>
      <Arguments>` + escapeXML(RunCommandTrayArgs) + `</Arguments>
      <WorkingDirectory>` + escapeXML(filepath.Dir(exePath)) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>`
}

func escapeXML(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

// schtasks only reads task XML as UTF-16; a UTF-8 file is reported as malformed.
func utf16LEWithBOM(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2+len(units)*2)
	out = append(out, 0xFF, 0xFE)
	var buf [2]byte
	for _, u := range units {
		binary.LittleEndian.PutUint16(buf[:], u)
		out = append(out, buf[0], buf[1])
	}
	return out
}

type schtasksError struct {
	err    error
	output string
}

func (e *schtasksError) Error() string {
	if e.output == "" {
		return fmt.Sprintf("schtasks: %v", e.err)
	}
	return fmt.Sprintf("schtasks: %v: %s", e.err, e.output)
}

func (e *schtasksError) Unwrap() error { return e.err }

func schtasksPath() (string, error) { return systemBinaryPath("schtasks.exe") }

func runSchtasks(args ...string) (string, error) {
	// A hung schtasks must not hang startup/settings forever.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Absolute System32 path only: a bare "schtasks.exe" is resolved
	// through PATH (and, on Windows, the current directory), so a
	// planted schtasks.exe beside a portable copy or in a writable
	// PATH entry would run elevated in our place (audit6 Medium).
	schtasks, err := schtasksPath()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, schtasks, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(decodeSchtasksOutput(out))
	if err != nil {
		return text, &schtasksError{err: err, output: text}
	}
	return text, nil
}

// decodeSchtasksOutput converts the /XML output, which schtasks writes as
// UTF-16LE with a BOM when redirected, to a Go string. Everything else it prints
// is already single-byte text.
func decodeSchtasksOutput(b []byte) string {
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xFE {
		return string(b)
	}
	b = b[2:]
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(b[i:i+2]))
	}
	return string(utf16.Decode(units))
}

// deleteStartupTask removes a task, treating "never registered" as
// success. Existence is checked against the task file first, which does
// not depend on the Windows display language; the schtasks message match
// remains only as a fallback for when the file check is inconclusive
// (e.g. the Tasks folder is not readable unelevated).
func deleteStartupTask(taskName string) error {
	if path := taskFilePathFor(os.Getenv("SystemRoot"), taskName); path != "" {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	if _, err := runSchtasks("/Delete", "/TN", taskName, "/F"); err != nil && !isTaskNotFound(err) {
		// The delete may have raced another removal; re-check the file.
		if path := taskFilePathFor(os.Getenv("SystemRoot"), taskName); path != "" {
			if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
		}
		return err
	}
	if path := taskFilePathFor(os.Getenv("SystemRoot"), taskName); path != "" {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("startup task %s still exists after deletion", taskName)
		}
	}
	return nil
}

// isTaskNotFound is the fallback distinction between "there is no such
// task" and a real failure, for when the task-file check cannot answer.
// The HRESULTs are language-independent; the phrases are English-only and
// must not be the primary test.
func isTaskNotFound(err error) bool {
	var se *schtasksError
	if !errors.As(err, &se) {
		return false
	}
	s := strings.ToLower(se.output)
	return strings.Contains(s, "0x80070002") ||
		strings.Contains(s, "0x80070003") ||
		strings.Contains(s, "cannot find the file specified") ||
		strings.Contains(s, "does not exist") ||
		strings.Contains(s, "cannot find the path specified")
}
