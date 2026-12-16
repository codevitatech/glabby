// Package consent is the first-start telemetry notice: a modal that says
// anonymous usage counts are on and lets the user turn them off with n. enter
// or esc continues. It does no I/O; the shell saves the answer.
package consent

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"gitlab.com/codevita-solutions/glabby/internal/app"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/internal/frame"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

// Width is the modal's width on a wide enough terminal.
const Width = 72

// Result is the outcome of a message.
type Result int

// Outcomes of Update.
const (
	None Result = iota
	Yes
	No
)

// Modal is the notice. "ok, continue" (counts stay on) is the highlighted
// answer and the only way to turn them off is the key n. Its one piece of
// state is the hint shown after an answer key was ignored; it never changes
// what answers.
type Modal struct{ hint string }

// New returns the notice.
func New() *Modal { return &Modal{} }

// Update answers: enter and esc continue (Yes: counts on), n and N turn them
// off (No). Nothing else answers, not even y. Because enter is the yes key,
// whether a key is deliberate at all (not queued, not held) is the shell's
// job, and it is what keeps a stray enter from turning counts on.
func (m *Modal) Update(msg tea.Msg) Result {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return None
	}
	switch k.String() {
	case "enter", "esc":
		return Yes
	case "n", "N":
		return No
	}
	return None
}

// Ignored records that msg was a key the shell swallowed. For enter, n and esc,
// which would have answered (too early, or the keyboard was not quiet), it
// shows a fixed hint and reports true; any other key clears the hint.
// Messages that are not keys leave it as it is.
func (m *Modal) Ignored(msg tea.Msg) bool {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return false
	}
	switch s := k.String(); s {
	case "enter", "n", "esc":
		m.hint = "wait a second, then press " + s
		return true
	}
	m.hint = ""
	return false
}

// Wait shows the hint for key, after an answer that was cancelled by another key.
func (m *Modal) Wait(key string) { m.hint = "wait a second, then press " + key }

// ClearHint removes the hint, for when the notice was not on screen.
func (m *Modal) ClearHint() { m.hint = "" }

const (
	title = "anonymous usage counts are on"
	intro = "glabby sends anonymous usage counts once a day. Nothing is sent before tomorrow, so you can turn it off now and nothing will have left this machine."
)

// The full lines, used as they are when they fit.
var (
	sentLines  = []string{"random install id · version · os/arch · daily counts", "of screens opened and actions used · active theme"}
	noteText   = "the counts carry no IP address; like any server, the receiver sees the address the connection comes from"
	neverLines = []string{"tokens · hosts · project, branch, MR or job names ·", "logs · usernames · e-mail"}
)

// View renders the box, at most Width wide and never wider than width.
func (m *Modal) View(width int) string { return m.viewIn(width, 1<<30) }

// viewIn renders the box for a body height rows tall. When the full box is
// taller, rows are dropped in this order: the spacers, the note, the see it and
// change rows, the hint row. The title, intro, sent and never rows and the
// button row with its border always stay.
func (m *Modal) viewIn(width, height int) string {
	boxW := min(width, Width)
	if boxW <= 0 {
		return ""
	}
	if boxW < 6 {
		return ansi.Truncate(title, boxW, "")
	}
	cw := boxW - 4
	intr := frame.Wrap(strings.Replace(intro, "glabby", app.Name, 1), cw)
	sent := labelled("sent", lipgloss.NewStyle().Foreground(theme.ColorOK).Bold(true), sentLines, cw)
	never := labelled("never", lipgloss.NewStyle().Foreground(theme.ColorFail).Bold(true), neverLines, cw)
	var note []string
	for i, l := range frame.Wrap(noteText, max(cw-7, 1)) {
		label := "       "
		if i == 0 {
			label = theme.Dim.Render("note") + "   "
		}
		note = append(note, label+theme.Dim.Render(l))
	}
	links := []string{
		kv("see it", theme.Accent.Render(app.Name+" telemetry show")),
		kv("change", app.Name+" telemetry off  ·  DO_NOT_TRACK=1 always wins"),
	}
	hint := []string{theme.Dim.Render(m.hint)} // the row above the buttons is empty until a hint
	spacers := true
	build := func() []string {
		var rows []string
		rows = append(rows, intr...)
		if spacers {
			rows = append(rows, "")
		}
		rows = append(rows, sent...)
		rows = append(rows, never...)
		rows = append(rows, note...)
		if spacers {
			rows = append(rows, "")
		}
		rows = append(rows, links...)
		rows = append(rows, hint...)
		return append(rows, m.buttons(cw))
	}
	rows := build()
	for _, drop := range []func(){
		func() { spacers = false },
		func() { note = nil },
		func() { links = nil },
		func() { hint = nil },
	} {
		if len(rows)+2 <= height {
			break
		}
		drop()
		rows = build()
	}
	return box(title, rows, boxW)
}

// Shown reports whether the whole box, button row included, fits a body
// height rows tall. When it does not, nothing may answer it.
func (m *Modal) Shown(width, height int) bool {
	return strings.Count(m.viewIn(width, height), "\n")+1 <= height
}

func (m *Modal) buttons(cw int) string {
	ok, gap := theme.Badge.Render("[ enter  ok, continue ]"), "  "
	if lipgloss.ColorProfile() == termenv.Ascii { // no colour: the badge looks like the other button
		ok, gap = "> "+ok+" <", "    "
	}
	line := theme.Dim.Render("[ n  turn off ]") + gap + ok
	pad := max(cw-ansi.StringWidth(line), 0)
	return strings.Repeat(" ", pad) + line
}

// labelled renders "label  text", wrapping under the text. lines is the
// design's own wrapping, kept when the width allows it.
func labelled(label string, st lipgloss.Style, lines []string, cw int) []string {
	const gap = 7
	text := strings.Join(lines, " ")
	if cw-gap >= maxLen(lines) {
		return indent(label, st, lines, gap)
	}
	return indent(label, st, frame.Wrap(text, max(cw-gap, 1)), gap)
}

func indent(label string, st lipgloss.Style, lines []string, gap int) []string {
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		head := strings.Repeat(" ", gap)
		if i == 0 {
			head = st.Render(label) + strings.Repeat(" ", gap-len(label))
		}
		out = append(out, head+l)
	}
	return out
}

// kv renders a dim label and its value on one row; the box truncates it when
// the terminal is narrow.
func kv(label, value string) string {
	return theme.Dim.Render(label) + strings.Repeat(" ", 7-len(label)) + value
}

func maxLen(lines []string) int {
	n := 0
	for _, l := range lines {
		n = max(n, ansi.StringWidth(l))
	}
	return n
}

// box draws rows in a frame whose top edge carries the title.
func box(title string, rows []string, boxW int) string {
	b := theme.Border
	inner := boxW - 2
	head := "─ " + title + " "
	head = ansi.Truncate(head, inner, "")
	lines := []string{b.Render("┌" + head + strings.Repeat("─", max(inner-ansi.StringWidth(head), 0)) + "┐")}
	for _, r := range rows {
		fit := ansi.Truncate(r, inner-2, "…")
		pad := max(inner-2-ansi.StringWidth(fit), 0)
		lines = append(lines, b.Render("│")+" "+fit+strings.Repeat(" ", pad)+" "+b.Render("│"))
	}
	lines = append(lines, b.Render("└"+strings.Repeat("─", inner)+"┘"))
	return strings.Join(lines, "\n")
}

// Overlay puts the modal, centred, over the rows of body (width cells wide).
// It clips to the body's height.
func (m *Modal) Overlay(body []string, width int) []string {
	lines := strings.Split(m.viewIn(width, len(body)), "\n")
	top := max((len(body)-len(lines))/2, 0)
	for i, l := range lines {
		if top+i >= len(body) {
			break
		}
		pad := max((width-ansi.StringWidth(l))/2, 0)
		body[top+i] = strings.Repeat(" ", pad) + l
	}
	return body
}
