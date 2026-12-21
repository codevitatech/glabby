package xdg

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	abs := filepath.Join(home, "abs", "state")
	want := filepath.Join(home, ".local", "state")
	cases := []struct{ name, val, want string }{
		{"absolute", abs, abs},
		{"empty", "", want},
		{"dot", ".", want},
		{"bare", "state", want},
		{"dot slash", "./state", want},
		{"parent", "../x", want},
		{"space", " ", want},
		{"drive relative", "C:state", want},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Dir(func(string) string { return c.val }, "XDG_STATE_HOME", ".local", "state")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("Dir(%q) = %q, want %q", c.val, got, c.want)
			}
		})
	}
}

func TestDirHomeError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME is not used on windows")
	}
	t.Setenv("HOME", "")
	_, err := Dir(func(string) string { return "rel" }, "XDG_STATE_HOME", ".local", "state")
	if err == nil || !strings.Contains(err.Error(), "resolve home dir") {
		t.Fatalf("err = %v, want resolve home dir", err)
	}
}
