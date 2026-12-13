package aihandoff

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/app"
)

// Session runs a configured AI tool and waits for the user to return.
type Session struct {
	command Command
	prompt  string
	dir     string
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
}

// Session creates an executable AI handoff session.
func (c Command) Session(prompt, dir string) *Session {
	return &Session{
		command: c,
		prompt:  prompt,
		dir:     dir,
		stdin:   os.Stdin,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
	}
}

// fileBacked is a writer over a file, such as the program's output wrapper.
type fileBacked interface{ File() *os.File }

// direct returns the file behind w when there is one. exec.Cmd connects only
// an *os.File directly; any other writer becomes a pipe, and an interactive
// tool on a pipe falls back to a one-shot, non-interactive mode (#221).
func direct(w io.Writer) io.Writer {
	if fb, ok := w.(fileBacked); ok {
		if f := fb.File(); f != nil {
			return f
		}
	}
	return w
}

// SetStdin sets the session's standard input.
func (s *Session) SetStdin(r io.Reader) { s.stdin = r }

// SetStdout sets the session's standard output.
func (s *Session) SetStdout(w io.Writer) { s.stdout = w }

// SetStderr sets the session's standard error.
func (s *Session) SetStderr(w io.Writer) { s.stderr = w }

// Run executes the configured tool, reports its exit status, and waits for return.
func (s *Session) Run() (retErr error) {
	workDir := s.dir
	if !s.command.InStartDir {
		tempDir, err := os.MkdirTemp("", "glabby-ai-*")
		if err != nil {
			return fmt.Errorf("ai tool working directory: %w", err)
		}
		defer func() {
			if err := os.RemoveAll(tempDir); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("ai tool working directory: remove temporary directory: %w", err))
			}
		}()
		workDir = tempDir
	}

	prompt := strings.ReplaceAll(s.prompt, "\x00", "")
	argv := s.command.Argv(prompt)
	cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...) //nolint:gosec // configured argv is validated and intentionally runs without a shell
	cmd.Env = app.ChildEnv()
	cmd.Dir = workDir
	stdin, stdout, stderr := s.stdin, s.stdout, s.stderr
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	cmd.Stdin = stdin
	cmd.Stdout = direct(stdout)
	cmd.Stderr = direct(stderr)

	runErr := cmd.Run()
	if cmd.Process == nil {
		return runErr
	}

	status := Status(runErr)
	_, writeErr := fmt.Fprintf(stdout, "\n[ai tool exited: %s] press enter to return to glabby", status)
	_, readErr := bufio.NewReader(stdin).ReadString('\n')
	if runErr != nil {
		return runErr
	}
	if writeErr != nil {
		return fmt.Errorf("ai tool exit line: %w", writeErr)
	}
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return fmt.Errorf("ai tool return wait: %w", readErr)
	}
	return nil
}

// Status returns the display status of an AI tool process error.
func Status(err error) string {
	if err == nil {
		return "0"
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if code := exitErr.ExitCode(); code >= 0 {
			return strconv.Itoa(code)
		}
		return exitErr.Error()
	}
	return err.Error()
}

var _ tea.ExecCommand = (*Session)(nil)
