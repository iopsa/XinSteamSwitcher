// Package ipc forwards command-line arguments from a second launch to the
// running GUI instance (Windows named pipe, Unix socket elsewhere).
package ipc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// ArgsEnvelope is one line-delimited JSON message to the GUI process.
type ArgsEnvelope struct {
	Argv []string `json:"argv"`
}

// Message limits: a forwarded command line is a handful of short flags.
// Anything bigger is not our own second instance, and reading it unbounded
// would let any local process make the GUI allocate without limit.
const (
	maxMessageBytes = 64 << 10
	maxArgvCount    = 128
	maxArgBytes     = 8 << 10
)

func validateArgv(argv []string) error {
	if len(argv) > maxArgvCount {
		return fmt.Errorf("ipc: too many arguments (%d > %d)", len(argv), maxArgvCount)
	}
	for _, arg := range argv {
		if len(arg) > maxArgBytes {
			return fmt.Errorf("ipc: argument too long (%d > %d bytes)", len(arg), maxArgBytes)
		}
	}
	return nil
}

func writeEnvelope(conn net.Conn, argv []string) error {
	if err := validateArgv(argv); err != nil {
		return err
	}
	b, err := json.Marshal(ArgsEnvelope{Argv: append([]string(nil), argv...)})
	if err != nil {
		return err
	}
	if len(b) > maxMessageBytes {
		return errors.New("ipc: message too large")
	}
	b = append(b, '\n')
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	_, err = conn.Write(b)
	return err
}

func readEnvelope(conn net.Conn) ([]string, error) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(io.LimitReader(conn, maxMessageBytes+1)).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, err
	}
	if len(line) > maxMessageBytes {
		return nil, errors.New("ipc: message too large")
	}
	var env ArgsEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return nil, err
	}
	if err := validateArgv(env.Argv); err != nil {
		return nil, err
	}
	return env.Argv, nil
}
