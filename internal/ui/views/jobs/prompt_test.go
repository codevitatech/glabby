package jobs

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestExperimentOffHidesPrompt(t *testing.T) {
	fc := &gitlabtest.Fake{
		JobTraceFn: func(context.Context, string, int, int64) ([]byte, int64, error) {
			return []byte("compile error\n"), 14, nil
		},
	}
	v := loaded(newTestView(fc, false), fixtures())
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
	nv, cmd := v.Update(uitest.Key("P"))
	if cmd == nil {
		t.Fatal("P returned no trace command when experiment is on")
	}
	nv, _ = nv.Update(cmd())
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

func TestPromptFromJobsFetchesTraceOnce(t *testing.T) {
	fc := &gitlabtest.Fake{
		JobTraceFn: func(_ context.Context, _ string, _ int, off int64) ([]byte, int64, error) {
			if off != 0 {
				t.Fatalf("trace offset = %d, want 0", off)
			}
			data := []byte("\x1b[0Ksection_start:1000:step_script\r\x1b[0Krun tests\ncompile error\n\x1b[0Ksection_end:1001:step_script\r")
			return data, int64(len(data)), nil
		},
	}
	v := newTestView(fc, false)
	v.deps.Experiments = map[string]bool{"failure-prompt": true}
	v = loaded(v, fixtures())
	nv, cmd := v.Update(uitest.Key("P"))
	if cmd == nil {
		t.Fatal("P returned no trace request")
	}
	nv, _ = nv.Update(cmd())
	v = nv.(*View)
	if !v.CapturingInput() || !strings.Contains(uitest.Strip(v.View(118, 30)), "prompt for an AI assistant") {
		t.Fatal("trace response did not open the preview")
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"JobTrace"}) {
		t.Fatalf("calls = %v, want one trace read", got)
	}
}

func TestJobsPromptOnlyForFailedSelection(t *testing.T) {
	fc := &gitlabtest.Fake{}
	v := newTestView(fc, false)
	v.deps.Experiments = map[string]bool{"failure-prompt": true}
	items := fixtures()
	items[0].Status = model.StatusRunning
	v = loaded(v, items)
	v.tab = tabAll
	nv, cmd := v.Update(uitest.Key("P"))
	if cmd != nil || nv.(*View).CapturingInput() {
		t.Fatal("prompt opened for a non-failed job")
	}
}

type fakeClipboard struct{ text string }

func (f *fakeClipboard) Copy(text string) error {
	f.text = text
	return nil
}

func TestJobsPromptLoadsCIDefinitionAndChangedFiles(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	fc := &gitlabtest.Fake{
		JobTraceFn: func(context.Context, string, int, int64) ([]byte, int64, error) {
			data := []byte("\x1b[0Ksection_start:1000:step_script\r\x1b[0Klint error\n\x1b[0Ksection_end:1001:step_script\r")
			return data, int64(len(data)), nil
		},
		RepositoryFileFn: func(_ context.Context, _, path, ref string, _ int64) ([]byte, error) {
			if path != ".gitlab-ci.yml" || ref != fullSHA {
				t.Fatalf("RepositoryFile(%q, %q)", path, ref)
			}
			return []byte("lint:\n  script:\n    - make lint\n"), nil
		},
		CommitChangedFilesFn: func(_ context.Context, _, sha string) ([]string, error) {
			if sha != fullSHA {
				t.Fatalf("CommitChangedFiles(%q)", sha)
			}
			return []string{"internal/jobs.go"}, nil
		},
	}
	clip := &fakeClipboard{}
	v := newTestView(fc, false)
	v.deps.Experiments = map[string]bool{"failure-prompt": true}
	v.deps.Clipboard = clip
	items := fixtures()
	items[0].SHA = fullSHA
	v = loaded(v, items)

	nv, traceCmd := v.Update(uitest.Key("P"))
	if traceCmd == nil {
		t.Fatal("P returned no trace command")
	}
	nv, ciCmd := nv.Update(traceCmd())
	if ciCmd == nil {
		t.Fatal("opening modal returned no RepositoryFile command")
	}
	nv, _ = nv.Update(ciCmd())
	v = nv.(*View)
	for _, k := range []string{"tab", "tab", "tab"} {
		nv, _ = v.Update(uitest.Key(k))
		v = nv.(*View)
	}
	nv, filesCmd := v.Update(uitest.Key("space"))
	if filesCmd == nil {
		t.Fatal("toggling changed files returned no CommitChangedFiles command")
	}
	nv, _ = nv.Update(filesCmd())
	_, copyCmd := nv.Update(uitest.Key("y"))
	_ = copyCmd()
	if !strings.Contains(clip.text, "make lint") || !strings.Contains(clip.text, "- internal/jobs.go") {
		t.Fatalf("copied prompt missing CI block or changed files:\n%s", clip.text)
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"JobTrace", "ProjectCIConfigPath", "RepositoryFile", "CommitChangedFiles"}) {
		t.Fatalf("calls = %v", got)
	}
}

func TestJobsAskExecsTool(t *testing.T) {
	for _, withAI := range []bool{true, false} {
		fc := &gitlabtest.Fake{
			JobTraceFn: func(context.Context, string, int, int64) ([]byte, int64, error) {
				return []byte("compile error\n"), 14, nil
			},
		}
		v := newTestView(fc, false)
		v.deps.Experiments = map[string]bool{"failure-prompt": true}
		if withAI {
			v.deps.AI = &aihandoff.Command{Path: "/bin/claude", Tool: "claude", Args: []string{"{prompt}"}}
		}
		v = loaded(v, fixtures())
		nv, cmd := v.Update(uitest.Key("P"))
		nv, _ = nv.Update(cmd())
		v = nv.(*View)
		nv, cmd = v.Update(uitest.Key("a"))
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
