package aihandoff

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionRunsWithChildEnv(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "inspect")
	t.Setenv("GITLAB_TOKEN", "private-token")
	t.Setenv("GITLAB_HOST", "private-host")

	var stdout, stderr bytes.Buffer
	session := helperSession("prompt with spaces")
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	session.SetStderr(&stderr)
	if err := session.Run(); err != nil {
		t.Fatalf("Session.Run() error = %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, `["prompt with spaces"]`) {
		t.Fatal("helper did not receive prompt as one argument")
	}
	if strings.Contains(output+stderr.String(), "private-token") || strings.Contains(output+stderr.String(), "private-host") {
		t.Fatal("child environment leaked GitLab credentials or host")
	}
	if !strings.HasSuffix(output, "\n[ai tool exited: 0] press enter to return to glabby") {
		t.Fatal("exit line missing or malformed")
	}
	if stderr.Len() != 0 {
		t.Fatal("helper wrote unexpected stderr")
	}
}

func TestSessionNulRemoved(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "inspect")

	var stdout bytes.Buffer
	session := helperSession("a\x00b\x1b[2J")
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	if err := session.Run(); err != nil {
		t.Fatalf("Session.Run() error = %v", err)
	}
	if !strings.Contains(stdout.String(), `["ab\u001b[2J"]`) {
		t.Fatal("helper did not receive the NUL-free prompt intact as one argument")
	}
}

func TestSessionWaitEOF(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "inspect")

	var stdout bytes.Buffer
	session := helperSession("prompt")
	session.SetStdin(strings.NewReader(""))
	session.SetStdout(&stdout)
	if err := session.Run(); err != nil {
		t.Fatalf("Session.Run() with EOF returned error: %v", err)
	}
	if !strings.Contains(stdout.String(), "[ai tool exited: 0]") {
		t.Fatal("exit line missing after stdin EOF")
	}
}

func TestSessionMissingTool(t *testing.T) {
	var stdout bytes.Buffer
	session := (Command{Path: filepath.Join(t.TempDir(), "missing-tool")}).Session("prompt", t.TempDir())
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	if err := session.Run(); err == nil {
		t.Fatal("Session.Run() error = nil, want missing-tool error")
	}
	if stdout.Len() != 0 {
		t.Fatal("missing tool printed an exit line")
	}
}

func TestSessionHelperProcess(_ *testing.T) {
	if os.Getenv("GO_WANT_HELPER") != "1" {
		return
	}

	switch os.Getenv("AI_HELPER_MODE") {
	case "inspect":
		args := os.Args
		for i, arg := range args {
			if arg == "--" {
				args = args[i+1:]
				break
			}
		}
		entries, err := os.ReadDir(".")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		files := make([]string, 0, len(entries))
		for _, entry := range entries {
			files = append(files, entry.Name())
		}
		payload := struct {
			Args    []string
			Dir     string
			Entries []string
			Mode    os.FileMode
			Token   string
			Host    string
		}{
			Args: args, Dir: mustGetwd(), Entries: files, Mode: mustStat(".").Mode(),
			Token: os.Getenv("GITLAB_TOKEN"), Host: os.Getenv("GITLAB_HOST"),
		}
		if err := json.NewEncoder(os.Stdout).Encode(payload); err != nil {
			os.Exit(2)
		}
	case "stdio":
		reportStdout()
	case "exit3":
		os.Exit(3)
	default:
		os.Exit(2)
	}
	os.Exit(0)
}

// reportStdout tells the test whether the helper's stdout is a file or a pipe.
func reportStdout() {
	info, err := os.Stdout.Stat()
	if err != nil {
		os.Exit(2)
	}
	kind := "pipe"
	if info.Mode().IsRegular() {
		kind = "file"
	}
	fmt.Fprintln(os.Stderr, "stdout="+kind)
}

func helperSession(prompt string) *Session {
	return (Command{
		Path: os.Args[0],
		Args: []string{"-test.run=^TestSessionHelperProcess$", "--", "{prompt}"},
	}).Session(prompt, "")
}

func mustGetwd() string {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return dir
}

func mustStat(path string) os.FileInfo {
	info, err := os.Stat(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return info
}

func TestSessionStatus(t *testing.T) {
	t.Setenv("GO_WANT_HELPER", "1")
	t.Setenv("AI_HELPER_MODE", "exit3")

	var stdout bytes.Buffer
	session := helperSession("prompt")
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&stdout)
	err := session.Run()
	if err == nil || Status(err) != "3" {
		t.Fatalf("Session.Run() error = %v with status %q, want exit status 3", err, Status(err))
	}
	if !strings.Contains(stdout.String(), "[ai tool exited: 3]") {
		t.Fatalf("exit line did not report status 3:\n%s", stdout.String())
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("Session.Run() error %T, want *exec.ExitError", err)
	}
}
