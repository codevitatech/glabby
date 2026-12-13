//go:build unix

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/cli"
	"gitlab.com/codevita-solutions/glabby/internal/config"
)

// A path chosen by the user (--config) may hold newlines or escape sequences;
// the text of the read error and SafeErrorText must escape them onto one line.
func TestConfigReadErrorPathIsCleaned(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a\nFAKE\x1b]0;PWNED\x07\x1b[2Jb")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Skipf("no such directory name: %v", err)
	}
	p := filepath.Join(dir, "sub")
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := config.LoadLenient(p)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, got := range []string{err.Error(), cli.SafeErrorText(err)} {
		if strings.ContainsAny(got, "\n\r\x1b\x07") || !strings.HasPrefix(got, "read config: not a regular file (") {
			t.Fatalf("got = %q", got)
		}
		if !strings.Contains(got, `\nFAKE`) {
			t.Fatalf("newline was not escaped: %q", got)
		}
	}
}
