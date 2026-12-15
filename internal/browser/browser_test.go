package browser

import (
	"errors"
	"os/exec"
	"reflect"
	"testing"
)

func TestCheckAccepts(t *testing.T) {
	for _, c := range []struct{ raw, host string }{
		{"https://gitlab.com/acme/payments/-/merge_requests/7", "gitlab.com"},
		{"https://GitLab.com/x", "gitlab.com"},
		{"https://git.example:8443/a", "git.example:8443"},
		{"https://gitlab.example.com/a", "https://gitlab.example.com/"},
		{"https://gitlab.example.com/a", " GitLab.Example.com/group "},
	} {
		got, err := Check(c.raw, c.host)
		if err != nil || got != c.raw {
			t.Errorf("Check(%q, %q) = %q, %v", c.raw, c.host, got, err)
		}
	}
}

func TestCheckAcceptsRealGitLabLinks(t *testing.T) {
	for _, raw := range []string{
		"https://gitlab.com/acme/payments/-/merge_requests/12",
		"https://gitlab.com/acme/payments/-/merge_requests/12/diffs#0123456789abcdef0123456789abcdef01234567",
		"https://gitlab.com/my-group/sub.group/my_proj.v2/-/pipelines/99",
		"https://gitlab.com/acme/a%20b/-/blob/main/x%2Fy.go",
		"https://gitlab.com/acme/p/-/jobs?page=2",
		"https://gitlab.com/acme/p/-/issues?sort=created_date",
		"https://gitlab.com/~user/p/-/tree/main@2",
		"https://gitlab.com/x/%24%28id%29", "https://gitlab.com/x?q=%20%2f%2F",
	} {
		if got, err := Check(raw, "gitlab.com"); err != nil || got != raw {
			t.Errorf("Check(%q) = %q, %v", raw, got, err)
		}
	}
}

func TestCheckRefusesEveryMetacharacter(t *testing.T) {
	for _, bad := range []string{
		"$", "(", ")", ";", "'", "&", "!", "*", ",", "[", "]", "{", "}", "`", "|", "\\", "\"", "<", ">", "^",
		"\n", "\r", "\t", " ", "\x00", "\x1b", "é", "\u202e",
	} {
		for _, raw := range []string{"https://gitlab.com/x" + bad + "y", "https://gitlab.com/x?q=" + bad, "https://gitlab.com/x#" + bad} {
			if got, err := Check(raw, "gitlab.com"); err == nil {
				t.Errorf("Check(%q) accepted as %q", raw, got)
			}
		}
	}
	for _, raw := range []string{"https://gitlab.com/%USERPROFILE%", "https://gitlab.com/x?q=%PATH%", "https://gitlab.com/x%", "https://gitlab.com/x?a=%2", "https://gitlab.com/x#%zz", "https://gitlab.com/x%%41", "https://gitlab.com/x'&$(id)", "https://gitlab.com/x;rm", "https://gitlab.com/$(id)", "https://gitlab.com/${IFS}"} {
		if _, err := Check(raw, "gitlab.com"); err == nil {
			t.Errorf("Check(%q) accepted", raw)
		}
	}
}

func TestCheckRejects(t *testing.T) {
	const (
		notHTTPS = "not an https link"
		hidden   = "link has hidden characters"
		unsafe   = "link has unsafe characters"
	)
	for _, c := range []struct{ raw, host, want string }{
		{"http://gitlab.com/x", "gitlab.com", notHTTPS},
		{"javascript:alert(1)", "gitlab.com", notHTTPS},
		{"file:///etc/passwd", "gitlab.com", notHTTPS},
		{"-https://gitlab.com/x", "gitlab.com", notHTTPS},
		{"https://evil.example/x", "gitlab.com", "link is not on gitlab.com"},
		{"https://gitlab.com@evil.example/", "gitlab.com", "link is not on gitlab.com"},
		{"https://u:p@gitlab.com/x", "gitlab.com", "link is not on gitlab.com"},
		{"https://git.example/a", "git.example:8443", "link is not on git.example:8443"},
		{"https://gitlab.com/x\ny", "gitlab.com", hidden},
		{"https://gitlab.com/x\"y", "gitlab.com", unsafe},
		{"https://gitlab.com/x<y", "gitlab.com", unsafe},
		{"https://gitlab.com/x>y", "gitlab.com", unsafe},
		{"https://gitlab.com/x^y", "gitlab.com", unsafe},
		{"https://gitlab.com/x`y", "gitlab.com", unsafe},
		{"https://gitlab.com/x|y", "gitlab.com", unsafe},
		{"https://gitlab.com/x\\y", "gitlab.com", unsafe},
		{"https://gitlab.com/x", "", "link is not on "},
		{"https://gitlab.com/x y", "gitlab.com", hidden},
		{"https://gitlab.com/x\u202ey", "gitlab.com", hidden},
	} {
		got, err := Check(c.raw, c.host)
		if err == nil || err.Error() != c.want || got != "" {
			t.Errorf("Check(%q, %q) = %q, %v; want error %q", c.raw, c.host, got, err, c.want)
		}
	}
}

func TestOpenArgv(t *testing.T) {
	const url = "https://gitlab.com/a"
	for _, c := range []struct {
		goos string
		want []string
	}{
		{"linux", []string{"xdg-open", url}},
		{"freebsd", []string{"xdg-open", url}},
		{"darwin", []string{"open", url}},
		{"windows", []string{"rundll32", "url.dll,FileProtocolHandler", url}},
	} {
		var got []string
		o := Opener{GOOS: c.goos, Run: func(name string, args ...string) error {
			got = append([]string{name}, args...)
			return nil
		}}
		if err := o.Open(url); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, %v; want %v", c.goos, got, err, c.want)
		}
	}
}

func TestOpenOnWSLWithoutXdgOpen(t *testing.T) {
	const url = "https://gitlab.com/g/p/-/merge_requests/7?tab=diffs%2Fx#note_1@a~b"
	found := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, n := range names {
				if n == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", exec.ErrNotFound
		}
	}
	for _, c := range []struct {
		name   string
		wsl    bool
		look   func(string) (string, error)
		system bool // /mnt/c/Windows/System32/rundll32.exe exists
		want   []string
	}{
		{"wsl, xdg-open installed", true, found("xdg-open"), true, []string{"xdg-open", url}},
		{"wsl, no xdg-open", true, found(), true, []string{wslRundll, "url.dll,FileProtocolHandler", url}},
		{"wsl, xdg-open only via relative PATH", true, func(string) (string, error) { return "./xdg-open", exec.ErrDot }, true, []string{wslRundll, "url.dll,FileProtocolHandler", url}},
		{"wsl, other automount root", true, found(), false, []string{"rundll32.exe", "url.dll,FileProtocolHandler", url}},
		{"plain linux, no xdg-open", false, found(), true, []string{"xdg-open", url}},
	} {
		var got []string
		o := Opener{
			GOOS: "linux", WSL: c.wsl, LookPath: c.look,
			Exists: func(path string) bool { return c.system && path == wslRundll },
			Run: func(name string, args ...string) error {
				got = append([]string{name}, args...)
				return nil
			},
		}
		if _, err := Check(url, "gitlab.com"); err != nil {
			t.Fatalf("fixture must pass Check: %v", err)
		}
		if err := o.Open(url); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, %v; want %v", c.name, got, err, c.want)
		}
	}
}

func TestOnWSL(t *testing.T) {
	read := func(s string, err error) func(string) ([]byte, error) {
		return func(path string) ([]byte, error) {
			if path != kernelRelease {
				t.Fatalf("read %q", path)
			}
			return []byte(s), err
		}
	}
	for _, c := range []struct {
		kernel string
		err    error
		want   bool
	}{
		{"6.18.58.1-microsoft-standard-WSL2\n", nil, true},
		{"4.4.0-19041-Microsoft\n", nil, true},
		{"6.8.0-45-generic\n", nil, false},
		{"", errors.New("no proc"), false},
	} {
		if got := onWSL(read(c.kernel, c.err)); got != c.want {
			t.Errorf("%q: got %v, want %v", c.kernel, got, c.want)
		}
	}
}
