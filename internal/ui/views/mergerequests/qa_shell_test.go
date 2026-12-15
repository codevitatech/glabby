package mergerequests

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

type qaSub struct{}

func (qaSub) Set([]poller.Job) {}

// TestShellEscKeepsOverviewOnLastDiffFile drives the real shell: it pops the
// top view on esc itself, so the diff view's own esc handler must not be the
// only place that tells the overview which file was shown last.
func TestShellEscKeepsOverviewOnLastDiffFile(t *testing.T) {
	ov := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), ovDiffs())
	ov.haveDiffs = true
	files := dvFiles()
	ov.diffs = model.MergeRequestDiffs{Files: files}
	mod := ui.Module{Name: "merge_requests", Alias: "mr", New: func(ui.Deps) ui.View { return ov }}
	s := ui.NewShell(deps(&gitlabtest.Fake{}, true), []ui.Module{mod}, "merge_requests", qaSub{})
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	_, cmd := s.Update(uitest.Key("enter")) // file 0 -> diff view
	for _, m := range uitest.Msgs(cmd) {
		s.Update(m)
	}
	s.Update(uitest.Key("]"))
	s.Update(uitest.Key("]"))
	s.Update(uitest.Key("esc"))
	if ov.cur.Sel != 2 {
		t.Fatalf("overview cursor after ]] and esc = %d, want 2", ov.cur.Sel)
	}
}

// A renamed file with no content change has an empty diff; it must not be
// described as too large.
func TestDiffViewEmptyDiffIsNotTooLarge(t *testing.T) {
	v := newDV([]model.FileDiff{{OldPath: "a.md", NewPath: "done/a.md", Status: 'R'}}, 0)
	out := ansi.Strip(v.View(104, 12))
	if strings.Contains(out, "too large") || !strings.Contains(out, "renamed, no content change") {
		t.Fatalf("pure rename placeholder wrong:\n%s", out)
	}
	for _, c := range []struct {
		f    model.FileDiff
		want string
	}{
		{model.FileDiff{NewPath: "a", Status: 'M'}, "no content change"},
		{model.FileDiff{NewPath: "a", Status: 'M', Binary: true}, "binary file · o opens in the browser"},
		{model.FileDiff{NewPath: "a", Status: 'M', TooLarge: true}, "too large · o opens in the browser"},
		{model.FileDiff{NewPath: "a", Status: 'M', Collapsed: true}, "too large · o opens in the browser"},
	} {
		if got := ansi.Strip(newDV([]model.FileDiff{c.f}, 0).View(104, 12)); !strings.Contains(got, c.want) {
			t.Errorf("%+v: want %q in:\n%s", c.f, c.want, got)
		}
	}
}
