package promptmodal

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/internal/frame"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

const (
	reviewTitle    = "review prompt for an AI assistant"
	reviewFilesHi  = "files in the prompt · space include or leave out · enter done"
	reviewSections = 4 // metadata, description, diff, pipeline
)

// Review is the review mode of the prompt preview: a merge request the
// overview already holds, built into a redacted prompt. It makes no API call.
type Review struct {
	deps    ui.Deps
	input   prompt.ReviewInput
	opt     prompt.ReviewOptions
	section int
	offset  int
	help    bool
	files   bool // the file list is showing
	cursor  int

	// result is the last build; it is dropped when an option changes, so View
	// does not rebuild the prompt on every frame (#221).
	result *prompt.ReviewResult

	// prep is the files cleaned and redacted once; a toggle only renders from
	// it (#248). loading is set while Start's command prepares it.
	prep    *prompt.PreparedReview
	loading bool
}

// ReviewPreparedMsg carries the prepared files of Review back to the UI.
type ReviewPreparedMsg struct {
	Review *Review
	Prep   prompt.PreparedReview
}

// Start prepares the files off the UI goroutine; until the answer is applied
// the modal shows a loading line and only esc works.
func (r *Review) Start() tea.Cmd {
	r.loading = true
	files := r.input.Files
	return func() tea.Msg { return ReviewPreparedMsg{Review: r, Prep: prompt.PrepareReview(files)} }
}

// Apply takes the prepared files of a ReviewPreparedMsg for this modal.
func (r *Review) Apply(m ReviewPreparedMsg) {
	if m.Review != r {
		return
	}
	r.prep, r.loading, r.result = &m.Prep, false, nil
}

// OpenReview opens the review preview of in with every section on.
func OpenReview(deps ui.Deps, in prompt.ReviewInput) *Review {
	return &Review{
		deps: deps, input: in,
		opt: prompt.ReviewOptions{Metadata: true, Description: true, Diff: true, Pipeline: true, Chosen: map[string]bool{}},
	}
}

// Result returns the current redacted prompt and its statistics.
func (r *Review) Result() prompt.ReviewResult {
	if r.result == nil {
		if r.prep == nil {
			// Opened without Start: prepare here, once.
			p := prompt.PrepareReview(r.input.Files)
			r.prep = &p
		}
		res := prompt.BuildReviewPrepared(r.input, *r.prep, r.opt, prompt.MaxArg())
		r.result = &res
	}
	return *r.result
}

func (r *Review) tool() string {
	if r.deps.AI == nil {
		return ""
	}
	return r.deps.AI.Tool
}

// Hints returns the hints-bar entries; the ask key appears only with a tool.
func (r *Review) Hints() []ui.Hint {
	if r.loading {
		return []ui.Hint{{Key: "esc", Label: "close"}}
	}
	if r.files {
		return []ui.Hint{{Key: "space", Label: "include"}, {Key: "enter", Label: "done"}, {Key: "esc", Label: "back"}}
	}
	hints := []ui.Hint{{Key: "y", Label: "copy"}}
	if tool := r.tool(); tool != "" {
		hints = append(hints, ui.Hint{Key: "a", Label: "ask " + tool})
	}
	return append(hints, ui.Hint{Key: "tab", Label: "section"}, ui.Hint{Key: "f", Label: "files"}, ui.Hint{Key: "esc", Label: "close"})
}

// StepKey handles a key and reports whether the modal closed.
func (r *Review) StepKey(key tea.KeyMsg) (bool, tea.Cmd) {
	if r.loading {
		return key.String() == "esc", nil
	}
	if r.files {
		r.fileKey(key.String())
		return false, nil
	}
	switch key.String() {
	case "esc":
		return true, nil
	case "y", "Y":
		res := r.Result()
		toast := fmt.Sprintf("✓ prompt copied · ≈%d tokens · %d %s masked", res.Tokens, res.Masked, plural(res.Masked, "secret", "secrets"))
		return true, ui.CopyCmd(r.deps.Clipboard, res.Text, toast)
	case "a":
		if r.tool() != "" {
			return r.ask()
		}
	case "?":
		if r.tool() != "" {
			r.help = !r.help
		}
	case "tab":
		r.section = (r.section + 1) % reviewSections
	case " ":
		r.toggle()
	case "f":
		r.files, r.cursor = true, 0
	case "j", "down":
		r.offset++
	case "k", "up":
		r.offset = max(r.offset-1, 0)
	}
	return false, nil
}

func (r *Review) ask() (bool, tea.Cmd) {
	res := r.Result()
	if !res.Fits {
		return false, ui.Toast(fmt.Sprintf("prompt is over the %s limit even without optional files; y copies it", capText()))
	}
	cmd, started := startSession(r.deps, res.Text)
	return started, cmd
}

func capText() string { return fmt.Sprintf("%d KiB", prompt.MaxArg()>>10) }

func (r *Review) toggle() {
	switch r.section {
	case 0:
		r.opt.Metadata = !r.opt.Metadata
	case 1:
		r.opt.Description = !r.opt.Description
	case 2:
		r.opt.Diff = !r.opt.Diff
	case 3:
		r.opt.Pipeline = !r.opt.Pipeline
	}
	r.result, r.offset = nil, 0
}

func (r *Review) fileKey(key string) {
	switch key {
	case "esc", "enter":
		r.files = false
	case "j", "down":
		r.cursor = min(r.cursor+1, max(len(r.input.Files)-1, 0))
	case "k", "up":
		r.cursor = max(r.cursor-1, 0)
	case " ":
		if r.cursor < len(r.input.Files) {
			f := r.input.Files[r.cursor]
			r.opt.Chosen[reviewPath(f)] = !r.wanted(f)
			r.result, r.offset = nil, 0
		}
	}
}

// reviewPath is the path BuildReview keys a file by.
func reviewPath(f model.FileDiff) string {
	if f.NewPath == "" || f.Status == 'D' {
		return f.OldPath
	}
	return f.NewPath
}

// wanted reports whether the file is meant to be in the prompt, whether or
// not the size cap leaves room for it.
func (r *Review) wanted(f model.FileDiff) bool {
	if v, ok := r.opt.Chosen[reviewPath(f)]; ok {
		return v
	}
	return !prompt.SecretFile(f)
}

// View renders the preview or the file list in a bounded modal.
func (r *Review) View(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	boxW := min(width, maxWidth)
	if boxW < 4 {
		return ansi.Truncate(reviewTitle, boxW, "")
	}
	if r.loading {
		return frame.Box([]string{theme.Key.Render(reviewTitle), "", theme.Dim.Render("preparing the prompt…"), "", keyRow(r.Hints())}, boxW, 1)
	}
	if r.files {
		return r.filesView(boxW, height)
	}
	res := r.Result()
	rows := []string{theme.Key.Render(reviewTitle), r.sectionRow(res), ""}
	var help []string
	if r.help && r.tool() != "" {
		help = helpRows(r.deps, boxW)
	}
	preview := strings.Split(strings.TrimSuffix(res.Text, "\n"), "\n")
	available := max(height-9-len(help), 1)
	r.offset = min(r.offset, max(len(preview)-available, 0))
	for _, line := range preview[r.offset:min(r.offset+available, len(preview))] {
		if strings.Contains(line, "[MASKED]") {
			line = theme.Warn.Bold(true).Render(line)
		}
		rows = append(rows, line)
	}
	rows = append(rows, "", theme.Dim.Render(r.stats(res)))
	rows = append(rows, help...)
	rows = append(rows, keyRow(r.Hints()))
	return frame.Box(rows, boxW, 1)
}

func (r *Review) sectionRow(res prompt.ReviewResult) string {
	labels := []struct {
		on    bool
		label string
	}{
		{r.opt.Metadata, "metadata"},
		{r.opt.Description, "description"},
		{r.opt.Diff, fmt.Sprintf("diff %d/%d files", len(res.Included), len(r.input.Files))},
		{r.opt.Pipeline, "pipeline"},
	}
	parts := make([]string, len(labels))
	for i, l := range labels {
		mark := " "
		if l.on {
			mark = "x"
		}
		parts[i] = "[" + mark + "] " + l.label
		if i == r.section {
			parts[i] = theme.Selected.Render(parts[i])
		}
	}
	return strings.Join(parts, "  ")
}

func (r *Review) stats(res prompt.ReviewResult) string {
	parts := []string{fmt.Sprintf("≈ %d tokens", res.Tokens)}
	if n := len(res.Included); n > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d files", n, len(r.input.Files)))
	}
	if res.Masked > 0 {
		parts = append(parts, fmt.Sprintf("%d %s masked", res.Masked, plural(res.Masked, "secret", "secrets")))
	}
	if n := len(res.Skipped); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s skipped", n, plural(n, "file", "files")))
	}
	if n := len(res.Dropped); n > 0 {
		parts = append(parts, fmt.Sprintf("%d dropped over the cap", n))
	}
	return strings.Join(append(parts, "0 API calls"), " · ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// filesView lists every changed file with its inclusion state.
func (r *Review) filesView(boxW, height int) string {
	res := r.Result()
	dropped := make(map[string]bool, len(res.Dropped))
	for _, p := range res.Dropped {
		dropped[p] = true
	}
	rows := []string{theme.Key.Render(reviewTitle), theme.Dim.Render(reviewFilesHi), ""}
	available := max(height-8, 1)
	start := max(min(r.cursor-available+1, len(r.input.Files)-available), 0)
	for i := start; i < min(start+available, len(r.input.Files)); i++ {
		f := r.input.Files[i]
		path := reviewPath(f)
		_, chosen := r.opt.Chosen[path]
		var note string
		switch {
		case dropped[path]:
			note = "dropped: over the " + capText() + " cap"
		case !r.wanted(f) && !chosen:
			note = "skipped: secret-looking"
		}
		rows = append(rows, r.fileRow(f, path, note, r.wanted(f), i == r.cursor, boxW-4))
	}
	rows = append(rows, "", theme.Dim.Render(r.stats(res)))
	return frame.Box(rows, boxW, 1)
}

func (r *Review) fileRow(f model.FileDiff, path, note string, on, selected bool, width int) string {
	mark := "[ ] "
	if on {
		mark = "[x] "
	}
	size := fmt.Sprintf("%.1f KiB", float64(len(f.Diff))/1024)
	tail := "  " + size
	if note != "" {
		tail += "  " + note
	}
	name := ansi.Truncate(textsafe.Text(path), max(width-len(mark)-len(tail), 8), "…")
	row := mark + name + "  " + size
	if selected {
		if note != "" {
			row += "  " + note
		}
		return theme.Selected.Render(row)
	}
	if note != "" {
		row += "  " + theme.Warn.Render(note)
	}
	return row
}
