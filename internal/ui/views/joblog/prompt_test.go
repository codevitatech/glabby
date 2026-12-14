package joblog

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestExperimentOffHidesPrompt(t *testing.T) {
	v := newView()
	v.state, v.haveState = model.JobState{ID: v.jobID, Name: v.name, Status: model.StatusFailed}, true
	if hasPromptHint(v.Hints()) {
		t.Fatal("P prompt hint shown while experiment is off")
	}
	nv, _ := v.Update(uitest.Key("P"))
	if nv.(*View).CapturingInput() {
		t.Fatal("P opened a prompt while experiment is off")
	}

	v.deps.Experiments = map[string]bool{"failure-prompt": true}
	if !hasPromptHint(v.Hints()) {
		t.Fatal("P prompt hint missing when experiment is on")
	}
	nv, _ = v.Update(uitest.Key("P"))
	v = nv.(*View)
	if !v.CapturingInput() || !strings.Contains(uitest.Strip(v.View(118, 30)), "prompt for an AI assistant") {
		t.Fatal("P did not open prompt modal when experiment is on")
	}
}

func hasPromptHint(hints []ui.Hint) bool {
	for _, hint := range hints {
		if hint.Key == "P" {
			return true
		}
	}
	return false
}

func TestPromptFromJobLogNoCalls(t *testing.T) {
	fc := &gitlabtest.Fake{}
	d := newDeps(fc)
	d.Experiments = map[string]bool{"failure-prompt": true}
	v := New(d, "g/p", 104, "unit").(*View)
	v.state, v.haveState = model.JobState{ID: 104, Name: "unit", Stage: "test", Status: model.StatusFailed}, true
	v = feed(v, v.state, sectionLog)
	nv, _ := v.Update(uitest.Key("P"))
	v = nv.(*View)
	if !v.CapturingInput() || !strings.Contains(uitest.Strip(v.View(118, 30)), "prompt for an AI assistant") {
		t.Fatal("failed job did not open the preview")
	}
	if calls := fc.CallNames(); len(calls) != 0 {
		t.Fatalf("opening prompt made API calls: %v", calls)
	}
}

func TestPromptCopyToastHasNoText(t *testing.T) {
	writer := &fakeClipboard{}
	d := newDeps(&gitlabtest.Fake{})
	d.Experiments = map[string]bool{"failure-prompt": true}
	d.Clipboard = writer
	v := New(d, "g/p", 104, "unit").(*View)
	v.state, v.haveState = model.JobState{ID: 104, Name: "unit", Status: model.StatusFailed}, true
	log := strings.Replace(sectionLog, "ok  \tpkg\t0.1s", "PRIVATE-TOKEN: headersecret", 1)
	v = feed(v, v.state, log)
	nv, _ := v.Update(uitest.Key("P"))
	v = nv.(*View)
	nv, cmd := v.Update(uitest.Key("y"))
	if cmd == nil {
		t.Fatal("copy returned no command")
	}
	msg, ok := cmd().(ui.ToastMsg)
	if !ok || strings.Contains(msg.Text, "headersecret") || strings.Contains(msg.Text, "PRIVATE-TOKEN") {
		t.Fatalf("copy toast exposed prompt text: %#v", msg)
	}
	if !strings.Contains(writer.text, "[MASKED]") {
		t.Fatalf("clipboard did not receive redacted prompt: %q", writer.text)
	}
	if nv.(*View).CapturingInput() {
		t.Fatal("copy did not close the prompt")
	}
}

type fakeClipboard struct{ text string }

func (f *fakeClipboard) Copy(text string) error {
	f.text = text
	return nil
}

func TestJobLogPromptLoadsCIDefinitionAndChangedFiles(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(_ context.Context, _, path, ref string, _ int64) ([]byte, error) {
			if path != ".gitlab-ci.yml" || ref != fullSHA {
				t.Fatalf("RepositoryFile(%q, %q)", path, ref)
			}
			return []byte("unit:\n  script:\n    - go test ./...\n"), nil
		},
		CommitChangedFilesFn: func(_ context.Context, _, sha string) ([]string, error) {
			if sha != fullSHA {
				t.Fatalf("CommitChangedFiles(%q)", sha)
			}
			return []string{"cmd/glabby/main.go"}, nil
		},
	}
	clip := &fakeClipboard{}
	d := newDeps(fc)
	d.Experiments = map[string]bool{"failure-prompt": true}
	d.Clipboard = clip
	v := New(d, "g/p", 104, "unit").(*View)
	st := model.JobState{ID: 104, Name: "unit", Stage: "test", Status: model.StatusFailed, Ref: "main", SHA: fullSHA}
	v = feed(v, st, sectionLog)

	nv, cmd := v.Update(uitest.Key("P"))
	if cmd == nil {
		t.Fatal("P returned no RepositoryFile command")
	}
	nv, _ = nv.Update(cmd())
	v = nv.(*View)
	v = press(v, "tab", "tab", "tab")
	nv, cmd = v.Update(uitest.Key("space"))
	if cmd == nil {
		t.Fatal("toggling changed files returned no CommitChangedFiles command")
	}
	nv, _ = nv.Update(cmd())
	v = nv.(*View)
	_, copyCmd := v.Update(uitest.Key("y"))
	if copyCmd == nil {
		t.Fatal("copy returned no command")
	}
	_ = copyCmd()
	if !strings.Contains(clip.text, "go test ./...") || !strings.Contains(clip.text, "- cmd/glabby/main.go") {
		t.Fatalf("copied prompt missing CI block or changed files:\n%s", clip.text)
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath", "RepositoryFile", "CommitChangedFiles"}) {
		t.Fatalf("calls = %v", got)
	}
}

func TestJobLogPromptShowsInlineErrorOn500(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(context.Context, string, string, string, int64) ([]byte, error) {
			return nil, &gitlab.HTTPError{StatusCode: 500, Op: "repository file"}
		},
	}
	clip := &fakeClipboard{}
	d := newDeps(fc)
	d.Experiments = map[string]bool{"failure-prompt": true}
	d.Clipboard = clip
	v := New(d, "g/p", 104, "unit").(*View)
	v = feed(v, model.JobState{ID: 104, Name: "unit", Status: model.StatusFailed, SHA: fullSHA}, sectionLog)

	nv, cmd := v.Update(uitest.Key("P"))
	if cmd == nil {
		t.Fatal("expected RepositoryFile command")
	}
	nv, _ = nv.Update(cmd())
	_, copyCmd := nv.Update(uitest.Key("y"))
	_ = copyCmd()
	if !strings.Contains(clip.text, "(could not read .gitlab-ci.yml: repository file: unexpected HTTP status 500)") {
		t.Fatalf("inline 500 message missing:\n%s", clip.text)
	}
}

func TestJobLogAskExecsTool(t *testing.T) {
	for _, withAI := range []bool{true, false} {
		d := newDeps(&gitlabtest.Fake{})
		d.Experiments = map[string]bool{"failure-prompt": true}
		if withAI {
			d.AI = &aihandoff.Command{Path: "/bin/claude", Tool: "claude", Args: []string{"{prompt}"}}
		}
		v := New(d, "g/p", 104, "unit").(*View)
		v.state, v.haveState = model.JobState{ID: 104, Name: "unit", Status: model.StatusFailed}, true
		v = feed(v, v.state, sectionLog)
		nv, _ := v.Update(uitest.Key("P"))
		v = nv.(*View)
		nv, cmd := v.Update(uitest.Key("a"))
		v = nv.(*View)
		if !withAI {
			if cmd != nil || !v.CapturingInput() || strings.Contains(uitest.Strip(v.View(118, 30)), "a ask") {
				t.Fatal("a acted or showed an ask key while ai-handoff is off")
			}
			continue
		}
		if got := askExecMsg(t, cmd); got != "tea.execMsg" {
			t.Fatalf("a message = %s, want tea.execMsg", got)
		}
		if v.CapturingInput() {
			t.Fatal("modal stayed open after a")
		}
	}
}

func askExecMsg(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("a returned no command")
	}
	return reflect.TypeOf(cmd()).String()
}
