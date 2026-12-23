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
	taskName := startupTrayTaskName(sid)
	// Pre-audit5 tasks were named by username; clean those up too when
	// they point at our exe names.
	usernameTaskName := startupTaskFolder + `\Start Tray - ` + sanitizeTaskNameComponent(name)
	if usernameTaskName != taskName {
		if cmd, ok := registeredStartupTrayTaskCommand(usernameTaskName); ok &&
			commandOwnedByExeNames(cmd, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe") {
			_ = deleteStartupTask(usernameTaskName)
		}
	}
	// Legacy tasks (pre-rename folder, username- or SID-named): delete
	// only when they still point at a legacy/renamed exe, not when
	// another program reused the folder/name.
	for _, legacyName := range []string{
		legacyStartupTaskFolder + strings.TrimPrefix(taskName, startupTaskFolder),
		legacyStartupTaskFolder + `\Start Tray - ` + sanitizeTaskNameComponent(name),
	} {
		if cmd, ok := registeredStartupTrayTaskCommand(legacyName); !ok ||
			commandOwnedByExeNames(cmd, "TcNo-Acc-Switcher.exe", "XinSteamSwitcher.exe") {
			// Unelevated runs cannot delete it; the next elevated start retries.
			_ = deleteStartupTask(legacyName)
		}
	}

	if !enabled {
		// The task name is per-account, shared by every copy: turning
		// autostart off in this copy must not delete the task another
		// copy registered for itself.
		if cmd, ok := registeredStartupTrayTaskCommand(taskName); ok &&
			!commandOwnedByExe(cmd, exePath) {
			return nil
		}
		return deleteStartupTask(taskName)
	}

	exePath = filepath.Clean(strings.TrimSpace(exePath))
	if exePath == "" {
		return fmt.Errorf("empty executable path")
	}

	// The preference is reconciled on every launch, so skip the (elevation-
	// requiring) write when the registered task already points at this build.
	if cur, ok := registeredStartupTrayTaskCommand(taskName); ok {
		if strings.EqualFold(cur, exePath) {
			return nil
		}
		if !force && !commandOwnedByExe(cur, exePath) {
			// Another existing copy owns this account's task.
			return nil
		}
	}

	xmlPath, err := writeStartupTrayTaskXML(exePath, sid)
	if err != nil {
		return err
	}
	defer os.Remove(xmlPath)

	_, err = runSchtasks("/Create", "/TN", taskName, "/XML", xmlPath, "/F")
	return err
}

// registeredStartupTrayTaskCommand returns the executable the registered task
// runs. ok is false when there is no task, or its definition cannot be read.
func registeredStartupTrayTaskCommand(taskName string) (cmd string, ok bool) {
	out, err := runSchtasks("/Query", "/TN", taskName, "/XML", "ONE")
	if err != nil {
		return "", false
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
	if err := dec.Decode(&def); err != nil || len(def.Actions.Exec) == 0 {
		return "", false
	}
	// Task Scheduler keeps whatever quoting the definition was registered with.
	c := strings.Trim(strings.TrimSpace(def.Actions.Exec[0].Command), `"`)
	if c == "" {
		return "", false
	}
	return filepath.Clean(c), true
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

func runSchtasks(args ...string) (string, error) {
	// A hung schtasks must not hang startup/settings forever.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "schtasks.exe", args...)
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
