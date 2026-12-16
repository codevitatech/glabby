package ui

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

type saveLog struct {
	mu    sync.Mutex
	calls []bool
	err   error
}

func (l *saveLog) save(on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, on)
	return l.err
}

func (l *saveLog) got() []bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]bool(nil), l.calls...)
}

// fakeClock is the gate's injected clock.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type consentRig struct {
	s    *Shell
	v    *fakeView
	l    *saveLog
	clk  *fakeClock
	cmds []tea.Cmd
}

func newRig(t *testing.T, project string, v *fakeView) *consentRig {
	t.Helper()
	r := &consentRig{v: v, l: &saveLog{}, clk: &fakeClock{t: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)}}
	mod := Module{Name: "x", New: func(Deps) View { return v }}
	r.s = NewShell(Deps{Project: project}, []Module{mod}, "x", nil, WithConsent(r.l.save))
	r.s.consent.now = r.clk.now
	r.s.consent.tick = func(_ time.Duration, f func() tea.Msg) tea.Cmd { return f } // the quiet wait elapses when the cmd runs
	r.s.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return r
}

func (r *consentRig) tick() { r.s.Update(TickMsg{}) }

func (r *consentRig) isOpen() bool { return r.s.consent.modal != nil }

// ready opens the question, paints it and lets the grace periods pass.
func (r *consentRig) ready() {
	r.tick()
	r.s.View()
	r.clk.advance(2 * time.Second)
}

// press sends a key and runs the command it returns, feeding the result back.
func (r *consentRig) press(k tea.Msg) {
	_, cmd := r.s.Update(k)
	r.run(cmd)
}

// run executes a command and feeds its message back, following the commands
// that come out (the quiet wait, then the save).
func (r *consentRig) run(cmd tea.Cmd) {
	for range 4 {
		if cmd == nil {
			return
		}
		msg := cmd()
		if msg == nil {
			return
		}
		_, cmd = r.s.Update(msg)
	}
}

func (r *consentRig) viewKeys() int {
	n := 0
	for _, m := range r.v.got {
		if _, ok := m.(tea.KeyMsg); ok {
			n++
		}
	}
	return n
}

func TestConsentAppearsOnceTheFirstScreenIsUp(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "pipelines"})
	if r.isOpen() {
		t.Fatal("open before the first tick")
	}
	r.tick()
	if !r.isOpen() {
		t.Fatal("not open after the first screen is up")
	}
	if out := uitest.Strip(r.s.View()); !strings.Contains(out, "anonymous usage counts are on") {
		t.Fatalf("modal not drawn:\n%s", out)
	}
}

func TestConsentWaitsForTheProjectPicker(t *testing.T) {
	r := newRig(t, "", &fakeView{title: "picker"})
	r.tick()
	if r.isOpen() {
		t.Fatal("the question must not interrupt the project picker")
	}
	r.s.deps.Project = "g/p"
	r.tick()
	if !r.isOpen() {
		t.Fatal("not open once a project is chosen")
	}
}

func TestConsentNeverOnTopOfACapturingView(t *testing.T) {
	v := &fakeView{title: "form", capture: true}
	r := newRig(t, "g/p", v)
	r.tick()
	if r.isOpen() {
		t.Fatal("shown over a view that captures input")
	}
	r.press(uitest.Key("enter"))
	if r.viewKeys() == 0 {
		t.Fatal("the capturing view did not get its key")
	}
	v.capture = false
	r.tick()
	if !r.isOpen() {
		t.Fatal("not shown once the input is released")
	}
}

func TestConsentNotOverThePalette(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.press(uitest.Key(":"))
	r.tick()
	if r.isOpen() {
		t.Fatal("shown over the open palette")
	}
}

func TestConsentSavesInACmdNotInUpdate(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	_, cmd := r.s.Update(uitest.Key("enter"))
	if len(r.l.got()) != 0 || !r.isOpen() {
		t.Fatal("the answer is tentative: nothing saved and still open until the quiet wait ends")
	}
	_, cmd = r.s.Update(cmd()) // the quiet wait ends
	if len(r.l.got()) != 0 {
		t.Fatal("save ran inside Update")
	}
	if r.isOpen() {
		t.Fatal("still open after the answer")
	}
	if msg := cmd(); msg != nil {
		r.s.Update(msg)
	}
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("saves = %v, want [true]", got)
	}
	if r.s.toast != "✓ usage counts on · turn off: glabby telemetry off" {
		t.Fatalf("toast %q", r.s.toast)
	}
}

// An enter followed at once by another key (a stalled event loop, a paste that
// starts with CR) is a burst, not an answer.
func TestNoticeBurstAfterEnterCancels(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	_, commit := r.s.Update(uitest.Key("enter"))
	r.press(uitest.Key("f")) // same instant
	r.run(commit)            // the wait ends; the answer was cancelled
	if got := r.l.got(); len(got) != 0 || !r.isOpen() {
		t.Fatalf("a burst answered: saves %v open %v", got, r.isOpen())
	}
	if !strings.Contains(r.text(), "wait a second, then press enter") {
		t.Fatalf("no hint after the cancelled answer:\n%s", r.text())
	}
	// A deliberate enter after the silence still works.
	r.clk.advance(consentAfterIgnored)
	r.press(uitest.Key("enter"))
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("saves %v, want one yes", got)
	}
}

func TestNoticeEnterAloneCommitsAfterTheWait(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	_, commit := r.s.Update(uitest.Key("enter"))
	if len(r.l.got()) != 0 {
		t.Fatal("saved before the quiet wait ended")
	}
	r.run(commit)
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("saves %v, want one yes", got)
	}
}

// ctrl+c inside the quiet wait quits without saving: the commit tick that was
// already on its way finds no pending answer.
func TestNoticeCtrlCCancelsAPendingAnswer(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	_, commit := r.s.Update(uitest.Key("enter"))
	if _, quit := r.s.Update(tea.KeyMsg{Type: tea.KeyCtrlC}); quit == nil {
		t.Fatal("ctrl+c did not quit")
	}
	r.run(commit)
	if got := r.l.got(); len(got) != 0 {
		t.Fatalf("saves %v after ctrl+c, want none", got)
	}
}

// At the minimum size the whole notice, buttons included, is on screen and
// can be answered.
func TestNoticeFitsTheMinimumSize(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.s.Update(tea.WindowSizeMsg{Width: minWidth, Height: minHeight})
	r.tick()
	r.s.View()
	out := r.text()
	for _, want := range []string{"turn off", "ok, continue", "anonymous usage counts are on"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing at %dx%d:\n%s", want, minWidth, minHeight, out)
		}
	}
	r.clk.advance(2 * time.Second)
	r.press(uitest.Key("enter"))
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("saves %v, want one yes", got)
	}
}

func TestNoticeEnterAndEscSaveOn(t *testing.T) {
	for _, k := range []string{"enter", "esc"} {
		t.Run(k, func(t *testing.T) {
			r := newRig(t, "g/p", &fakeView{title: "v"})
			r.ready()
			r.press(uitest.Key(k))
			if got := r.l.got(); len(got) != 1 || !got[0] {
				t.Fatalf("saves = %v, want [true]", got)
			}
		})
	}
}

func TestNoticeOnlyNSavesOff(t *testing.T) {
	for _, k := range []string{"n", "N"} {
		t.Run(k, func(t *testing.T) {
			r := newRig(t, "g/p", &fakeView{title: "v"})
			r.ready()
			r.press(uitest.Key(k))
			if got := r.l.got(); len(got) != 1 || got[0] {
				t.Fatalf("saves = %v, want [false]", got)
			}
		})
	}
	// Any other key answers nothing, including y.
	for _, k := range []string{"y", "Y", "l", "right", "tab", "space", "q"} {
		r := newRig(t, "g/p", &fakeView{title: "v"})
		r.ready()
		r.press(uitest.Key(k))
		if got := r.l.got(); len(got) != 0 || !r.isOpen() {
			t.Fatalf("%q answered: %v", k, got)
		}
	}
}

func TestNoticeToasts(t *testing.T) {
	cases := []struct {
		key, want string
	}{
		{"enter", "✓ usage counts on · turn off: glabby telemetry off"},
		{"esc", "✓ usage counts on · turn off: glabby telemetry off"},
		{"n", "○ usage counts off · nothing was counted or sent"},
	}
	for _, tc := range cases {
		r := newRig(t, "g/p", &fakeView{title: "v"})
		r.ready()
		r.press(uitest.Key(tc.key))
		if r.s.toast != tc.want {
			t.Errorf("%s: toast %q, want %q", tc.key, r.s.toast, tc.want)
		}
	}
}

func TestConsentIgnoresPasteAndOtherKeys(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	for _, k := range []tea.Msg{uitest.Paste("n"), uitest.Paste("\n"), uitest.Paste(uitest.HostilePaste), uitest.Key("q"), uitest.Key(":")} {
		r.press(k)
		r.clk.advance(time.Second)
	}
	if !r.isOpen() || len(r.l.got()) != 0 {
		t.Fatalf("a paste or stray key answered: open=%v saves=%v", r.isOpen(), r.l.got())
	}
	if r.viewKeys() != 0 || r.s.paletteOpen {
		t.Fatal("a key leaked to the view or the palette while the question is open")
	}
}

func TestConsentIgnoresKeysBeforeItIsPainted(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.tick() // armed, never drawn
	r.clk.advance(5 * time.Second)
	r.press(uitest.Key("enter")) // a key queued before the first frame
	if !r.isOpen() || len(r.l.got()) != 0 {
		t.Fatalf("answered before the question was drawn: %v", r.l.got())
	}
}

func TestConsentIgnoresKeysInTheFirstSecond(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.tick()
	r.s.View() // painted
	r.clk.advance(consentPaintGrace - time.Millisecond)
	r.press(uitest.Key("enter"))
	if !r.isOpen() || len(r.l.got()) != 0 {
		t.Fatalf("answered %v inside the paint grace", r.l.got())
	}
	r.clk.advance(consentAfterIgnored)
	r.press(uitest.Key("enter"))
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("a deliberate enter after the grace did not answer: %v", got)
	}
}

func TestConsentNeedsAQuietKeyboard(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	r.press(uitest.Key("x"))
	r.clk.advance(consentQuiet - time.Millisecond)
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 0 {
		t.Fatal("answered 299 ms after another key")
	}
	r.clk.advance(consentAfterIgnored)
	r.press(uitest.Key("enter"))
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("quiet enter did not answer: %v", got)
	}
}

func TestConsentHeldKeyNeverAnswers(t *testing.T) {
	// An enter left held from a confirm dialog auto-repeats every 30 ms.
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.tick()
	for range 200 { // six seconds of repeat
		r.clk.advance(30 * time.Millisecond)
		r.s.View()
		r.press(uitest.Key("enter"))
	}
	if !r.isOpen() || len(r.l.got()) != 0 {
		t.Fatalf("a held enter answered: %v", r.l.got())
	}
	r.clk.advance(consentAfterIgnored) // released
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 1 {
		t.Fatal("the release did not let a deliberate key through")
	}
}

func TestConsentTooSmallSwallowsAndRestartsTheGrace(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	r.s.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	if out := r.s.View(); !strings.Contains(out, "too small") {
		t.Fatalf("expected the too-small screen: %q", out)
	}
	r.clk.advance(2 * time.Second)
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 0 || !r.isOpen() {
		t.Fatal("answered a question nobody could see")
	}
	r.clk.advance(2 * time.Second)
	r.s.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	r.press(uitest.Key("enter")) // size is back but nothing is drawn yet
	r.clk.advance(2 * time.Second)
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 0 {
		t.Fatal("answered before the question was drawn again")
	}
	r.s.View() // drawn again: the grace starts now
	r.clk.advance(500 * time.Millisecond)
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 0 {
		t.Fatal("answered inside the grace after the size returned")
	}
	r.clk.advance(time.Second)
	r.press(uitest.Key("enter"))
	if got := r.l.got(); len(got) != 1 || !got[0] {
		t.Fatalf("not answerable after the grace: %v", got)
	}
}

func TestConsentTooSmallWithoutKeysRestartsTheGrace(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	r.s.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	r.s.View()
	r.s.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	r.s.View()
	r.clk.advance(100 * time.Millisecond)
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 0 {
		t.Fatal("grace was not restarted when the size returned")
	}
}

func TestConsentSwallowsHeldKeysAfterClosing(t *testing.T) {
	// Holding n answers no and must not open the new-pipeline form behind it.
	v := &fakeView{title: "v"}
	r := newRig(t, "g/p", v)
	r.ready()
	r.press(uitest.Key("n"))
	for range 10 {
		r.clk.advance(50 * time.Millisecond)
		r.press(uitest.Key("n"))
	}
	if r.viewKeys() != 0 {
		t.Fatalf("%d held keys reached the view", r.viewKeys())
	}
	r.clk.advance(consentAfterClose)
	r.press(uitest.Key("n"))
	if r.viewKeys() != 1 {
		t.Fatal("the key after the release did not reach the view")
	}
}

func TestConsentSaveFailureToasts(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.l.err = errors.New("boom")
	r.ready()
	r.press(uitest.Key("enter"))
	if !strings.Contains(r.s.toast, "could not save") || strings.Contains(r.s.toast, "boom") {
		t.Fatalf("toast %q", r.s.toast)
	}
}

func TestShellWithoutConsentNeverAsks(t *testing.T) {
	mod := Module{Name: "x", New: func(Deps) View { return &fakeView{title: "v"} }}
	s := NewShell(Deps{Project: "g/p"}, []Module{mod}, "x", nil)
	s.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	s.Update(TickMsg{})
	if s.consentActive() {
		t.Fatal("asked without WithConsent")
	}
}

func TestConsentCtrlCQuits(t *testing.T) {
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.tick()
	_, cmd := r.s.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("ctrl+c did nothing")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c did not quit")
	}
}

func TestConsentKeyWhileTooSmallIsSwallowedEvenUnseen(t *testing.T) {
	// The resize arrives and a key follows before any frame is drawn.
	r := newRig(t, "g/p", &fakeView{title: "v"})
	r.ready()
	r.s.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	r.clk.advance(2 * time.Second)
	r.press(uitest.Key("enter"))
	if len(r.l.got()) != 0 || !r.isOpen() {
		t.Fatal("answered while the terminal was too small")
	}
}
