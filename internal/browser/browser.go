// Package browser opens a link from a GitLab answer in the system browser.
//
// The link is attacker-influenced, so callers run it through Check first and
// then Opener.Open. When either fails, copy the URL with internal/ui/clipboard
// and toast "copied link: <reason>"; on success toast "opened in the browser".
// No shell is involved: the URL is always the last argv element.
package browser

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"

	"gitlab.com/codevita-solutions/glabby/internal/app"
	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

// waitLimit is how long Default's Run waits for the helper before returning;
// the browser may keep running, so a timeout is not an error.
const waitLimit = 5 * time.Second

// allowedURLBytes is every byte a checked link may hold. The link reaches
// xdg-open, which on WSL may hand it to wslview and a PowerShell command
// string, or (WSL without xdg-open) rundll32.exe through interop, which
// builds a Windows command line; so shell and PowerShell metacharacters ($ ( ) ; ' & ! * , [ ] { }
// backtick, |, quotes, backslash) are refused rather than escaped. "~" stays:
// it is only special at the start of a word and a link starts with "https:".
// Links that need more (a query with "&", non-ASCII paths) are copied instead.
const allowedURLBytes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._~:/?#@%=+-"

// Check returns raw only when it is a plain https link on host (normalised
// like the context's host, compared case-insensitively, port included), made
// only of allowedURLBytes, without user info, control characters, spaces or
// hidden characters.
func Check(raw, host string) (string, error) {
	if strings.HasPrefix(raw, "-") {
		return "", errors.New("not an https link")
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) || textsafe.Hidden(r) {
			return "", errors.New("link has hidden characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("not an https link")
	}
	if !onlyAllowedBytes(raw) {
		return "", errors.New("link has unsafe characters")
	}
	want := config.NormalizeHost(host)
	if u.User != nil || want == "" || !strings.EqualFold(u.Host, want) {
		return "", errors.New("link is not on " + want)
	}
	return raw, nil
}

// kernelRelease is where a WSL kernel names itself ("...-microsoft-standard-WSL2").
const kernelRelease = "/proc/sys/kernel/osrelease"

// wslRundll is Windows' URL handler where WSL mounts it by default. It is used
// before any PATH lookup, so the common case does not depend on PATH.
const wslRundll = "/mnt/c/Windows/System32/rundll32.exe"

// Opener starts the OS URL handler. Run, GOOS, WSL, LookPath and Exists are
// injectable for tests.
type Opener struct {
	Run      func(name string, args ...string) error
	GOOS     string
	WSL      bool                         // Linux runs on a WSL kernel
	LookPath func(string) (string, error) // nil means exec.LookPath
	Exists   func(string) bool            // nil means os.Stat succeeds
}

// Open passes url, already checked with Check, to the OS handler.
func (o Opener) Open(url string) error {
	switch o.GOOS {
	case "darwin":
		return o.Run("open", url)
	case "windows":
		return o.Run("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		// WSL often has neither xdg-open nor wslview; Windows' own handler is
		// reachable through interop. rundll32 starts no shell, and Check has
		// already refused every cmd.exe and PowerShell metacharacter.
		if o.WSL && !o.has("xdg-open") {
			name := "rundll32.exe" // another automount root: Windows PATH, if appended
			if o.exists(wslRundll) {
				name = wslRundll
			}
			return o.Run(name, "url.dll,FileProtocolHandler", url)
		}
		return o.Run("xdg-open", url)
	}
}

func (o Opener) exists(path string) bool {
	if o.Exists != nil {
		return o.Exists(path)
	}
	_, err := os.Stat(path)
	return err == nil
}

// has reports name on PATH. A hit through a relative PATH entry (exec.ErrDot)
// counts as absent.
func (o Opener) has(name string) bool {
	look := o.LookPath
	if look == nil {
		look = exec.LookPath
	}
	_, err := look(name)
	return err == nil
}

// onWSL reports a WSL kernel. It never looks at a user variable: WSL_DISTRO_NAME
// can be set by anyone, the kernel string cannot.
func onWSL(readFile func(string) ([]byte, error)) bool {
	data, err := readFile(kernelRelease)
	return err == nil && strings.Contains(strings.ToLower(string(data)), "microsoft")
}

// Default runs the handler with os/exec for the current OS. The child gets
// app.ChildEnv (no GitLab token). The caller waits at most five seconds.
func Default() Opener {
	return Opener{Run: execRun, GOOS: runtime.GOOS, WSL: runtime.GOOS == "linux" && onWSL(os.ReadFile)}
}

func execRun(name string, args ...string) error {
	cmd := exec.CommandContext(context.Background(), name, args...) //nolint:gosec // fixed helper name, checked URL as one argv element, no shell
	cmd.Env = app.ChildEnv()
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(waitLimit):
		return nil
	}
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// onlyAllowedBytes reports whether s uses only allowedURLBytes and every "%"
// starts a percent-escape (cmd.exe would expand %VAR%).
func onlyAllowedBytes(s string) bool {
	for i := range len(s) {
		if !strings.ContainsRune(allowedURLBytes, rune(s[i])) {
			return false
		}
		if s[i] == '%' && (i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2])) {
			return false
		}
	}
	return true
}
