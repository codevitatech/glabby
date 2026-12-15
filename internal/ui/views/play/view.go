// Package play is the Labs game shown while a pipeline runs.
package play

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

const (
	tickEvery = 100 * time.Millisecond
	gameName  = "friday"
)

var (
	_ ui.Pauser     = (*View)(nil)
	_ ui.Summarizer = (*View)(nil)
)

// tickMsg drives one game step.
type tickMsg struct{}

// View is Friday 17:00 over a watched pipeline. It polls nothing: the only
// subscription is the graph's own job.
type View struct {
	deps ui.Deps
	w    ui.PipelineWatch
	now  func() time.Time

	seed   uint32
	game   *Game
	width  int // body size from the last ResizeMsg (0: not yet known)
	height int
	shown  cardKind
	armed  bool // a tick command is in flight

	best     int
	newBest  bool
	recorded bool

	pipeDone   bool
	lastStatus model.Status // the watched pipeline's latest status
	pipeStatus model.Status
	pipeDur    time.Duration
}

// New builds the game view over the watched pipeline (Deps.NewPlay).
func New(d ui.Deps, w ui.PipelineWatch, now func() time.Time) *View {
	if now == nil {
		now = time.Now
	}
	v := &View{deps: d, w: w, now: now, lastStatus: w.Start, seed: uint32(now().UnixNano() & 0xffffffff)}
	if d.Best != nil {
		v.best = d.Best.Get(gameName)
	}
	v.game = NewGame(v.seed, v.roadWidth())
	return v
}

// roadWidth is the width the game is laid out for: the terminal's when known.
func (v *View) roadWidth() int {
	if v.width > 0 {
		return max(v.width, 20)
	}
	return 118
}

func (v *View) tiny() bool {
	if v.width == 0 && v.height == 0 {
		return false
	}
	return v.tooSmall(v.width, v.height)
}

func (v *View) tooSmall(w, h int) bool {
	tw, th := ui.TerminalSize(ui.ResizeMsg{Width: w, Height: h})
	return tw < minW || th < minH
}

func (v *View) running() bool {
	return v.shown == cardNone && v.game.Snapshot().Over == "" && !v.tiny()
}

// arm starts the 100 ms tick when the game runs and none is pending.
func (v *View) arm() tea.Cmd {
	if v.armed || !v.running() {
		return nil
	}
	v.armed = true
	return tea.Tick(tickEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

// Init implements ui.View.
func (v *View) Init() tea.Cmd { return v.arm() }

// Pause stops the game under the pause card (palette opened, resize).
func (v *View) Pause() {
	if v.shown == cardNone && v.game.Snapshot().Over == "" {
		v.shown = cardPause
	}
}

func (v *View) restart() tea.Cmd {
	v.seed++
	v.game = NewGame(v.seed, v.roadWidth())
	v.shown, v.recorded, v.newBest = cardNone, false, false
	return v.arm()
}

// Update implements ui.View.
func (v *View) Update(msg tea.Msg) (ui.View, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		return v, v.key(m)
	case ui.ResizeMsg:
		v.width, v.height = m.Width, m.Height
		if v.game.Snapshot().Tick == 0 {
			v.game = NewGame(v.seed, v.roadWidth())
		} else {
			v.Pause()
		}
		return v, v.arm()
	case tickMsg:
		v.armed = false
		if !v.running() {
			return v, nil
		}
		v.game.Step()
		return v, tea.Batch(v.afterStep(), v.arm())
	}
	st, dur, ok := v.watchStatus(msg)
	if !ok {
		return v, nil
	}
	var apply tea.Cmd
	if v.w.Apply != nil {
		apply = v.w.Apply(msg)
	}
	first := v.lastStatus == ""
	wasTerminal := v.lastStatus.Terminal()
	v.lastStatus = st
	if st.Terminal() && !wasTerminal && !first && !v.pipeDone {
		v.pipelineEnded(st, dur)
	}
	return v, apply
}

func (v *View) watchStatus(msg tea.Msg) (model.Status, time.Duration, bool) {
	if v.w.Status == nil {
		return "", 0, false
	}
	return v.w.Status(msg)
}

// pipelineEnded shows the pipeline card, once. The finish notice is not sent
// here: it comes from the graph view's applyGraph (PipelineWatch.Apply).
func (v *View) pipelineEnded(st model.Status, dur time.Duration) {
	v.pipeDone, v.pipeStatus, v.pipeDur = true, st, dur
	v.shown = cardPipeline
}

// afterStep handles the end of the game: bonus, best score, card.
func (v *View) afterStep() tea.Cmd {
	s := v.game.Snapshot()
	if s.Over == "" || v.recorded {
		return nil
	}
	v.recorded = true
	t := v.now()
	v.game.Finish(t.Weekday() == time.Friday && t.Hour() == 16)
	score := v.game.Snapshot().Score
	if v.deps.Best == nil {
		v.shown = cardOver
		return nil
	}
	if v.newBest = score > v.best; v.newBest {
		v.best = score
	}
	v.shown = cardOver
	b := v.deps.Best
	return func() tea.Msg {
		if _, err := b.Record(gameName, score); err != nil {
			return ui.ToastMsg{Text: "best score not saved"}
		}
		return nil
	}
}

func (v *View) pop() tea.Cmd { return func() tea.Msg { return ui.PopMsg{} } }

func (v *View) key(m tea.KeyMsg) tea.Cmd {
	k := m.String()
	switch {
	case k == "esc":
		return v.pop()
	case v.tiny():
		return nil
	case k == "r":
		return v.restart()
	case v.shown == cardNone:
		v.playKey(k)
	case v.shown == cardPause && (k == " " || k == "space"):
		v.shown = cardNone
		return v.arm()
	case v.shown == cardPipeline && k == "c":
		v.shown = cardNone
		if v.game.Snapshot().Over != "" {
			v.shown = cardOver
		}
		return v.arm()
	case (v.shown == cardPipeline || v.shown == cardOver) && k == "enter":
		return v.pop()
	}
	return nil
}

// playKey handles the keys of a running game.
func (v *View) playKey(k string) {
	switch k {
	case "j", "down":
		v.game.Lane(1)
	case "k", "up":
		v.game.Lane(-1)
	case " ", "space":
		v.Pause()
	}
}

// View implements ui.View.
func (v *View) View(width, height int) string {
	if v.tooSmall(width, height) {
		tw, th := ui.TerminalSize(ui.ResizeMsg{Width: width, Height: height})
		return ansi.Truncate(fmt.Sprintf("play needs at least %d × %d (now %d × %d)", minW, minH, tw, th), width, "")
	}
	s := v.game.Snapshot()
	lines := append([]string{hud(s, width, v.best, v.deps.Best != nil)}, scene(s, width, height)...)
	base := strings.Join(lines, "\n")
	if box := v.card(); box != "" {
		base = ui.Overlay(base, box, width, height)
	}
	return base
}

// Title implements ui.View.
func (v *View) Title() string { return "play" }

// Hints implements ui.View. The shell adds its own ":" and "esc" hints.
func (v *View) Hints() []ui.Hint {
	return []ui.Hint{
		{Key: "j/k", Label: "lane", Prio: 3},
		{Key: "space", Label: "pause", Prio: 3},
		{Key: "r", Label: "restart", Prio: 2},
	}
}

// Subscriptions implements ui.View: the graph's job, unchanged.
func (v *View) Subscriptions() []poller.Job { return []poller.Job{v.w.Job} }

// Summary implements ui.Summarizer: the watched pipeline's latest status.
func (v *View) Summary(int) string {
	st := v.lastStatus
	if st == "" {
		st = model.StatusRunning
	}
	return theme.StatusStyle(st).Render(statusWord(st))
}
