package prompt

import (
	"fmt"
	"strings"
	"testing"
)

// preparedInput has a secret in every section, so a section whose masks are
// counted when it is left out (or not counted when it is in) shows up.
func preparedInput() Input {
	lines := make([]string, 0, 400)
	for i := range 400 {
		switch {
		case i%37 == 0:
			lines = append(lines, fmt.Sprintf("error: step %d failed", i))
		case i == 38:
			lines = append(lines, "export ERR_TOKEN=glpat"+"-1234567890abcdefghij")
		case i == 390:
			lines = append(lines, "export GITLAB_TOKEN=glpat"+"-abcdefghijklmnopqrst")
		default:
			lines = append(lines, fmt.Sprintf("line %d", i))
		}
	}
	return Input{
		Project: "group/project", Ref: "main", SHA: strings.Repeat("a", 40), JobName: "test",
		Stage: "test", Runner: "runner", FailureReason: "script_failure",
		FailedSection: "step_script DB_PASSWORD=hunter2hunter2", SectionLines: lines,
		CIDefinition:     "test:\n  variables:\n    API_TOKEN: \"supersecretvalue123\"\n",
		ChangedFiles:     []string{"a.go", "https://user:password123@example.com/x"},
		ChangedFilesNote: "note SECRET_KEY=abcdefabcdef1234",
	}
}

// The preview prepares the job before the CI definition and the changed files
// arrive; the result must be the same as preparing everything at once (#221).
func TestPreparedSettersMatchBuild(t *testing.T) {
	full := preparedInput()
	partial := full
	partial.CIDefinition, partial.ChangedFiles, partial.ChangedFilesNote = "", nil, ""
	p := Prepare(partial)
	p.SetCIDefinition(full.CIDefinition)
	p.SetChangedFiles(full.ChangedFiles, full.ChangedFilesNote)

	for mask := range 16 {
		opt := Options{Tail: mask&1 != 0, ErrorLines: mask&2 != 0, CIDefinition: mask&4 != 0, ChangedFiles: mask&8 != 0, MaxTokens: 4000}
		want := Build(full, opt)
		if got := p.Build(opt); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("options %+v: prepared build differs from Build", opt)
		}
		if want.Masked == 0 && (opt.Tail || opt.ErrorLines || opt.CIDefinition || opt.ChangedFiles) {
			t.Fatalf("options %+v: fixture should mask something", opt)
		}
	}
}

// One Prepared serves many builds: building must not change it.
func TestPreparedBuildIsRepeatable(t *testing.T) {
	p := Prepare(preparedInput())
	opt := Options{Tail: true, ErrorLines: true, CIDefinition: true, ChangedFiles: true, MaxTokens: 300}
	first := p.Build(opt)
	small, err := p.Fit(opt, 1500)
	if err != nil {
		t.Fatal(err)
	}
	if len(small.Text) > 1500 {
		t.Fatalf("Fit returned %d bytes, limit 1500", len(small.Text))
	}
	if again := p.Build(opt); fmt.Sprint(again) != fmt.Sprint(first) {
		t.Fatal("Build after Fit differs: Prepared was changed")
	}
}
