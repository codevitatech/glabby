package xdg

import (
	"os"
	"path/filepath"
	"testing"
)

// Relative values must not create anything in the working directory.
func TestQAStateConfigHomeRelativeIgnored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cwd := t.TempDir()
	t.Chdir(cwd)
	for _, v := range []string{".", "./x", "x", ""} {
		t.Setenv("XDG_STATE_HOME", v)
		t.Setenv("XDG_CONFIG_HOME", v)
		s, err := StateHome()
		if err != nil || s != filepath.Join(home, ".local", "state") {
			t.Errorf("StateHome(%q) = %q, %v", v, s, err)
		}
		c, err := ConfigHome()
		if err != nil || c != filepath.Join(home, ".config") {
			t.Errorf("ConfigHome(%q) = %q, %v", v, c, err)
		}
	}
	abs := filepath.Join(home, "abs")
	t.Setenv("XDG_STATE_HOME", abs)
	if s, _ := StateHome(); s != abs {
		t.Errorf("absolute ignored: %q", s)
	}
	if ents, _ := os.ReadDir(cwd); len(ents) != 0 {
		t.Errorf("cwd polluted: %v", ents)
	}
}
