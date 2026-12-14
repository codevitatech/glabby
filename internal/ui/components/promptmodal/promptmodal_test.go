package promptmodal

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestPromptModalTogglesAndStats(t *testing.T) {
	lines := make([]string, 200)
	lines[0] = "compile error"
	for i := 1; i < len(lines); i++ {
		lines[i] = "ordinary output"
	}
	input := prompt.Input{
		Project: "group/project", JobName: "unit", JobID: 34, Stage: "test",
		Duration: time.Minute, FailedSection: "step_script",
		SectionLines: lines, TotalLines: len(lines),
	}
	m := New(input, 2)
	out := uitest.Strip(m.View(118, 30))
	if !strings.Contains(out, "≈") || !strings.Contains(out, "2 API calls") {
		t.Fatalf("stats missing:\n%s", out)
	}
	if !strings.Contains(out, "y copy  tab toggle section  esc close") {
		t.Fatalf("key row missing:\n%s", out)
	}
	if !strings.Contains(m.Result().Text, "### Error lines") {
		t.Fatalf("default error section missing:\n%s", out)
	}
	m.HandleKey(uitest.Key("tab"))
	m.HandleKey(uitest.Key("space"))
	if result := m.Result().Text; strings.Contains(result, "### Error lines") {
		t.Fatalf("error section remained after toggle:\n%s", result)
	}
}

func TestCIDefinitionExtractsJobBlock(t *testing.T) {
	config := "stages:\n  - test\nunit:\n  stage: test\n  script:\n    - go test ./...\nother:\n  script: echo other\n"
	got := ExtractJobBlock(config, "unit")
	if !strings.Contains(got, "unit:\n  stage: test\n  script:\n    - go test ./...") {
		t.Fatalf("job block not extracted:\n%s", got)
	}
	if strings.Contains(got, "other:") || strings.Contains(got, "stages:") {
		t.Fatalf("unrelated config included:\n%s", got)
	}
}

func TestPromptModalWidths(t *testing.T) {
	input := prompt.Input{JobName: "unit", SectionLines: []string{"compile error"}}
	m := New(input, 0)
	for _, width := range []int{80, 118, 200} {
		out := m.View(width, 30)
		for i, line := range strings.Split(out, "\n") {
			if got := ansi.StringWidth(line); got > width {
				t.Errorf("width %d line %d is %d cells", width, i, got)
			}
		}
	}
}

type copyRecorder struct{ text string }

func (c *copyRecorder) Copy(text string) error {
	c.text = text
	return nil
}

func TestPromptModalLoadsCIDefinitionOnceWithFullSHA(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	var gotPath, gotRef string
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(_ context.Context, _, path, ref string, limit int64) ([]byte, error) {
			gotPath, gotRef = path, ref
			if limit != 256<<10 {
				t.Fatalf("limit = %d, want %d", limit, 256<<10)
			}
			return []byte("stages:\n  - test\nunit:\n  stage: test\n  script:\n    - make test\nother:\n  script: echo other\n"), nil
		},
	}
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"compile error"}}
	m, cmd := Open(ui.Deps{Client: fc}, input, 0)
	if cmd == nil {
		t.Fatal("opening modal with CI section on returned no RepositoryFile command")
	}
	if !m.Update(cmd()) {
		t.Fatal("modal did not consume RepositoryFile message")
	}
	if gotPath != ".gitlab-ci.yml" || gotRef != fullSHA {
		t.Fatalf("RepositoryFile(%q, %q), want (.gitlab-ci.yml, %s)", gotPath, gotRef, fullSHA)
	}
	text := m.Result().Text
	if !strings.Contains(text, "### Job definition") || !strings.Contains(text, "make test") || strings.Contains(text, "other:") {
		t.Fatalf("job block not inserted into prompt:\n%s", text)
	}
	if !strings.Contains(uitest.Strip(m.View(118, 30)), "2 API calls") {
		t.Fatalf("API call count not updated")
	}
	// Toggling CI definition off and back on must not re-fetch RepositoryFile.
	m.StepKey(uitest.Key("tab"))
	m.StepKey(uitest.Key("tab"))
	_, cmd = m.StepKey(uitest.Key("space"))
	if cmd != nil {
		t.Fatal("toggling CI definition off issued a command")
	}
	_, cmd = m.StepKey(uitest.Key("space"))
	if cmd != nil {
		t.Fatal("toggling CI definition back on issued a duplicate command")
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath", "RepositoryFile"}) {
		t.Fatalf("calls = %v, want [ProjectCIConfigPath RepositoryFile]", got)
	}
}

func TestPromptModalLoadsChangedFilesWhenToggledOn(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	var gotSHA string
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(context.Context, string, string, string, int64) ([]byte, error) {
			return []byte("unit:\n  script: make test\n"), nil
		},
		CommitChangedFilesFn: func(_ context.Context, _, sha string) ([]string, error) {
			gotSHA = sha
			return []string{"internal/foo.go", "internal/bar.go"}, nil
		},
	}
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"compile error"}}
	m, cmd := Open(ui.Deps{Client: fc}, input, 0)
	if cmd != nil {
		m.Update(cmd())
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath", "RepositoryFile"}) {
		t.Fatalf("calls before toggle = %v, want [ProjectCIConfigPath RepositoryFile]", got)
	}
	m.StepKey(uitest.Key("tab"))
	m.StepKey(uitest.Key("tab"))
	m.StepKey(uitest.Key("tab"))
	_, cmd = m.StepKey(uitest.Key("space"))
	if cmd == nil {
		t.Fatal("toggling changed files on returned no CommitChangedFiles command")
	}
	if !m.Update(cmd()) {
		t.Fatal("modal did not consume CommitChangedFiles message")
	}
	if gotSHA != fullSHA {
		t.Fatalf("CommitChangedFiles sha = %q, want %q", gotSHA, fullSHA)
	}
	text := m.Result().Text
	if !strings.Contains(text, "### Changed files") || !strings.Contains(text, "- internal/foo.go") || !strings.Contains(text, "- internal/bar.go") {
		t.Fatalf("changed files missing from prompt:\n%s", text)
	}
	// Toggling off and back on must not re-fetch CommitChangedFiles.
	_, _ = m.StepKey(uitest.Key("space"))
	_, cmd = m.StepKey(uitest.Key("space"))
	if cmd != nil {
		t.Fatal("re-enabling changed files issued a duplicate command")
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath", "RepositoryFile", "CommitChangedFiles"}) {
		t.Fatalf("calls = %v, want [ProjectCIConfigPath RepositoryFile CommitChangedFiles]", got)
	}
}

func TestPromptModalInlineErrorNeverBlocksCopy(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	readErr := &gitlab.HTTPError{StatusCode: 500, Op: "repository file"}
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(context.Context, string, string, string, int64) ([]byte, error) {
			return nil, readErr
		},
	}
	clip := &copyRecorder{}
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"compile error"}}
	m, cmd := Open(ui.Deps{Client: fc, Clipboard: clip}, input, 0)
	if cmd == nil {
		t.Fatal("expected RepositoryFile command")
	}
	m.Update(cmd())
	wantInline := "(could not read .gitlab-ci.yml: " + ui.ErrText(readErr) + ")"
	if !strings.Contains(m.Result().Text, wantInline) {
		t.Fatalf("inline error %q missing from prompt:\n%s", wantInline, m.Result().Text)
	}
	closed, copyCmd := m.StepKey(uitest.Key("y"))
	if !closed || copyCmd == nil {
		t.Fatal("failed CI read blocked copying")
	}
	_ = copyCmd()
	if !strings.Contains(clip.text, wantInline) {
		t.Fatalf("copied prompt missing inline error:\n%s", clip.text)
	}
}

func TestPromptModalNoReadWhenSectionIsOff(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	fc := &gitlabtest.Fake{}
	opt := prompt.Options{Tail: true, ErrorLines: true, CIDefinition: false, ChangedFiles: false, MaxTokens: 4000}
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"compile error"}}
	m, cmd := OpenWithOptions(ui.Deps{Client: fc}, input, opt, 0)
	if cmd != nil {
		t.Fatal("modal with both remote sections off issued a command")
	}
	m.StepKey(uitest.Key("tab"))
	if calls := fc.CallNames(); len(calls) != 0 {
		t.Fatalf("calls = %v, want none while sections are off", calls)
	}
}

func TestExtractJobBlockParallelMatrixAndComments(t *testing.T) {
	config := "rspec:\n  script: rspec\n# build the thing\n# for all targets\nbuild:\n  script: make\n"
	for _, name := range []string{"rspec 1/3", "rspec 12/30", "rspec"} {
		got := ExtractJobBlock(config, name)
		if got != "rspec:\n  script: rspec" {
			t.Fatalf("name %q: block = %q", name, got)
		}
	}
	matrix := "build:\n  script: make\n  parallel:\n    matrix:\n      - OS: [linux]\n"
	if got := ExtractJobBlock(matrix, "build: [linux, amd64]"); !strings.HasPrefix(got, "build:\n  script: make") {
		t.Fatalf("matrix name not matched: %q", got)
	}
}

func TestPromptModalChangedFilesErrorIsNotAPath(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	fc := &gitlabtest.Fake{
		CommitChangedFilesFn: func(context.Context, string, string) ([]string, error) {
			return nil, &gitlab.HTTPError{StatusCode: 500, Op: "commit changed files"}
		},
	}
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"compile error"}}
	opt := prompt.Options{Tail: true, ErrorLines: true, ChangedFiles: true, MaxTokens: 4000}
	m, cmd := OpenWithOptions(ui.Deps{Client: fc}, input, opt, 0)
	for cmd != nil {
		msg := cmd()
		if !m.Update(msg) {
			break
		}
		cmd = m.syncLoads()
	}
	text := m.Result().Text
	if !strings.Contains(text, "(could not read changed files:") {
		t.Fatalf("note missing:\n%s", text)
	}
	if strings.Contains(text, "- (could not read") {
		t.Fatalf("error listed as a path:\n%s", text)
	}
}

// In the app the preview is drawn before the CI file and the changed files
// arrive, so the result is already cached when they do; each load must drop
// it (#221).
func TestPromptModalRedrawsAfterLateLoads(t *testing.T) {
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	readErr := &gitlab.HTTPError{StatusCode: 500, Op: "commit diff"}
	fc := &gitlabtest.Fake{
		RepositoryFileFn: func(context.Context, string, string, string, int64) ([]byte, error) {
			return []byte("unit:\n  script: make late-test\n"), nil
		},
		CommitChangedFilesFn: func(context.Context, string, string) ([]string, error) {
			return []string{"internal/late.go"}, nil
		},
	}
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"compile error"}}
	m, cmd := Open(ui.Deps{Client: fc}, input, 0)
	m.View(118, 30)
	if strings.Contains(m.Result().Text, "make late-test") {
		t.Fatal("CI definition in the prompt before it was loaded")
	}
	m.Update(cmd())
	if !strings.Contains(m.Result().Text, "make late-test") {
		t.Fatal("CI definition loaded after a redraw is missing: stale cached prompt")
	}

	m.StepKey(uitest.Key("tab"))
	m.StepKey(uitest.Key("tab"))
	m.StepKey(uitest.Key("tab"))
	_, cmd = m.StepKey(uitest.Key("space"))
	m.View(118, 30)
	m.Update(cmd())
	if !strings.Contains(m.Result().Text, "- internal/late.go") {
		t.Fatal("changed files loaded after a redraw are missing: stale cached prompt")
	}

	m.View(118, 30)
	m.Update(filesLoadedMsg{modal: m, err: readErr})
	if want := "(could not read changed files: " + ui.ErrText(readErr) + ")"; !strings.Contains(m.Result().Text, want) {
		t.Fatalf("load error after a redraw is missing %q: stale cached prompt", want)
	}
}
