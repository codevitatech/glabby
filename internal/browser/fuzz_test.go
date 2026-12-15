package browser

import (
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/config"
)

// FuzzCheck: a link that Check accepts is plain ASCII from the allowed set, on
// the host, and holds no shell or PowerShell metacharacter.
func FuzzCheck(f *testing.F) {
	for _, s := range []string{
		"https://gitlab.com/acme/p/-/merge_requests/12/diffs#0123456789abcdef0123456789abcdef01234567",
		"https://gitlab.com/x'&$(id)", "https://gitlab.com/x;y", "https://gitlab.com/x`id`",
		"https://GitLab.com/a%20b?page=2", "https://gitlab.com@evil/", "-https://gitlab.com/", "https://gitlab.com/\u202e",
		"https://gitlab.com/x\ny", "https://gitlab.com/${IFS}", "https://gitlab.com/%24%28id%29",
	} {
		f.Add(s, "gitlab.com")
	}
	f.Fuzz(func(t *testing.T, raw, host string) {
		checkAccepted(t, raw, host)
	})
}

func checkAccepted(t *testing.T, raw, host string) {
	t.Helper()
	got, err := Check(raw, host)
	if err != nil {
		if got != "" {
			t.Fatalf("error with a result %q", got)
		}
		return
	}
	if got != raw || !strings.HasPrefix(strings.ToLower(got), "https://") {
		t.Fatalf("accepted %q as %q", raw, got)
	}
	rest := got[len("https://"):]
	hostPart := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		hostPart = rest[:i]
	}
	if hostPart == "" || strings.Contains(hostPart, "@") {
		t.Fatalf("bad host in %q", got)
	}
	if want := config.NormalizeHost(host); !strings.EqualFold(hostPart, want) {
		t.Fatalf("host %q is not %q", hostPart, want)
	}
	if !onlyAllowedBytes(got) {
		t.Fatalf("%q holds a byte outside the allowlist or a bare percent sign", got)
	}
	if strings.ContainsAny(got, "$();'&!*,[]{}`|\\\"<>^ \t\r\n") {
		t.Fatalf("%q holds a metacharacter", got)
	}
}
