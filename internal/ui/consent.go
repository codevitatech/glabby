package ui

import (
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/app"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/consent"
)

const (
	// consentPaintGrace is how long the notice must have been on screen
	// before a key can answer it: a key queued or typed before the user could
	// read it is not an answer.
	consentPaintGrace = time.Second
	// consentQuiet is how long the keyboard must have been silent: a held key
	// (auto-repeat, an enter left over from a confirm dialog) keeps being swallowed,
	// before the notice and for as long after it closes.
	consentQuiet = 300 * time.Millisecond
	// consentAfterClose is how long keys are swallowed after the answer, at
	// least: a held key repeats first after about 500 ms, which is longer than
	// the quiet above, so quiet alone would let the first repeat through.
	consentAfterClose = time.Second
	// consentAfterIgnored is the silence asked for after an ignored enter, n or esc:
	// a held key repeats first after 250 to 660 ms, longer than consentQuiet, so
	// one early press that is held would answer by itself.
	consentAfterIgnored = time.Second
)

// ConsentError is a failure of the save hook whose text is fixed and safe to
// show in the toast; any other error shows a generic text.
type ConsentError string

func (e ConsentError) Error() string { return string(e) }

// consentGate is the first-start telemetry notice. It waits (pending) until
// the first real screen is up, then holds the keyboard until answered.
type consentGate struct {
	save     func(on bool) error // runs in a tea.Cmd: it locks and writes files
	modal    *consent.Modal      // non-nil while the notice is open
	pending  bool
	closing  bool // answered; held keys are still swallowed
	closedAt time.Time
	now      func() time.Time
	painted  time.Time // first frame that showed the notice at a usable size
	lastKey  time.Time // the latest key seen while the gate was active
	ignored  time.Time // the latest enter, n or esc that came too early to answer
	// An answer is tentative for consentQuiet: another key in between cancels it.
	tentative consent.Result
	tentKey   string
	seq       int
	tick      func(d time.Duration, f func() tea.Msg) tea.Cmd
}

// consentCommitMsg ends the quiet wait of a tentative answer.
type consentCommitMsg struct{ seq int }

// WithConsent makes the shell ask the first-start telemetry notice once. save
// stores the answer (config first, then the counter) and runs off the UI
// goroutine. The caller passes it only when the notice is due.
func WithConsent(save func(on bool) error) ShellOption {
	return func(s *Shell) {
		if save != nil {
			s.consent = &consentGate{save: save, pending: true, now: time.Now, tick: realTick}
		}
	}
}

// armConsent opens the notice when it is due: the project picker (no
// project yet), the palette, a focused input or another modal must not be
// interrupted or swallow its keys. Called on every tick.
func (s *Shell) armConsent() {
	g := s.consent
	if g == nil || !g.pending || s.tooSmall() {
		return
	}
	if s.paletteOpen || s.deps.Project == "" || s.top() == nil {
		return
	}
	if c, ok := s.top().(InputCapturer); ok && c.CapturingInput() {
		return
	}
	g.pending, g.modal = false, consent.New()
	g.painted = time.Time{}
}

func realTick(d time.Duration, f func() tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return f() })
}

// noticeShown reports whether the whole box, its buttons included, is on screen.
func (s *Shell) noticeShown() bool {
	return s.consent.modal != nil && s.consent.modal.Shown(s.width, s.height-chromeRows)
}

func (s *Shell) tooSmall() bool { return s.width < minWidth || s.height < minHeight }

// consentActive reports whether keys go to the gate: while the notice is
// open and while a held key may still be arriving after it closed.
func (s *Shell) consentActive() bool {
	return s.consent != nil && (s.consent.modal != nil || s.consent.closing)
}

// consentKey decides what a key means while the gate is active. Only a key
// that comes after the notice was painted for a second and after 300 ms of
// keyboard silence can answer; every other key is swallowed and restarts the
// silence, and an enter, n or esc that came too early asks for a second of it.
// After the answer keys are swallowed for at least a second and until the
// keyboard has been quiet again. Below the minimum size nothing is visible, so
// nothing answers.
func (s *Shell) consentKey(m tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := s.consent
	if m.String() == "ctrl+c" { // quitting drops a pending answer: its commit tick must not save
		g.tentative, g.seq = consent.None, g.seq+1
		return s, tea.Quit
	}
	now := g.now()
	if g.tentative != consent.None { // a second key inside the quiet wait: not a deliberate answer
		g.cancelTentative(now)
		return s, nil
	}
	// No key yet since the notice opened: the paint grace covers that time.
	quiet := g.lastKey.IsZero() || now.Sub(g.lastKey) >= consentQuiet
	g.lastKey = now
	if g.closing {
		// A second since the answer and a quiet keyboard: the held key is
		// gone and this one is for the app.
		if quiet && now.Sub(g.closedAt) >= consentAfterClose {
			g.closing = false
			return s.key(m)
		}
		return s, nil
	}
	if !s.visible() {
		return s, nil // nothing was visible yet: nothing to say
	}
	// A fixed hint for an ignored enter, n or esc, cleared by any other key. It is
	// not an answer.
	answerKey := g.modal.Ignored(m)
	settled := g.ignored.IsZero() || now.Sub(g.ignored) >= consentAfterIgnored
	if now.Sub(g.painted) < consentPaintGrace || !quiet || !settled {
		if answerKey {
			g.ignored = now
		}
		return s, nil
	}
	res := g.modal.Update(m)
	if res == consent.None {
		return s, nil
	}
	// Tentative: it counts only if the keyboard stays quiet for consentQuiet.
	g.tentative, g.tentKey, g.seq = res, m.String(), g.seq+1
	seq := g.seq
	return s, g.tick(consentQuiet, func() tea.Msg { return consentCommitMsg{seq} })
}

// visible reports whether the whole notice has been drawn. When it is hidden or
// clipped the paint grace starts over.
func (s *Shell) visible() bool {
	if s.tooSmall() || !s.noticeShown() {
		s.consent.painted = time.Time{}
		return false
	}
	return !s.consent.painted.IsZero()
}

// cancelTentative drops a tentative answer because another key came: it asks
// for a second of silence and shows the hint.
func (g *consentGate) cancelTentative(now time.Time) {
	g.tentative, g.seq = consent.None, g.seq+1
	g.lastKey, g.ignored = now, now
	g.modal.Wait(g.tentKey)
}

// consentCommit closes the notice when its tentative answer survived the quiet
// wait and is still fully on screen.
func (s *Shell) consentCommit(m consentCommitMsg) tea.Cmd {
	g := s.consent
	if g == nil || g.modal == nil || g.tentative == consent.None || m.seq != g.seq {
		return nil
	}
	res := g.tentative
	g.tentative = consent.None
	if s.tooSmall() || !s.noticeShown() {
		g.painted = time.Time{}
		return nil
	}
	g.modal, g.closing, g.closedAt = nil, true, g.now()
	return consentSaveCmd(g.save, res == consent.Yes)
}

// consentSaveCmd saves the answer off the UI goroutine and toasts the result.
func consentSaveCmd(save func(on bool) error, on bool) tea.Cmd {
	return func() tea.Msg {
		if err := save(on); err != nil {
			var ce ConsentError
			if errors.As(err, &ce) {
				return ToastMsg{Text: ce.Error()}
			}
			return ToastMsg{Text: "could not save the telemetry choice"}
		}
		if on {
			return ToastMsg{Text: "✓ usage counts on · turn off: " + app.Name + " telemetry off"}
		}
		return ToastMsg{Text: "○ usage counts off · nothing was counted or sent"}
	}
}

// consentOverlay draws the notice over the body rows and starts the paint
// grace period at the first frame that shows it.
func (s *Shell) consentOverlay(body []string) {
	g := s.consent
	if g == nil || g.modal == nil {
		return
	}
	if g.painted.IsZero() && s.noticeShown() {
		g.painted = g.now()
	}
	if !s.noticeShown() { // buttons clipped: nothing is answerable
		g.painted = time.Time{}
	}
	g.modal.Overlay(body, s.width)
}

// consentHidden is called when the terminal is too small to show anything: the
// paint grace starts over once the size returns.
func (s *Shell) consentHidden() {
	if g := s.consent; g != nil {
		g.painted = time.Time{}
		if g.modal != nil {
			g.modal.ClearHint()
		}
	}
}
