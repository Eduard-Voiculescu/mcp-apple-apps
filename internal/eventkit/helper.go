// Package eventkit talks to the Swift helper that owns this server's EventKit
// access. Go cannot reach EventKit without a hand-written Objective-C bridge, so
// the framework stays on the Swift side and the two exchange JSON.
package eventkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// helperEnvVar overrides where the helper binary is found.
const helperEnvVar = "MCP_APPLE_HELPER"

// helperName is the helper's filename, looked for beside this binary and on PATH.
const helperName = "mcp-apple-helper"

// The failure kinds the helper reports. They are matched instead of prose so the
// helper's wording can change without breaking behaviour here.
const (
	KindPermissionDenied = "permission_denied"
	KindListNotFound     = "list_not_found"
	KindReminderNotFound = "reminder_not_found"
	KindInvalidRequest   = "invalid_request"
)

// Error is a failure the helper reported.
type Error struct {
	Kind    string
	Message string
}

func (e *Error) Error() string {
	if e.Kind == KindPermissionDenied {
		return "this app has not been granted access to Reminders. Grant it in System Settings > Privacy & Security > Reminders, then retry"
	}

	return e.Message
}

type request struct {
	Op   string `json:"op"`
	Args any    `json:"args,omitempty"`
}

type response struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error *Error          `json:"error,omitempty"`
}

// UnmarshalJSON reads the helper's wire form for a failure.
func (e *Error) UnmarshalJSON(data []byte) error {
	var wire struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	e.Kind, e.Message = wire.Kind, wire.Message

	return nil
}

// Helper runs one operation per process against the helper binary.
type Helper struct {
	path    string
	timeout time.Duration
}

// New returns a Helper that runs the binary at path.
func New(path string, timeout time.Duration) *Helper {
	return &Helper{path: path, timeout: timeout}
}

// Locate finds the helper binary: the override first, then beside this
// executable, then on PATH.
func Locate() (string, error) {
	if override := os.Getenv(helperEnvVar); override != "" {
		if _, err := os.Stat(override); err != nil {
			return "", fmt.Errorf("%s points at %s, which is not usable: %w", helperEnvVar, override, err)
		}
		return override, nil
	}

	var tried []string
	if self, err := os.Executable(); err == nil {
		beside := filepath.Join(filepath.Dir(self), helperName)
		if _, err := os.Stat(beside); err == nil {
			return beside, nil
		}
		tried = append(tried, beside)
	}

	if onPath, err := exec.LookPath(helperName); err == nil {
		return onPath, nil
	}
	tried = append(tried, "PATH")

	return "", fmt.Errorf("cannot find %s (looked in: %s). Build it with `make install`, or set %s",
		helperName, strings.Join(tried, ", "), helperEnvVar)
}

// Call runs one operation. args is marshalled into the request; out, when not
// nil, receives the response data.
func (h *Helper) Call(ctx context.Context, op string, args any, out any) error {
	payload, err := json.Marshal(request{Op: op, Args: args})
	if err != nil {
		return fmt.Errorf("%s: encoding request: %w", op, err)
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, h.path)
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Killing only the helper is not enough. Because stdout is a Writer rather
	// than a file, Wait blocks until every process holding the pipe closes it,
	// so a surviving grandchild keeps the call hanging for as long as it lives.
	// The helper gets its own process group, the whole group is signalled, and
	// WaitDelay stops Wait from waiting on the pipe regardless.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = time.Second

	runErr := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s: timed out after %s", op, h.timeout)
	} else if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", op, ctx.Err())
	}

	// A helper that failed to start or died still gets its response parsed
	// first: it reports refusals through stdout and exits non-zero.
	if parsed, err := decode(stdout.Bytes()); err == nil {
		return parsed.result(op, out)
	} else if runErr != nil {
		return fmt.Errorf("%s: helper failed: %w%s", op, runErr, describe(stderr.String()))
	} else {
		return fmt.Errorf("%s: %w%s", op, err, describe(stderr.String()))
	}
}

func decode(stdout []byte) (response, error) {
	if len(bytes.TrimSpace(stdout)) == 0 {
		return response{}, errors.New("helper returned an unreadable response: it wrote nothing")
	}

	var parsed response
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		return response{}, fmt.Errorf("helper returned an unreadable response: %w", err)
	}

	return parsed, nil
}

func (r response) result(op string, out any) error {
	if !r.OK {
		if r.Error == nil {
			return fmt.Errorf("%s: helper reported failure without a reason", op)
		}
		return r.Error
	}

	if out == nil || len(r.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.Data, out); err != nil {
		return fmt.Errorf("%s: unreadable response data: %w", op, err)
	}

	return nil
}

func describe(stderr string) string {
	if trimmed := strings.TrimSpace(stderr); trimmed != "" {
		return ": " + trimmed
	}

	return ""
}
