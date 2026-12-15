package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
)

type watchView struct {
	fakeView
	w  PipelineWatch
	ok bool
}

func (v *watchView) Watch() (PipelineWatch, bool) { return v.w, v.ok }

func playShell(t *testing.T, on bool) *Shell {
	t.Helper()
	s, _ := newTestShell(t, ratelimit.Stats{})
	if on {
		s.deps.Experiments = map[string]bool{experiments.Play: true}
	}
	return s
}

func openPalette(s *Shell, q string) string {
	key(s, runes(":"))
	for _, r := range q {
		key(s, runes(string(r)))
	}
	return ansi.Strip(s.View())
}

func TestPlayListedOnlyWithExperiment(t *testing.T) {
	if out := openPalette(playShell(t, false), "pla"); strings.Contains(out, ":play") {
		t.Fatalf("play listed without the experiment:\n%s", out)
	}
	out := openPalette(playShell(t, true), "pla")
	if !strings.Contains(out, ":play") || !strings.Contains(out, "Friday 17:00 while the pipeline runs (Labs)") {
		t.Fatalf("play not listed:\n%s", out)
	}
	// Other commands are unchanged either way.
	for _, on := range []bool{false, true} {
		if out := openPalette(playShell(t, on), "qu"); !strings.Contains(out, ":quit") {
			t.Fatalf("quit missing (play=%v):\n%s", on, out)
		}
	}
}

func TestPlayOffIsUnknownCommand(t *testing.T) {
	s := playShell(t, false)
	openPalette(s, "play")
	key(s, tea.KeyMsg{Type: tea.KeyEnter})
	if !s.paletteOpen || !strings.Contains(ansi.Strip(s.View()), `no command or module "play"`) {
		t.Fatalf("play ran without the experiment:\n%s", ansi.Strip(s.View()))
	}
}

func runPlay(t *testing.T, s *Shell) tea.Msg {
	t.Helper()
	openPalette(s, "play")
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestPlayWithoutWatcherToasts(t *testing.T) {
	s := playShell(t, true)
	if m := runPlay(t, s); m != (ToastMsg{Text: "no running pipeline"}) {
		t.Fatalf("msg = %#v", m)
	}
	s = playShell(t, true)
	s.Update(PushMsg{View: &watchView{fakeView: fakeView{title: "x"}}})
	if m := runPlay(t, s); m != (ToastMsg{Text: "no running pipeline"}) {
		t.Fatalf("terminal pipeline: msg = %#v", m)
	}
}

func TestPlayWithWatcherButNoFactoryToasts(t *testing.T) {
	s := playShell(t, true)
	s.Update(PushMsg{View: &watchView{fakeView: fakeView{title: "x"}, ok: true}})
	if m := runPlay(t, s); m != (ToastMsg{Text: "no running pipeline"}) {
		t.Fatalf("msg = %#v", m)
	}
}

func TestPlayPushesTheGameView(t *testing.T) {
	s := playShell(t, true)
	job := poller.Job{Key: "graph1"}
	w := PipelineWatch{Job: job, IID: 7, Status: func(tea.Msg) (model.Status, time.Duration, bool) { return model.StatusRunning, 0, true }}
	game := &fakeView{title: "game"}
	var gotW PipelineWatch
	s.deps.NewPlay = func(_ Deps, w PipelineWatch) View { gotW = w; return game }
	s.Update(PushMsg{View: &watchView{fakeView: fakeView{title: "graph"}, w: w, ok: true}})
	m := runPlay(t, s)
	push, ok := m.(PushMsg)
	if !ok || push.View != game {
		t.Fatalf("msg = %#v", m)
	}
	if gotW.IID != 7 || gotW.Job.Key != "graph1" || gotW.Status == nil {
		t.Fatalf("watch = %+v", gotW)
	}
}

func TestPlayKeptOverContextSwitch(t *testing.T) {
	s := playShell(t, true)
	s.deps.NewPlay = func(Deps, PipelineWatch) View { return nil }
	s.deps.Best = nil
	var d Deps
	s.keepLabs(&d)
	if d.NewPlay == nil || !d.Experiment(experiments.Play) {
		t.Fatal("play wiring lost on a context switch")
	}
}

func (v *watchView) Update(m tea.Msg) (View, tea.Cmd) { v.got = append(v.got, m); return v, nil }

type pauseView struct {
	fakeView
	paused bool
}

func (v *pauseView) Pause() { v.paused = true }

func (v *pauseView) Update(m tea.Msg) (View, tea.Cmd) {
	_, cmd := v.fakeView.Update(m)
	return v, cmd
}

func TestPaletteOpensPauseTheTopView(t *testing.T) {
	s := playShell(t, true)
	pv := &pauseView{fakeView: fakeView{title: "game"}}
	s.Update(PushMsg{View: pv})
	key(s, runes(":"))
	if !pv.paused {
		t.Fatal("opening the palette did not pause the top view")
	}
}
