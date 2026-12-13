//go:build unix

package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A signal to the foreground process group (^C, a closed terminal, kill) must
// not leave the netrc, and so the token, in the temp directory.
func TestInstallPipFormRemovesNetrcOnSignal(t *testing.T) {
	forms, err := Package("gitlab.corp:8443", pkg("pypi", "acme-tool", "1.2.3"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sh := range shells(t) {
		for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM} {
			if path := runUntilSignal(t, sh, forms[0].Text, sig); exists(path) {
				t.Errorf("%s: netrc still there after %v", sh, sig)
			}
		}
	}
}

// runUntilSignal runs the form with a pip that sleeps, signals the process
// group once pip runs and returns the netrc path once the shells are gone.
func runUntilSignal(t *testing.T, sh, text string, sig syscall.Signal) string {
	t.Helper()
	bin := t.TempDir()
	ready := filepath.Join(bin, "ready")
	writeScript(t, filepath.Join(bin, "pip"), "printf '%s' \"$NETRC\" > '"+ready+".tmp'\nmv '"+ready+".tmp' '"+ready+"'\nsleep 30\n")
	args := []string{"-c", text}
	if strings.HasSuffix(sh, "zsh") {
		args = []string{"-f", "-c", text}
	}
	cmd := exec.CommandContext(t.Context(), sh, args...) //nolint:gosec // test shell, fixed arguments
	cmd.Env = []string{"GITLAB_TOKEN=" + shellToken, "HOME=" + t.TempDir(), "TMPDIR=" + bin, "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	path := waitFile(t, ready)
	if !exists(path) {
		t.Fatalf("%s: the netrc %q does not exist while pip runs", sh, path)
	}
	_ = syscall.Kill(-cmd.Process.Pid, sig)
	_ = cmd.Wait()
	// The outer shell may end before the subshell has run its trap.
	for range 100 {
		if !exists(path) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return path
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func waitFile(t *testing.T, p string) string {
	t.Helper()
	for range 500 {
		if b, err := os.ReadFile(p); err == nil {
			return string(b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", p)
	return ""
}
