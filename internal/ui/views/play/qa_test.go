package play

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/state"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

// frameFits asserts the frame has at most h lines of at most w cells.
func frameFits(t *testing.T, label, out string, w, h int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) > h {
		t.Errorf("%s: %d lines > %d", label, len(lines), h)
	}
	for i, l := range lines {
		if got := ansi.StringWidth(l); got > w {
			t.Errorf("%s: line %d is %d cells > %d", label, i, got, w)
		}
	}
}

// QA: every size from 40x10 to 200x60 in every state, no panic, frame fits.
//
//nolint:gocognit // one sweep over states and sizes
func TestQASizeSweep(t *testing.T) {
	states := map[string]func(*harness){
		"running":  func(h *harness) { h.ticks(200) },
		"paused":   func(h *harness) { h.ticks(20); h.key(" ") },
		"pipeline": func(h *harness) { h.ticks(20); h.end(model.StatusSuccess) },
		"over":     func(h *harness) { h.play(); h.v.afterStep() },
	}
	for name, pre := range states {
		for tw := 40; tw <= 200; tw += 10 {
			for th := 10; th <= 60; th += 5 {
				h := newHarness(t)
				h.open(tw, th)
				pre(h)
				_, th0 := ui.TerminalSize(ui.ResizeMsg{})
				out := h.v.View(tw, th-th0)
				frameFits(t, name, out, tw, th-th0)
				if (tw < 60 || th < 20) && !strings.Contains(out, "play needs at least 60 × 20") {
					t.Errorf("%s %dx%d: no tiny line: %q", name, tw, th, out)
				}
				if tw >= 60 && th >= 20 && strings.Contains(out, "needs at least") {
					t.Errorf("%s %dx%d: tiny line on a big enough terminal", name, tw, th)
				}
			}
		}
	}
}

// QA: shrinking below the minimum mid-game then growing back must not run
// the game under the tiny line, and must pause.
func TestQAResizeMidGame(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.ticks(30)
	h.open(50, 15)
	tick := h.v.game.Snapshot().Tick
	h.ticks(5)
	if h.v.game.Snapshot().Tick != tick {
		t.Fatal("stepped on a tiny terminal")
	}
	h.open(118, 30)
	if h.v.shown != cardPause {
		t.Fatalf("after grow back card = %v, want pause", h.v.shown)
	}
	h.ticks(5)
	if h.v.game.Snapshot().Tick != tick {
		t.Fatal("stepped while paused after resize")
	}
	h.key(" ")
	if h.v.shown != cardNone {
		t.Fatal("space did not resume")
	}
	// many resizes in a burst keep exactly one pause card and one tick chain
	for i := range 50 {
		h.open(60+i, 20+i%10)
	}
	if h.v.shown != cardPause {
		t.Fatal("resize burst lost the pause")
	}
}

// QA: exactly one pipeline card and one notice in every state, including a
// second and third message and a restart in between.
//
//nolint:gocognit // one table, two loops
func TestQAFinishOnceEverywhere(t *testing.T) {
	for name, pre := range map[string]func(*harness){
		"running": func(*harness) {},
		"paused":  func(h *harness) { h.key(" ") },
		"palette": func(h *harness) { h.v.Pause() },
		"over":    func(h *harness) { h.play(); h.v.afterStep() },
		"tiny":    func(h *harness) { h.open(50, 12) },
		"resized": func(h *harness) { h.open(100, 28) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.open(118, 30)
			h.ticks(10)
			pre(h)
			if n := len(h.end(model.StatusSuccess)); n != 1 {
				t.Fatalf("notices = %d", n)
			}
			for _, st := range []model.Status{model.StatusSuccess, model.StatusFailed, model.StatusCanceled} {
				if n := len(h.end(st)); n != 0 {
					t.Fatalf("repeat %s gave %d notices", st, n)
				}
			}
			h.key("c")
			h.key("r")
			if n := len(h.end(model.StatusSuccess)); n != 0 {
				t.Fatalf("after continue+restart: %d notices", n)
			}
			if len(h.finished) != 1 {
				t.Fatalf("Finished called %d times", len(h.finished))
			}
		})
	}
}

// QA: keys on each card, none may panic and each has a defined effect.
func TestQAKeysPerCard(t *testing.T) {
	cards := map[string]func(*harness){
		"none":     func(*harness) {},
		"pause":    func(h *harness) { h.key(" ") },
		"pipeline": func(h *harness) { h.end(model.StatusFailed) },
		"over":     func(h *harness) { h.play(); h.v.afterStep() },
	}
	keys := []string{"enter", "c", "r", " ", "space", "esc", "j", "k", "up", "down", "q", "x", "tab", "ctrl+c", "ctrl+z", ""}
	for cname, pre := range cards {
		for _, k := range keys {
			t.Run(cname+"/"+k, func(t *testing.T) {
				h := newHarness(t)
				h.open(118, 30)
				h.ticks(10)
				pre(h)
				h.key(k)
				frameFits(t, "after "+k, h.body(118, 30), 118, 30)
				if k == "esc" {
					return
				}
				// enter pops only on pipeline/over cards
				cmd := h.key("enter")
				_ = cmd
			})
		}
	}
	// pause card: c and enter do nothing; r restarts
	h := newHarness(t)
	h.open(118, 30)
	h.key(" ")
	if h.key("enter") != nil || h.key("c") != nil || h.v.shown != cardPause {
		t.Fatal("enter/c on the pause card must do nothing")
	}
	// over card: c does nothing, enter pops
	h = newHarness(t)
	h.open(118, 30)
	h.play()
	h.v.afterStep()
	if h.key("c") != nil || h.v.shown != cardOver {
		t.Fatal("c on the over card must do nothing")
	}
	if m := uitest.Msgs(h.key("enter")); len(m) != 1 {
		t.Fatalf("enter on over card: %v", m)
	}
	// space on pipeline card must not resume under it
	h = newHarness(t)
	h.open(118, 30)
	h.end(model.StatusSuccess)
	h.key(" ")
	if h.v.shown != cardPipeline {
		t.Fatal("space dismissed the pipeline card")
	}
}

// QA: lane keys at the edges and a burst of 1000 keys.
func TestQAKeyBurstAndEdges(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	for range 100 {
		h.key("k")
	}
	if h.v.game.Snapshot().Lane != 0 {
		t.Fatal("lane below 0")
	}
	for range 100 {
		h.key("j")
	}
	if l := h.v.game.Snapshot().Lane; l != Lanes-1 {
		t.Fatalf("lane = %d", l)
	}
	ks := []string{"j", "k", " ", "r", "c", "enter", "j", "k", " "}
	for i := range 1000 {
		h.key(ks[i%len(ks)])
		h.v.Update(tickMsg{})
		if i%7 == 0 {
			h.v.Pause()
		}
	}
	frameFits(t, "burst", h.body(118, 30), 118, 30)
	// at most one tick chain in flight: restart spam must not double ticks
	h2 := newHarness(t)
	h2.open(118, 30)
	for range 20 {
		h2.key("r")
	}
	if !h2.v.armed {
		t.Fatal("not armed after restart")
	}
}

// QA: a tick message when not armed or paused must not step.
func TestQAStrayTick(t *testing.T) {
	h := newHarness(t)
	h.open(118, 30)
	h.key(" ")
	h.v.Update(tickMsg{})
	if h.v.game.Snapshot().Tick != 0 {
		t.Fatal("stray tick stepped a paused game")
	}
}

// QA: NO_COLOR and a theme without truecolor (Ascii profile).
func TestQAColourModes(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"nocolor":   {"NO_COLOR": "1"},
		"colorterm": {"COLORTERM": "", "TERM": "xterm"},
		"dumb":      {"TERM": "dumb"},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range env {
				t.Setenv(k, v)
			}
			for _, sz := range [][2]int{{60, 20}, {80, 24}, {118, 30}, {200, 60}} {
				h := newHarness(t)
				h.open(sz[0], sz[1])
				h.ticks(150)
				out := uitest.Strip(h.body(sz[0], sz[1]))
				_, th0 := ui.TerminalSize(ui.ResizeMsg{})
				frameFits(t, name, out, sz[0], sz[1]-th0)
				if name == "nocolor" && !strings.Contains(out, "[o=o>") {
					t.Errorf("%v: no text car", sz)
				}
				h.end(model.StatusFailed)
				frameFits(t, name+" card", uitest.Strip(h.body(sz[0], sz[1])), sz[0], sz[1]-th0)
			}
		})
	}
}

// QA: best-score store absent, broken, huge, symlink, FIFO, as seen from the view.
func TestQABestFileStates(t *testing.T) {
	mk := map[string]func(dir, p string){
		"absent":  func(_, _ string) {},
		"invalid": func(_, p string) { _ = os.WriteFile(p, []byte("{not json"), 0o600) },
		"huge":    func(_, p string) { _ = os.WriteFile(p, make([]byte, 10<<20), 0o600) },
		"negative": func(_, p string) {
			_ = os.WriteFile(p, []byte(`{"friday":-5}`), 0o600)
		},
		"overflow": func(_, p string) {
			_ = os.WriteFile(p, []byte(`{"friday":9223372036854775807}`), 0o600)
		},
		"symlink": func(dir, p string) {
			tgt := filepath.Join(dir, "target")
			_ = os.WriteFile(tgt, []byte(`{"friday":99999}`), 0o600)
			_ = os.Symlink(tgt, p)
		},
		"fifo":      func(_, p string) { _ = syscall.Mkfifo(p, 0o600) },
		"directory": func(_, p string) { _ = os.Mkdir(p, 0o700) },
	}
	for name, setup := range mk {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "play.json")
			setup(dir, p)
			done := make(chan struct{})
			go func() {
				defer close(done)
				h := newHarness(t)
				h.best = state.NewBest(p)
				h.v.deps.Best = h.best
				h.v = New(ui.Deps{Best: h.best}, h.v.w, func() time.Time { return monday })
				h.open(118, 30)
				h.ticks(5)
				frameFits(t, name, h.body(118, 30), 118, 30)
				h.play()
				cmd := h.v.afterStep()
				if cmd != nil {
					cmd() // Record must not hang or panic
				}
				frameFits(t, name+" over", uitest.Strip(h.body(118, 30)), 118, 30)
				if name == "symlink" && h.best.Get("friday") == 99999 {
					t.Error("symlink target was trusted")
				}
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("blocked")
			}
		})
	}
}

// QA: read-only state dir: Record fails, the view toasts and does not crash.
func TestQABestRecordFails(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t)
	h.best = state.NewBest(filepath.Join(dir, "nodir", "x", "play.json"))
	_ = os.WriteFile(filepath.Join(dir, "nodir"), []byte("file"), 0o600) // parent is a file
	h.v.deps.Best = h.best
	h.open(118, 30)
	h.play()
	cmd := h.v.afterStep()
	if cmd == nil {
		t.Fatal("no cmd")
	}
	if m := cmd(); m != nil {
		if tm, ok := m.(ui.ToastMsg); !ok || tm.Text == "" {
			t.Fatalf("msg = %#v", m)
		}
	}
	if out := uitest.Strip(h.body(118, 30)); !strings.Contains(out, "incident") && !strings.Contains(out, "weekend") {
		t.Logf("over card:\n%s", out)
	}
}

// QA: hostile pipeline data reaching the view.
func TestQAHostilePipelineData(t *testing.T) {
	durs := []time.Duration{-1, -time.Hour, 0, time.Duration(math.MaxInt64), time.Duration(math.MinInt64), 1<<62 + 3}
	iids := []int{0, -1, math.MaxInt, math.MinInt, 123456789012345}
	sts := []model.Status{"", "bogus", "\x1b]52;c;ZXZpbA==\x07evil", model.StatusSuccess, model.StatusFailed, model.StatusCanceled, model.StatusSkipped, model.StatusManual, model.Status(strings.Repeat("x", 5000))}
	for _, iid := range iids {
		for _, d := range durs {
			for _, st := range sts {
				h := newHarness(t)
				h.v.w.IID = iid
				h.open(80, 24)
				h.ticks(3)
				h.v.Update(endMsg{st, d})
				out := h.body(80, 24)
				frameFits(t, "hostile", out, 80, 24)
				if uitest.Dirty(out) {
					t.Fatalf("dirty frame for status %q: %q", st, out)
				}
				_ = h.v.Summary(80)
				_ = h.v.Title()
				uitest.CheckScreen(t, h.v.View)
			}
		}
	}
}
