//go:build !windows

package aihandoff

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionRunsInEmptyTempDir(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "inspect")
	startDir := t.TempDir()

	var stdout bytes.Buffer
	session := helperSession("prompt")
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	if err := session.Run(); err != nil {
		t.Fatalf("Session.Run() error = %v", err)
	}
	output := stdout.String()
	start := strings.Index(output, "{")
	end := strings.Index(output[start:], "}")
	if start < 0 || end < 0 {
		t.Fatal("helper output missing inspection data")
	}
	var result struct {
		Dir     string
		Entries []string
		Mode    os.FileMode
	}
	if err := json.Unmarshal([]byte(output[start:start+end+1]), &result); err != nil {
		t.Fatal("decode helper output")
	}
	if result.Dir == startDir || !strings.HasPrefix(filepath.Base(result.Dir), "glabby-ai-") {
		t.Fatal("helper did not run in a fresh glabby-ai-* directory")
	}
	if len(result.Entries) != 0 {
		t.Fatalf("temporary working directory was not empty: %v", result.Entries)
	}
	if result.Mode.Perm() != 0o700 {
		t.Fatalf("temporary working directory mode = %04o, want 0700", result.Mode.Perm())
	}
	if _, err := os.Stat(result.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary working directory still exists after Run: stat error = %v", err)
	}

	inStartDir := (Command{Path: os.Args[0], Args: []string{"-test.run=^TestSessionHelperProcess$", "--", "{prompt}"}, InStartDir: true}).Session("prompt", startDir)
	inStartDir.SetStdin(strings.NewReader("\n"))
	stdout.Reset()
	inStartDir.SetStdout(&stdout)
	if err := inStartDir.Run(); err != nil {
		t.Fatalf("Session.Run() in start directory failed: %v", err)
	}
	if !strings.Contains(stdout.String(), startDir) {
		t.Fatalf("InStartDir session did not run in start directory %q", startDir)
	}
}

func TestSessionStatusKilled(t *testing.T) {
	var stdout bytes.Buffer
	session := (Command{
		Path: "/bin/sh",
		Args: []string{"-c", "kill -KILL $$"},
	}).Session("prompt", t.TempDir())
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	err := session.Run()
	if err == nil || Status(err) != "signal: killed" {
		t.Fatalf("Session.Run() error = %v with status %q, want signal: killed", err, Status(err))
	}
	if !strings.Contains(stdout.String(), "[ai tool exited: signal: killed]") {
		t.Fatal("exit line did not report killed status")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("Session.Run() error %T, want *exec.ExitError", err)
	}
	if exitErr.ExitCode() != -1 {
		t.Fatalf("killed process exit code = %d, want signal termination", exitErr.ExitCode())
	}
}

// fileWriter wraps a file the way the program output wrapper does: the
// session must hand the child the file itself, or the tool sees a pipe and
// leaves interactive mode (#221).
type fileWriter struct{ f *os.File }

func (w fileWriter) Write(p []byte) (int, error) { return w.f.Write(p) }
func (w fileWriter) File() *os.File              { return w.f }

func TestSessionGivesTheChildTheFileBehindAWrapper(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "stdio")
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()

	var stderr bytes.Buffer
	session := helperSession("prompt")
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(fileWriter{out})
	session.SetStderr(&stderr)
	if err := session.Run(); err != nil {
		t.Fatalf("Session.Run() error = %v", err)
	}
	if got := strings.TrimSpace(stderr.String()); got != "stdout=file" {
		t.Fatalf("child stdout = %q, want the wrapped file", got)
	}
}

func TestSessionPipesAPlainWriter(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "stdio")
	var stdout, stderr bytes.Buffer
	session := helperSession("prompt")
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	session.SetStderr(&stderr)
	if err := session.Run(); err != nil {
		t.Fatalf("Session.Run() error = %v", err)
	}
	if got := strings.TrimSpace(stderr.String()); got != "stdout=pipe" {
		t.Fatalf("child stdout = %q, want a pipe for a plain writer", got)
	}
}
