package play

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/state"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

// endMsg is the fake graph message of the watched pipeline.
type endMsg struct {
	st  model.Status
	dur time.Duration
}

type harness struct {
	v        *View
	finished []model.Status
	best     *state.Best
	bestPath string
}

var monday = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{bestPath: filepath.Join(t.TempDir(), "play.json")}
	h.best = state.NewBest(h.bestPath)
	w := ui.PipelineWatch{
		Job: poller.Job{Key: "graph:g/p:7", Interval: 5 * time.Second},
		IID: 7,
		Status: func(m tea.Msg) (model.Status, time.Duration, bool) {
			e, ok := m.(endMsg)
			return e.st, e.dur, ok
		},
		Start: model.StatusRunning,
		// The fake graph view: it sends the finish notice once, like applyGraph.
		Apply: func(m tea.Msg) tea.Cmd {
			e, ok := m.(endMsg)
			if !ok || !e.st.Terminal() || len(h.finished) > 0 {
				return nil
			}
			h.finished = append(h.finished, e.st)
			return func() tea.Msg { return ui.FinishNotice("pipeline #7", e.st) }
		},
	}
	h.v = New(ui.Deps{Best: h.best}, w, func() time.Time { return monday })
	return h
}

// open sizes the view like the shell does for a terminal of tw x th.
func (h *harness) open(tw, th int) {
	_, th0 := ui.TerminalSize(ui.ResizeMsg{})
	h.v.Update(ui.ResizeMsg{Width: tw, Height: th - th0})
}

func (h *harness) body(tw, th int) string {
	_, th0 := ui.TerminalSize(ui.ResizeMsg{})
	return h.v.View(tw, th-th0)
}

func (h *harness) ticks(n int) {
	for range n {
		h.v.Update(tickMsg{})
	}
}

func (h *harness) key(s string) tea.Cmd {
	_, cmd := h.v.Update(uitest.Key(s))
	return cmd
}

func (h *harness) end(st model.Status) []tea.Msg {
	_, cmd := h.v.Update(endMsg{st, 95 * time.Second})
	return uitest.Msgs(cmd)
}

func (h *harness) play() { // to the end of the game, ignoring side effects
	for h.v.game.Snapshot().Over == "" {
		h.v.game.Step()
	}
}

func TestSubscriptionsEqualWatchJob(t *testing.T) {
	h := newHarness(t)
	subs := h.v.Subscriptions()
	if len(subs) != 1 || subs[0].Key != "graph:g/p:7" || subs[0].Interval != 5*time.Second {
		t.Fatalf("subs = %+v", subs)
	}
}

func TestPollIsNotDoubled(t *testing.T) {
	h := newHarness(t)
	never := func(time.Duration) <-chan time.Time { return make(chan time.Time) }
	p := poller.New(func(tea.Msg) {}, func() float64 { return 1 }, never)
	defer p.Stop()
	p.Set(h.v.Subscriptions())
	h.open(118, 30)
	h.ticks(50)
	p.Set(h.v.Subscriptions()) // the shell re-sets the top view's jobs
	snap := p.Snapshot()
	if len(snap) != 1 || snap[0].Key != h.v.w.Job.Key {
		t.Fatalf("poller jobs = %+v, want only the graph's %q", snap, h.v.w.Job.Key)
	}
}

func TestFirstTerminalStatusAfterTerminalStartShowsNoCard(t *testing.T) {
	h := newHarness(t)
	h.v.lastStatus = model.StatusSuccess // parent done, downstream still running
	h.open(118, 30)
	h.end(model.StatusSuccess)
	if h.v.shown != cardNone {
		t.Fatalf("card %v right after starting", h.v.shown)
	}
}

func TestSummaryShowsTheLatestStatus(t *testing.T) {
	h := newHarness(t)
	if got := uitest.Strip(h.v.Summary(80)); got != "running" {
		t.Fatalf("summary %q", got)
	}
	h.end(model.StatusFailed)
	if got := uitest.Strip(h.v.Summary(80)); got != "failed" {
		t.Fatalf("summary %q", got)
	}
}

func TestGoldens(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		pre  func(*harness)
	}{
		{"118x30", 118, 30, nil},
		{"80x24", 80, 24, func(h *harness) { h.key("k") }},
		{"80x24_pipeline", 80, 24, func(h *harness) { h.end(model.StatusSuccess) }},
		{"118x30_over", 118, 30, func(h *harness) { h.play(); h.v.afterStep() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.open(tc.w, tc.h)
			h.ticks(150)
			h.key("j")
			h.ticks(7)
			if tc.pre != nil {
				tc.pre(h)
			}
			out := uitest.Strip(h.body(tc.w, tc.h))
			uitest.AssertFits(t, out, tc.w, tc.h-5)
			uitest.Golden(t, filepath.Join("testdata", "play_"+tc.name+".golden"), out)
		})
	}
}

func TestPipelineCardOnce(t *testing.T) {
	for name, pre := range map[string]func(*harness){
		"running": func(*harness) {},
		"paused":  func(h *harness) { h.key(" ") },
		"palette": func(h *harness) { h.v.Pause() },
		"over":    func(h *harness) { h.play(); h.v.afterStep() },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.open(118, 30)
			h.ticks(20)
			pre(h)
			msgs := h.end(model.StatusFailed)
			if len(msgs) != 1 {
				t.Fatalf("finish notices = %v, want exactly one", msgs)
			}
			if n, ok := msgs[0].(ui.NotifyMsg); !ok || n.Text != "✕ pipeline #7 failed" {
				t.Fatalf("notice = %#v", msgs[0])
			}
			h.checkOneCard(t)
		})
	}
}

func (h *harness) checkOneCard(t *testing.T) {
	t.Helper()
	out := uitest.Strip(h.body(118, 30))
	if strings.Count(out, "pipeline #7 failed") != 1 || !strings.Contains(out, "1m35s") {
		t.Fatalf("card:\n%s", out)
	}
	if again := h.end(model.StatusFailed); len(again) != 0 || len(h.finished) != 1 {
		t.Fatalf("second message: notices %v, finished %v", again, h.finished)
	}
	if h.v.shown != cardPipeline {
		t.Fatalf("card = %v", h.v.shown)
	}
}

func TestNonTerminalStatusKeepsPlaying(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	if msgs := h.end(model.StatusRunning); len(msgs) != 0 || h.v.shown != cardNone {
		t.Fatalf("running status: %v card %v", msgs, h.v.shown)
	}
}

func TestContinueRestartEsc(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.ticks(30)
	h.end(model.StatusSuccess)
	tick := h.v.game.Snapshot().Tick
	h.ticks(5)
	if h.v.game.Snapshot().Tick != tick {
		t.Fatal("game stepped under the card")
	}
	if cmd := h.key("c"); cmd == nil || h.v.shown != cardNone {
		t.Fatalf("c: card %v cmd %v", h.v.shown, cmd)
	}
	h.ticks(2)
	if h.v.game.Snapshot().Tick != tick+2 {
		t.Fatal("game did not continue")
	}
	h.v.Pause()
	h.key("r")
	if s := h.v.game.Snapshot(); s.Tick != 0 || h.v.shown != cardNone || s.Score != 0 {
		t.Fatalf("restart: %+v card %v", s, h.v.shown)
	}
	if !h.v.pipeDone {
		t.Fatal("restart must not forget the finished pipeline")
	}
	msgs := uitest.Msgs(h.key("esc"))
	if len(msgs) != 1 {
		t.Fatalf("esc: %v", msgs)
	}
	if _, ok := msgs[0].(ui.PopMsg); !ok {
		t.Fatalf("esc gave %#v", msgs[0])
	}
}

func TestContinueAfterGameOverShowsOverCard(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.play()
	h.v.afterStep()
	h.end(model.StatusSuccess)
	h.key("c")
	if h.v.shown != cardOver {
		t.Fatalf("card = %v, want the game-over card", h.v.shown)
	}
}

func TestPauseKeysAndPauser(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.ticks(3)
	h.key(" ")
	if h.v.shown != cardPause || !strings.Contains(uitest.Strip(h.body(118, 30)), "[space] Resume") {
		t.Fatal("space did not pause")
	}
	h.ticks(3)
	if h.v.game.Snapshot().Tick != 3 {
		t.Fatal("stepped while paused")
	}
	if cmd := h.key(" "); cmd == nil || h.v.shown != cardNone {
		t.Fatal("space did not resume")
	}
	h.v.Pause() // palette opened
	if h.v.shown != cardPause {
		t.Fatal("palette did not pause")
	}
}

func TestResizePausesRunningGame(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.ticks(10)
	h.open(100, 28)
	if h.v.shown != cardPause {
		t.Fatalf("card = %v after resize", h.v.shown)
	}
}

func TestLaneKeys(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	lane := func() int { return h.v.game.Snapshot().Lane }
	h.key("j")
	h.key("down")
	if lane() != 2 {
		t.Fatalf("lane = %d", lane())
	}
	h.key("k")
	h.key("up")
	h.key("k")
	if lane() != 0 {
		t.Fatalf("lane = %d", lane())
	}
}

func TestTinyTerminal(t *testing.T) {
	h := newHarness(t)
	h.open(59, 30)
	if got := h.body(59, 30); got != "play needs at least 60 × 20 (now 59 × 30)" {
		t.Fatalf("got %q", got)
	}
	if got := h.body(80, 19); got != "play needs at least 60 × 20 (now 80 × 19)" {
		t.Fatalf("got %q", got)
	}
	h.ticks(5)
	if h.v.game.Snapshot().Tick != 0 {
		t.Fatal("stepped on a tiny terminal")
	}
	if got := h.body(60, 20); strings.Contains(got, "needs at least") {
		t.Fatal("60 x 20 must be enough")
	}
}

func TestNoColorCar(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	h := newHarness(t)
	h.open(118, 30)
	out := uitest.Strip(h.body(118, 30))
	if !strings.Contains(out, "[o=o>") {
		t.Fatalf("no text car:\n%s", out)
	}
	if strings.ContainsAny(out, "▀▄") && strings.Contains(out, "FAAIIIIAAP") {
		t.Fatal("pixel car with NO_COLOR")
	}
}

func TestChipsKeepMarks(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	h := newHarness(t)
	h.open(118, 30)
	h.ticks(120)
	out := uitest.Strip(h.body(118, 30))
	if !strings.Contains(out, "✓") && !strings.Contains(out, "✕") && !strings.Contains(out, "FREEZE") {
		t.Fatalf("no chip on the road:\n%s", out)
	}
}

func TestRecordsBestOffTheUIGoroutine(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.play()
	cmd := h.v.afterStep()
	if cmd == nil {
		t.Fatal("no record command")
	}
	score := h.v.game.Snapshot().Score
	if got := state.NewBest(h.bestPath).Get("friday"); got != 0 {
		t.Fatalf("score written inside Update: %d", got)
	}
	cmd()
	if got := state.NewBest(h.bestPath).Get("friday"); got != score {
		t.Fatalf("recorded %d, want %d", got, score)
	}
	if h.v.shown != cardOver || h.v.afterStep() != nil {
		t.Fatal("game over must show its card and record once")
	}
	out := uitest.Strip(h.body(118, 30))
	if score > 0 && !strings.Contains(out, "new best") {
		t.Fatalf("no new best:\n%s", out)
	}
}

func TestNoBestStoreHidesBest(t *testing.T) {
	h := newHarness(t)
	h.v.deps.Best = nil
	h.open(118, 30)
	h.play()
	if cmd := h.v.afterStep(); cmd != nil {
		t.Fatal("recording without a store")
	}
	if out := uitest.Strip(h.body(118, 30)); strings.Contains(out, "best") {
		t.Fatalf("best shown without a store:\n%s", out)
	}
}

func TestCheckScreen(t *testing.T) {
	h := newHarness(t)
	h.ticks(100)
	uitest.CheckScreen(t, h.v.View)
	h.key(" ")
	uitest.CheckScreen(t, h.v.View)
	h.end(model.StatusSuccess)
	uitest.CheckScreen(t, h.v.View)
	h.key("r")
	h.play()
	h.v.afterStep()
	uitest.CheckScreen(t, h.v.View)
}
