package aihandoff

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/config"
)

func TestParseValid(t *testing.T) {
	lookPath := func(path string) (string, error) {
		switch path {
		case "claude":
			return "/usr/bin/claude", nil
		case "claude.exe":
			return `C:\bin\claude.exe`, nil
		case "kiro-cli":
			return "/usr/local/bin/kiro-cli", nil
		default:
			return "", errors.New("not found")
		}
	}

	got, err := Parse(config.AIConfig{Command: []string{"claude", "{prompt}"}}, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "/usr/bin/claude" || got.Tool != "claude" {
		t.Fatalf("got Path=%q Tool=%q", got.Path, got.Tool)
	}
	if argv := got.Argv("hi"); !reflect.DeepEqual(argv, []string{"/usr/bin/claude", "hi"}) {
		t.Fatalf("Argv = %#v", argv)
	}

	got, err = Parse(config.AIConfig{Command: []string{"kiro-cli", "chat", "{prompt}"}}, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	if argv := got.Argv("x"); !reflect.DeepEqual(argv, []string{"/usr/local/bin/kiro-cli", "chat", "x"}) {
		t.Fatalf("Argv = %#v", argv)
	}

	got, err = Parse(config.AIConfig{Command: []string{"claude.exe", "{prompt}"}}, lookPath)
	if err != nil || got.Tool != "claude" {
		t.Fatalf("Parse .exe = %+v, %v", got, err)
	}
}

func TestParseRejects(t *testing.T) {
	lookPath := func(string) (string, error) {
		return "", errors.New("missing")
	}
	tests := []struct {
		name string
		argv []string
		want string
	}{
		{name: "nil", want: "ai.command is empty"},
		{name: "empty", argv: []string{}, want: "ai.command is empty"},
		{name: "no prompt", argv: []string{"claude"}, want: `ai.command needs exactly one "{prompt}" element`},
		{name: "repeated prompt", argv: []string{"claude", "{prompt}", "{prompt}"}, want: `ai.command needs exactly one "{prompt}" element`},
		{name: "embedded prompt", argv: []string{"claude", "--p={prompt}"}, want: `ai.command needs exactly one "{prompt}" element`},
		{name: "missing command", argv: []string{"claude", "{prompt}"}, want: "ai.command: claude not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(config.AIConfig{Command: tt.argv}, lookPath)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Parse error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseRefusesPermissiveFlags(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		flag string
	}{
		{name: "dangerously skip", argv: []string{"claude", "--dangerously-skip-permissions", "{prompt}"}, flag: "--dangerously-skip-permissions"},
		{name: "dangerously skip attached", argv: []string{"claude", "--dangerously-skip-permissions=true", "{prompt}"}, flag: "--dangerously-skip-permissions"},
		{name: "allow dangerously skip", argv: []string{"claude", "--allow-dangerously-skip-permissions", "{prompt}"}, flag: "--allow-dangerously-skip-permissions"},
		{name: "permission equals", argv: []string{"claude", "--permission-mode=bypassPermissions", "{prompt}"}, flag: "--permission-mode"},
		{name: "permission edits", argv: []string{"claude", "--permission-mode", "acceptEdits", "{prompt}"}, flag: "--permission-mode"},
		{name: "approval value", argv: []string{"gemini", "--approval-mode", "yolo", "-i", "{prompt}"}, flag: "--approval-mode"},
		{name: "approval attached", argv: []string{"gemini", "--approval-mode=auto_edit", "{prompt}"}, flag: "--approval-mode"},
		{name: "mode value", argv: []string{"agy", "--mode", "auto", "-i", "{prompt}"}, flag: "--mode"},
		{name: "mode attached", argv: []string{"agy", "--mode=accept-edits", "{prompt}"}, flag: "--mode"},
		{name: "trust tools", argv: []string{"kiro-cli", "chat", "--trust-all-tools", "{prompt}"}, flag: "--trust-all-tools"},
		{name: "yolo", argv: []string{"claude", "--yolo", "{prompt}"}, flag: "--yolo"},
		{name: "yes", argv: []string{"gemini", "-y", "-i", "{prompt}"}, flag: "-y"},
		{name: "cluster yes interactive", argv: []string{"gemini", "-yi", "{prompt}"}, flag: "-y"},
		{name: "cluster interactive yes", argv: []string{"gemini", "-iy", "{prompt}"}, flag: "-y"},
	}
	lookPath := func(path string) (string, error) { return "/usr/bin/" + path, nil }
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(config.AIConfig{Command: tt.argv}, lookPath)
			want := "ai.command: " + tt.flag + " lets the tool act without asking; remove it"
			if err == nil || err.Error() != want {
				t.Fatalf("Parse error = %v, want %q", err, want)
			}
		})
	}

	for _, argv := range [][]string{
		{"claude", "--permission-mode", "plan", "{prompt}"},
		{"agy", "--mode", "plan", "-i", "{prompt}"},
	} {
		if _, err := Parse(config.AIConfig{Command: argv}, lookPath); err != nil {
			t.Errorf("Parse(%q) = %v", argv, err)
		}
	}
}

func TestParseWorkdir(t *testing.T) {
	lookPath := func(path string) (string, error) { return "/usr/bin/" + path, nil }
	for _, tt := range []struct {
		workdir string
		want    bool
		err     string
	}{
		{workdir: ""},
		{workdir: "start", want: true},
		{workdir: "home", err: `ai.workdir must be empty or "start"`},
	} {
		got, err := Parse(config.AIConfig{Command: []string{"claude", "{prompt}"}, Workdir: tt.workdir}, lookPath)
		if tt.err != "" {
			if err == nil || err.Error() != tt.err {
				t.Errorf("Parse workdir %q error = %v, want %q", tt.workdir, err, tt.err)
			}
			continue
		}
		if err != nil || got.InStartDir != tt.want {
			t.Errorf("Parse workdir %q = %+v, %v", tt.workdir, got, err)
		}
	}
}

func TestParseResolvesRelativePath(t *testing.T) {
	lookPath := func(string) (string, error) { return "./bin/tool", nil }
	got, err := Parse(config.AIConfig{Command: []string{"tool", "{prompt}"}}, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("./bin/tool")
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != want {
		t.Fatalf("Path = %q, want absolute path %q", got.Path, want)
	}
}

func TestToolNameIsSafe(t *testing.T) {
	lookPath := func(string) (string, error) { return "/usr/bin/claude", nil }
	got, err := Parse(config.AIConfig{Command: []string{"cl\x1b[2Jaude", "{prompt}"}}, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(got.Tool, '\x1b') {
		t.Fatalf("Tool contains ESC: %q", got.Tool)
	}
}
