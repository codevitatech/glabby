package mergerequests

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/views/pipeline"
	"gitlab.com/codevita-solutions/glabby/internal/ui/views/play"
)

// flowShell is the real shell over the :mr list with the Labs features on and
// the real pipeline and play views behind it.
func flowShell(t *testing.T, f *gitlabtest.Fake, items []model.MergeRequest, w, h int) *ui.Shell {
	t.Helper()
	d := deps(f, true)
	d.Experiments = map[string]bool{experiments.FailurePrompt: true, experiments.AIHandoff: true, experiments.Play: true}
	d.NewPlay = func(d ui.Deps, pw ui.PipelineWatch) ui.View { return play.New(d, pw, time.Now) }
	var list *View
	mod := ui.Module{Name: "merge_requests", Alias: "mr", New: func(d ui.Deps) ui.View {
		list = newView(d, func() time.Time { return fixedNow })
		return list
	}}
	s := ui.NewShell(d, []ui.Module{mod}, "merge_requests", qaSub{})
	s.Update(tea.WindowSizeMsg{Width: w, Height: h})
	loaded(list, items)
	return s
}

// feed delivers the messages of cmd to the shell, skipping timers.
func feed(s *ui.Shell, cmd tea.Cmd) {
	for _, m := range uitest.Msgs(cmd) {
		if _, tick := m.(ui.TickMsg); tick {
			continue
		}
		_, c := s.Update(m)
		for _, m2 := range uitest.Msgs(c) {
			s.Update(m2)
		}
	}
}

func press1(s *ui.Shell, k string) string {
	_, cmd := s.Update(uitest.Key(k))
	feed(s, cmd)
	return uitest.Strip(s.View())
}

func runningGraph(iid int, st model.Status) model.PipelineGraph {
	return model.PipelineGraph{
		Pipeline: model.Pipeline{IID: iid, Status: st, Ref: "main"},
		Stages: []model.Stage{{Name: "build", Status: st, Jobs: []model.Job{
			{ID: 1, Name: "compile", Stage: "build", Status: st},
			{ID: 2, Name: "deploy", Stage: "build", Status: model.StatusManual, Playable: true},
		}}},
	}
}

func flowFake() *gitlabtest.Fake {
	diffs := ovDiffs()
	diffs.Files[0].Diff = "@@ -1,2 +1,2 @@\n a\n-b\n+c\n@@ -10,2 +10,2 @@\n x\n-y\n+z\n"
	return &gitlabtest.Fake{
		MergeRequestDetailFn: func(context.Context, string, int) (model.MergeRequestDetail, error) { return ovDetail(), nil },
		MergeRequestDiffsFn:  func(context.Context, string, int) (model.MergeRequestDiffs, error) { return diffs, nil },
	}
}

// The whole v1.2 journey in the real shell, at both reference sizes: list ->
// overview -> diff -> back -> pipeline -> play -> back x3. Every screen must
// fit the terminal, resizes at each level must keep it fitting, and esc must
// unwind one level at a time.
func TestFlowListOverviewDiffPipelinePlay(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {200, 60}, {80, 20}} {
		flowAt(t, sz[0], sz[1])
	}
}

func flowAt(t *testing.T, w, h int) {
	t.Helper()
	{
		s := flowShell(t, flowFake(), fixtures(), w, h)
		check := func(step string, want ...string) {
			t.Helper()
			out := uitest.Strip(s.View())
			uitest.AssertFits(t, out, w, h)
			if w >= 80 {
				for _, x := range want {
					if !strings.Contains(out, x) {
						t.Errorf("%dx%d %s: missing %q in:\n%s", w, h, step, x, out)
					}
				}
			}
		}
		resizes := func() {
			t.Helper()
			for _, r := range [][2]int{{100, 30}, {80, 20}, {200, 24}, {90, 60}, {w, h}} {
				s.Update(tea.WindowSizeMsg{Width: r[0], Height: r[1]})
				uitest.AssertFits(t, uitest.Strip(s.View()), r[0], r[1])
			}
			s.Update(tea.WindowSizeMsg{Width: w, Height: h})
		}
		check("list", "!52")
		press1(s, "enter")
		check("overview loaded", "!52", "changed files")
		resizes()
		press1(s, "enter")
		check("diff", "file 1/4", "hunk 1/2")
		resizes()
		press1(s, "n")
		check("diff n", "hunk 2/2")
		press1(s, "]")
		check("diff ]", "file 2/4")
		press1(s, "esc")
		check("back to overview", "changed files")
		// cursor followed the last diff file
		press1(s, "p")
		s.Update(pipeline.LoadedMsg{Key: "graph:g/p:132", Graph: runningGraph(132, model.StatusRunning)})
		check("pipeline")
		resizes()
		press1(s, ":")
		for _, r := range "play" {
			s.Update(uitest.Key(string(r)))
		}
		_, cmd := s.Update(uitest.Key("enter"))
		for _, m := range uitest.Msgs(cmd) {
			if _, tick := m.(ui.TickMsg); !tick {
				s.Update(m)
			}
		}
		check("play")
		resizes()
		press1(s, "esc") // play -> pipeline
		check("pipeline again")
		press1(s, "esc") // pipeline -> overview
		check("overview again", "changed files")
		press1(s, "esc") // overview -> list
		check("list again", "!52")
	}
}

func TestFlowPlayOutsideAGraphToasts(t *testing.T) {
	s := flowShell(t, flowFake(), fixtures(), 100, 30)
	runPalette := func(q string) string {
		s.Update(uitest.Key(":"))
		for _, r := range q {
			s.Update(uitest.Key(string(r)))
		}
		_, cmd := s.Update(uitest.Key("enter"))
		feed(s, cmd)
		return uitest.Strip(s.View())
	}
	press1(s, "enter") // overview
	if out := runPalette("play"); !strings.Contains(out, "no running pipeline") {
		t.Fatalf("overview :play:\n%s", out)
	}
	press1(s, "enter") // diff
	if out := runPalette("play"); !strings.Contains(out, "no running pipeline") || !strings.Contains(out, "file 1/4") {
		t.Fatalf("diff :play must toast and keep the diff:\n%s", out)
	}
}

// A pipeline that finishes while the diff is on top must not disturb the
// diff, and the overview keeps its own (older) pipeline fact.
func TestFlowPipelineMessageWhileInDiff(t *testing.T) {
	s := flowShell(t, flowFake(), fixtures(), 100, 30)
	press1(s, "enter")
	press1(s, "enter")
	press1(s, "n")
	s.Update(pipeline.LoadedMsg{Key: "graph:g/p:132", Graph: runningGraph(132, model.StatusSuccess)})
	out := uitest.Strip(s.View())
	if !strings.Contains(out, "hunk 2/2") {
		t.Fatalf("diff changed by a pipeline message:\n%s", out)
	}
	if out := press1(s, "esc"); !strings.Contains(out, "changed files") {
		t.Fatalf("overview not back:\n%s", out)
	}
}

// Esc from a diff on file 2 after "]" lands the overview cursor on it and a
// second enter reopens that file (the integration the per-MR tests assert
// piecewise).
func TestFlowReopenLastFile(t *testing.T) {
	s := flowShell(t, flowFake(), fixtures(), 100, 30)
	press1(s, "enter")
	press1(s, "enter")
	press1(s, "]")
	press1(s, "]")
	press1(s, "esc")
	if out := press1(s, "enter"); !strings.Contains(out, "file 3/4") {
		t.Fatalf("reopen did not show file 3/4:\n%s", out)
	}
}

// The diffs answer first, the user opens a file, then the detail answers while
// the diff is on top: the answer must still reach the overview (owned
// commands), and the diff opened before it must say the link is not loaded.
func TestFlowDetailAnswersWhileDiffOnTop(t *testing.T) {
	s := flowShell(t, flowFake(), fixtures(), 100, 30)
	_, cmd := s.Update(uitest.Key("enter"))
	var push tea.Msg
	for _, m := range uitest.Msgs(cmd) {
		push = m
	}
	_, init := s.Update(push)
	batch, ok := init().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatalf("overview init is not a batch: %T", init())
	}
	var answers []tea.Msg
	for _, c := range batch {
		answers = append(answers, c())
	}
	// answers are the owned detail and diffs reads, in that order.
	s.Update(answers[1])
	press1(s, "enter") // diff opens without the detail
	if out := press1(s, "o"); !strings.Contains(out, "link not loaded yet") {
		t.Fatalf("o before the detail should say so:\n%s", out)
	}
	s.Update(answers[0]) // the detail arrives while the diff is on top
	if out := press1(s, "esc"); !strings.Contains(out, "+410") {
		t.Fatalf("detail lost while buried (overview still without totals):\n%s", out)
	}
}
