package promptmodal

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func askModal(tool string, inStart bool) *Model {
	return askModalWith(prompt.Input{JobName: "unit", SectionLines: []string{"compile error"}}, tool, inStart)
}

func askModalWith(input prompt.Input, tool string, inStart bool) *Model {
	m := New(input, 0)
	if tool != "" {
		m.deps.AI = &aihandoff.Command{Path: "/bin/" + tool, Tool: tool, Args: []string{"{prompt}"}, InStartDir: inStart}
	}
	return m
}

func TestPromptModalAskKeyOnlyWithTool(t *testing.T) {
	m := askModal("", false)
	if out := uitest.Strip(m.View(118, 30)); !strings.Contains(out, "y copy  tab toggle section  esc close") || strings.Contains(out, "a ask") {
		t.Fatalf("key row without tool:\n%s", out)
	}
	if got := m.HandleKey(uitest.Key("a")); got != NoAction {
		t.Fatalf("a without tool = %v, want NoAction", got)
	}

	m = askModal("claude", false)
	if out := uitest.Strip(m.View(118, 30)); !strings.Contains(out, "y copy  a ask claude  tab toggle section  esc close") {
		t.Fatalf("key row with tool:\n%s", out)
	}
	if got := m.HandleKey(uitest.Key("a")); got != Ask {
		t.Fatalf("a with tool = %v, want Ask", got)
	}
}

func TestAskStartsSessionAndCloses(t *testing.T) {
	m := askModal("claude", false)
	closed, cmd := m.StepKey(uitest.Key("a"))
	if !closed || cmd == nil {
		t.Fatalf("StepKey(a) = closed %v, cmd nil %v; want closed with an exec command", closed, cmd == nil)
	}
	if got := reflect.TypeOf(cmd()).String(); got != "tea.execMsg" {
		t.Fatalf("command message type = %s, want tea.execMsg", got)
	}
}

func TestAskTooLargeKeepsModal(t *testing.T) {
	m := askModalWith(prompt.Input{Project: strings.Repeat("group sub ", 30<<10), JobName: "unit", SectionLines: []string{"compile error"}}, "claude", false)
	closed, cmd := m.StepKey(uitest.Key("a"))
	if closed {
		t.Fatal("modal closed on an over-limit prompt")
	}
	if cmd == nil {
		t.Fatal("no toast command")
	}
	msg, ok := cmd().(ui.ToastMsg)
	if !ok || msg.Text != "prompt too large to send; y copies it" {
		t.Fatalf("toast = %#v", msg)
	}
	if m.HandleKey(uitest.Key("y")) != Copy {
		t.Fatal("y no longer copies after a refused send")
	}
}

func TestAskReturnToasts(t *testing.T) {
	if msg := ReturnMsg(nil); msg != nil {
		t.Fatalf("ReturnMsg(nil) = %#v, want nil", msg)
	}
	exitErr := exec.CommandContext(context.Background(), "sh", "-c", "exit 3").Run()
	var ee *exec.ExitError
	if !errors.As(exitErr, &ee) {
		t.Skipf("no sh to produce an exit status: %v", exitErr)
	}
	if msg, _ := ReturnMsg(exitErr).(ui.ToastMsg); msg.Text != "ai tool exited: 3" {
		t.Fatalf("exit 3 toast = %q", msg.Text)
	}
	if msg, _ := ReturnMsg(errors.New("fork/exec x: no such file")).(ui.ToastMsg); !strings.Contains(msg.Text, "no such file") || strings.HasPrefix(msg.Text, "ai tool exited") {
		t.Fatalf("start failure toast = %q", msg.Text)
	}
}

func TestAskHelpLine(t *testing.T) {
	m := askModal("claude", false)
	m.HandleKey(uitest.Key("?"))
	out := uitest.Strip(m.View(118, 30))
	if !strings.Contains(out, "a hands this text to claude in a new empty folder; if claude uses a remote model, the text") || !strings.Contains(out, "leaves this machine.") {
		t.Fatalf("help line missing:\n%s", out)
	}

	getwd = func() (string, error) { return "/work/proj", nil }
	t.Cleanup(func() { getwd = os.Getwd })
	m = askModal("claude", true)
	m.HandleKey(uitest.Key("?"))
	if out := uitest.Strip(m.View(118, 30)); !strings.Contains(out, "a hands this text to claude in /work/proj;") {
		t.Fatalf("start-dir help line missing:\n%s", out)
	}
	uitest.AssertFits(t, m.View(60, 20), 60, 20)
}

// A start directory that is gone must not block the default mode, which runs
// the tool in a new empty folder and never uses it.
func TestAskIgnoresStartDirUnlessInStartDir(t *testing.T) {
	getwd = func() (string, error) { return "", errors.New("getwd: no such file or directory") }
	t.Cleanup(func() { getwd = os.Getwd })
	if _, started := askModal("claude", false).ask(); !started {
		t.Fatal("ask refused in the temp-folder mode because the start directory is gone")
	}
	if _, started := askModal("claude", true).ask(); started {
		t.Fatal("ask started in the start-dir mode although the start directory is gone")
	}
}
