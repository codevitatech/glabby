package pipeline

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/trace"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestExperimentOffHidesPrompt(t *testing.T) {
	g := fixtureGraph()
	g.Stages[0].Jobs[0].Status = model.StatusFailed
	v := loadedView(g)
	v.col, v.row, _ = v.locate("compile")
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
	if cmd != nil {
		nv, _ = nv.Update(cmd())
	}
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

func TestPromptGraphUsesTailCache(t *testing.T) {
	fc := &gitlabtest.Fake{}
	d := newDeps()
	d.Client = fc
	d.Experiments = map[string]bool{"failure-prompt": true}
	g := fixtureGraph()
	g.Stages[0].Jobs[0].Status = model.StatusFailed
	v := New(d, "g/p", 42).(*View)
	nv, _ := v.Update(LoadedMsg{Key: v.key(), Graph: g})
	v = nv.(*View)
	v.col, v.row, _ = v.locate("compile")
	doc := &trace.Doc{}
	doc.Append([]byte("\x1b[0Ksection_start:1000:step_script\r\x1b[0Kcompile error\n\x1b[0Ksection_end:1001:step_script\r"))
	doc.Close()
	v.tailCache = map[int]*tailEntry{1: {doc: doc, state: model.JobState{ID: 1, Status: model.StatusFailed}, hasState: true, terminal: true}}

	nv, cmd := v.Update(uitest.Key("P"))
	v = nv.(*View)
	if cmd != nil {
		t.Fatal("cached prompt unexpectedly fetched a trace")
	}
	if !v.CapturingInput() || !strings.Contains(uitest.Strip(v.View(118, 30)), "prompt for an AI assistant") {
		t.Fatal("cached failed job did not open the preview")
	}
	if calls := fc.CallNames(); len(calls) != 0 {
		t.Fatalf("cached prompt made API calls: %v", calls)
	}
}

func TestPipelinePromptHintsWhileModalOpen(t *testing.T) {
	g := fixtureGraph()
	g.Stages[0].Jobs[0].Status = model.StatusFailed
	v := loadedView(g)
	v.deps.Experiments = map[string]bool{"failure-prompt": true}
	v.col, v.row, _ = v.locate("compile")
	nv, cmd := v.Update(uitest.Key("P"))
	if cmd != nil {
		nv, _ = nv.Update(cmd())
	}
	v = nv.(*View)
	want := []ui.Hint{{Key: "y", Label: "copy"}, {Key: "tab", Label: "toggle section"}, {Key: "esc", Label: "close"}}
	if got := v.Hints(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Hints() = %+v, want %+v", got, want)
	}
}

type fakeClipboard struct{ text string }

func (f *fakeClipboard) Copy(text string) error {
	f.text = text
	return nil
}

func TestPipelinePromptLoadsCIDefinitionWithFullSHAAndChangedFiles(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(_ context.Context, _, path, ref string, _ int64) ([]byte, error) {
			if path != ".gitlab-ci.yml" || ref != fullSHA {
				t.Fatalf("RepositoryFile(%q, %q), want full SHA %s", path, ref, fullSHA)
			}
			return []byte("compile:\n  script:\n    - go build ./...\n"), nil
		},
		CommitChangedFilesFn: func(_ context.Context, _, sha string) ([]string, error) {
			if sha != fullSHA {
				t.Fatalf("CommitChangedFiles(%q), want full SHA %s", sha, fullSHA)
			}
			return []string{"internal/pipeline.go"}, nil
		},
	}
	clip := &fakeClipboard{}
	d := newDeps()
	d.Client = fc
	d.Clipboard = clip
	d.Experiments = map[string]bool{"failure-prompt": true}
	g := fixtureGraph()
	g.Pipeline.SHA = "a1f3c9e3"
	g.Pipeline.FullSHA = fullSHA
	g.Stages[0].Jobs[0].Status = model.StatusFailed
	v := New(d, "g/p", 42).(*View)
	nv, _ := v.Update(LoadedMsg{Key: v.key(), Graph: g})
	v = nv.(*View)
	v.col, v.row, _ = v.locate("compile")
	doc := &trace.Doc{}
	doc.Append([]byte("\x1b[0Ksection_start:1000:step_script\r\x1b[0Kbuild error\n\x1b[0Ksection_end:1001:step_script\r"))
	doc.Close()
	v.tailCache = map[int]*tailEntry{1: {doc: doc, state: model.JobState{ID: 1, Status: model.StatusFailed}, hasState: true, terminal: true}}

	nv, ciCmd := v.Update(uitest.Key("P"))
	if ciCmd == nil {
		t.Fatal("cached prompt with FullSHA returned no RepositoryFile command")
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
	if !strings.Contains(clip.text, "go build ./...") || !strings.Contains(clip.text, "- internal/pipeline.go") {
		t.Fatalf("copied prompt missing CI block or changed files:\n%s", clip.text)
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath", "RepositoryFile", "CommitChangedFiles"}) {
		t.Fatalf("calls = %v", got)
	}
}

func TestPipelineAskExecsTool(t *testing.T) {
	for _, withAI := range []bool{true, false} {
		g := fixtureGraph()
		g.Stages[0].Jobs[0].Status = model.StatusFailed
		v := loadedView(g)
		v.deps.Experiments = map[string]bool{"failure-prompt": true}
		if withAI {
			v.deps.AI = &aihandoff.Command{Path: "/bin/claude", Tool: "claude", Args: []string{"{prompt}"}}
		}
		v.col, v.row, _ = v.locate("compile")
		nv, cmd := v.Update(uitest.Key("P"))
		if cmd != nil {
			nv, _ = nv.Update(cmd())
		}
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
