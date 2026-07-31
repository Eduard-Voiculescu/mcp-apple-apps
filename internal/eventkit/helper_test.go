package eventkit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stubHelper writes an executable standing in for the Swift helper. The body is
// a shell script, so tests can exercise the real process protocol without a
// Swift toolchain.
func stubHelper(t *testing.T, body string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "stub-helper")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("writing stub helper: %v", err)
	}

	return path
}

func TestCallSendsTheRequestAsJSON(t *testing.T) {
	// The stub echoes whatever it read back inside a successful response.
	helper := New(stubHelper(t, `printf '{"ok":true,"data":%s}' "$(cat)"`), 10*time.Second)

	var got struct {
		Op   string `json:"op"`
		Args struct {
			Name     string `json:"name"`
			ListName string `json:"list_name"`
		} `json:"args"`
	}
	err := helper.Call(context.Background(), "create_reminder", map[string]any{
		"name":      "Call the doctor",
		"list_name": "Work",
	}, &got)
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}

	if got.Op != "create_reminder" {
		t.Errorf("op = %q, want %q", got.Op, "create_reminder")
	}
	if got.Args.Name != "Call the doctor" || got.Args.ListName != "Work" {
		t.Errorf("args = %+v, want the name and list passed through", got.Args)
	}
}

func TestCallDecodesData(t *testing.T) {
	helper := New(stubHelper(t, `printf '{"ok":true,"data":{"id":"ABC","name":"whatever"}}'`), 10*time.Second)

	var got struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := helper.Call(context.Background(), "create_reminder", nil, &got); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if got.ID != "ABC" || got.Name != "whatever" {
		t.Errorf("data = %+v, want it decoded into the caller's type", got)
	}
}

func TestCallWithoutOutputIgnoresData(t *testing.T) {
	helper := New(stubHelper(t, `printf '{"ok":true}'`), 10*time.Second)

	if err := helper.Call(context.Background(), "delete_reminder", map[string]any{"id": "ABC"}, nil); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
}

func TestCallTurnsFailureIntoTypedError(t *testing.T) {
	// printf would eat backslash escapes, so the canned JSON avoids them.
	helper := New(stubHelper(t, `printf '{"ok":false,"error":{"kind":"list_not_found","message":"no list named Nope"}}'`), 10*time.Second)

	err := helper.Call(context.Background(), "create_reminder", nil, nil)
	if err == nil {
		t.Fatal("Call returned no error for a failed response")
	}

	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("error is %T, want *eventkit.Error", err)
	}
	if failure.Kind != KindListNotFound {
		t.Errorf("kind = %q, want %q", failure.Kind, KindListNotFound)
	}
	if !strings.Contains(failure.Error(), "Nope") {
		t.Errorf("error = %q, want it to carry the helper's message", failure)
	}
}

func TestCallRewritesDeniedPermission(t *testing.T) {
	helper := New(stubHelper(t, `printf '{"ok":false,"error":{"kind":"permission_denied","message":"access denied"}}'`), 10*time.Second)

	err := helper.Call(context.Background(), "list_lists", nil, nil)
	if err == nil {
		t.Fatal("Call returned no error")
	}
	for _, want := range []string{"Privacy & Security", "Reminders"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to mention %q", err, want)
		}
	}
}

func TestCallReportsCrashWithStderr(t *testing.T) {
	helper := New(stubHelper(t, `echo "dyld: Library not loaded" >&2; exit 3`), 10*time.Second)

	err := helper.Call(context.Background(), "list_lists", nil, nil)
	if err == nil {
		t.Fatal("Call returned no error for a helper that exited non-zero")
	}
	if !strings.Contains(err.Error(), "Library not loaded") {
		t.Errorf("error = %q, want it to carry the helper's stderr", err)
	}
}

func TestCallReportsUnreadableOutput(t *testing.T) {
	helper := New(stubHelper(t, `printf 'this is not json'`), 10*time.Second)

	err := helper.Call(context.Background(), "list_lists", nil, nil)
	if err == nil {
		t.Fatal("Call returned no error for unreadable output")
	}
	if !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("error = %q, want it to say the response was unreadable", err)
	}
}

func TestCallTimesOutAndKillsTheHelper(t *testing.T) {
	helper := New(stubHelper(t, `sleep 30`), 300*time.Millisecond)

	start := time.Now()
	err := helper.Call(context.Background(), "list_lists", nil, nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("Call returned no error after the timeout elapsed")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("error = %q, want it to say the call timed out", err)
	}
	if elapsed > 5*time.Second {
		t.Errorf("Call took %s, want it killed near the 300ms timeout", elapsed)
	}
}

func TestCallReportsAMissingHelper(t *testing.T) {
	helper := New(filepath.Join(t.TempDir(), "not-there"), 10*time.Second)

	err := helper.Call(context.Background(), "list_lists", nil, nil)
	if err == nil {
		t.Fatal("Call returned no error for a missing helper binary")
	}
	if !strings.Contains(err.Error(), "not-there") {
		t.Errorf("error = %q, want it to name the path that failed", err)
	}
}

func TestLocatePrefersTheEnvironment(t *testing.T) {
	path := stubHelper(t, `printf '{"ok":true}'`)
	t.Setenv(helperEnvVar, path)

	got, err := Locate()
	if err != nil {
		t.Fatalf("Locate returned error: %v", err)
	}
	if got != path {
		t.Errorf("Locate() = %q, want %q", got, path)
	}
}

func TestLocateRejectsAnEnvironmentPathThatIsNotThere(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	t.Setenv(helperEnvVar, missing)

	_, err := Locate()
	if err == nil {
		t.Fatal("Locate accepted a path that does not exist")
	}
	if !strings.Contains(err.Error(), helperEnvVar) {
		t.Errorf("error = %q, want it to name %s", err, helperEnvVar)
	}
}

func TestRequestCarriesNoNewlines(t *testing.T) {
	// The helper reads one request off stdin, so the encoding must be compact
	// rather than indented across lines.
	helper := New(stubHelper(t, `printf '{"ok":true,"data":{"newlines":%s}}' "$(cat | wc -l | tr -d ' ')"`), 10*time.Second)

	var got struct {
		Newlines json.Number `json:"newlines"`
	}
	if err := helper.Call(context.Background(), "list_lists", map[string]any{"a": 1, "b": 2}, &got); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if got.Newlines.String() != "0" {
		t.Errorf("request contained %s newlines, want none", got.Newlines)
	}
}
