package mergerequests

import (
	"crypto/sha1" //nolint:gosec // GitLab names its diff anchors by the SHA-1 of the path; not a security use.
	"encoding/hex"
	"fmt"
	"path"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/browser"
	"gitlab.com/codevita-solutions/glabby/internal/diff"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

const (
	numW        = 5 // width of each line number column
	gutterW     = numW*2 + 3
	tooLargeMsg = "too large · o opens in the browser"
	cutMsg      = "diff cut at 256 KiB · o opens in the browser"
)

// parsedFile is one file's diff, parsed once when first shown.
type parsedFile struct {
	lines []diff.Line
	hunks []diff.Hunk
}

// diffView is the full-screen unified diff of one merge request file.
type diffView struct {
	deps    ui.Deps
	mr      model.MergeRequest
	files   []model.FileDiff
	index   int
	webURL  string
	parsed  map[int]*parsedFile
	off     int // first visible line
	height  int
	open    func(url string) error
	onLeave func(index int) // tells the overview which file was shown last
}

var _ ui.View = (*diffView)(nil)

// newDiffView shows files[index] of mr. webURL is the merge request page.
func newDiffView(d ui.Deps, mr model.MergeRequest, files []model.FileDiff, index int, webURL string) *diffView {
	v := &diffView{deps: d, mr: mr, files: files, webURL: webURL, parsed: map[int]*parsedFile{}, open: browser.Default().Open}
	v.show(index)
	return v
}

// show switches to file i (clamped), parsing it on first use.
func (v *diffView) show(i int) {
	v.index = min(max(i, 0), max(len(v.files)-1, 0))
	v.off = 0
	if len(v.files) == 0 {
		return
	}
	if _, ok := v.parsed[v.index]; !ok {
		l, h := diff.Parse(v.files[v.index].Diff)
		v.parsed[v.index] = &parsedFile{lines: l, hunks: h}
	}
}

func (v *diffView) cur() *parsedFile {
	if p, ok := v.parsed[v.index]; ok {
		return p
	}
	return &parsedFile{}
}

// placeholder is the one dim line a file shows instead of a diff, or "".
func (v *diffView) placeholder() string {
	if len(v.files) == 0 {
		return ""
	}
	f := v.files[v.index]
	switch {
	case f.TooLarge || f.Collapsed:
		return tooLargeMsg
	case f.Binary:
		return "binary file · o opens in the browser"
	case len(v.cur().lines) == 0 && f.Status == 'R':
		return "renamed, no content change"
	case len(v.cur().lines) == 0:
		return "no content change"
	}
	return ""
}

// total is the number of drawn rows of the current file.
func (v *diffView) total() int {
	if v.placeholder() != "" {
		return 1
	}
	n := len(v.cur().lines)
	if v.files[v.index].Truncated {
		n++
	}
	return n
}

// Title is the crumb label: the base name of the file.
func (v *diffView) Title() string {
	if len(v.files) == 0 {
		return "diff"
	}
	f := v.files[v.index]
	p := f.NewPath
	if p == "" {
		p = f.OldPath
	}
	return textsafe.Ident(path.Base(p))
}

// Subscriptions is empty: the diff is already loaded.
func (v *diffView) Subscriptions() []poller.Job { return nil }

// Init does nothing.
func (v *diffView) Init() tea.Cmd { return nil }

// Hints lists the keys for the hints bar.
func (v *diffView) Hints() []ui.Hint {
	return []ui.Hint{
		{Key: "n", Label: "next hunk"},
		{Key: "N", Label: "prev"},
		{Key: "]", Label: "next file"},
		{Key: "[", Label: "prev file"},
		{Key: "j/k", Label: "scroll"},
		{Key: "o", Label: "browser"},
	}
}

// Update handles resizes and keys.
func (v *diffView) Update(msg tea.Msg) (ui.View, tea.Cmd) {
	switch m := msg.(type) {
	case ui.ResizeMsg:
		v.height = m.Height
	case tea.KeyMsg:
		return v, v.key(m.String())
	}
	return v, nil
}

func (v *diffView) page() int { return max(v.height-1, 1) }

func (v *diffView) scroll(to int) { v.off = min(max(to, 0), max(v.total()-1, 0)) }

func (v *diffView) key(k string) tea.Cmd {
	switch k {
	case "j", "down":
		v.scroll(v.off + 1)
	case "k", "up":
		v.scroll(v.off - 1)
	case "pgdown", "ctrl+f", " ":
		v.scroll(v.off + v.page())
	case "pgup", "ctrl+b":
		v.scroll(v.off - v.page())
	case "g", "home":
		v.scroll(0)
	case "G", "end":
		v.scroll(max(v.total()-v.page(), 0))
	case "n", "N":
		v.jumpHunk(k == "n")
	case "]":
		if v.index+1 < len(v.files) {
			v.show(v.index + 1)
		}
	case "[":
		if v.index > 0 {
			v.show(v.index - 1)
		}
	case "o":
		return v.openBrowser()
	case "esc":
		v.Leave()
		return func() tea.Msg { return ui.PopMsg{} }
	}
	return nil
}

// Leave tells the overview which file was shown last; the shell calls it on
// every pop, and the esc key calls it too (it is idempotent).
func (v *diffView) Leave() {
	if v.onLeave != nil {
		v.onLeave(v.index)
	}
}

// jumpHunk scrolls to the next (or previous) hunk header; at the last (first)
// one it stays.
func (v *diffView) jumpHunk(next bool) {
	hs := v.cur().hunks
	for i := range hs {
		h := hs[i]
		if !next {
			h = hs[len(hs)-1-i]
		}
		if (next && h.Start > v.off) || (!next && h.Start < v.off) {
			v.scroll(h.Start)
			return
		}
	}
}

// anchor is the page URL of the current file in the browser's diff tab.
func (v *diffView) anchor() string {
	if len(v.files) == 0 {
		return v.webURL
	}
	f := v.files[v.index]
	p := f.NewPath
	if p == "" {
		p = f.OldPath
	}
	sum := sha1.Sum([]byte(p)) //nolint:gosec // see import
	return v.webURL + "/diffs#" + hex.EncodeToString(sum[:])
}

// openBrowser opens the file's page when it is a link on the context's host;
// anything else is copied with the reason.
func (v *diffView) openBrowser() tea.Cmd {
	if v.webURL == "" {
		return ui.Toast("link not loaded yet")
	}
	raw := v.anchor()
	checked, err := browser.Check(raw, v.deps.Context.Host)
	open, clip := v.open, v.deps.Clipboard
	return func() tea.Msg {
		if err == nil {
			if err = open(checked); err == nil {
				return ui.ToastMsg{Text: "opened in the browser"}
			}
		}
		if clip == nil {
			return ui.ToastMsg{Text: "clipboard unavailable"}
		}
		if cerr := clip.Copy(raw); cerr != nil {
			return ui.ToastMsg{Text: "copy failed: " + ui.ErrText(cerr)}
		}
		return ui.ToastMsg{Text: "copied link: " + ui.ErrText(err)}
	}
}

// hunkNo is the 1-based number of the hunk the top line belongs to (0 when none).
func (v *diffView) hunkNo() int {
	n := 0
	for _, h := range v.cur().hunks {
		if h.Start <= v.off {
			n++
		}
	}
	if n == 0 && len(v.cur().hunks) > 0 {
		return 1
	}
	return n
}

func (v *diffView) header(width int) string {
	if len(v.files) == 0 {
		return theme.Dim.Render(cut("no files", width))
	}
	f := v.files[v.index]
	s := fmt.Sprintf("file %d/%d · hunk %d/%d · +%d −%d", v.index+1, len(v.files), v.hunkNo(), len(v.cur().hunks), f.Additions, f.Deletions)
	return theme.Dim.Render(cut(s, width))
}

func num(n int) string {
	if n <= 0 {
		return strings.Repeat(" ", numW)
	}
	s := strconv.Itoa(n)
	if len(s) > numW {
		s = s[len(s)-numW:]
	}
	return strings.Repeat(" ", numW-len(s)) + s
}

// renderLine draws one parsed line cut to width. Colours are read here, so a
// theme change shows on the next frame.
func renderLine(l diff.Line, width int) string {
	text := ansi.Truncate(l.Text, max(width-gutterW, 0), "…")
	gutter := theme.Dim.Render(num(l.Old) + " " + num(l.New) + " ")
	switch l.Kind {
	case diff.Add:
		return gutter + lipgloss.NewStyle().Foreground(theme.ColorOK).Render("+"+text)
	case diff.Del:
		return gutter + lipgloss.NewStyle().Foreground(theme.ColorFail).Render("-"+text)
	case diff.Header:
		return fitStyled(theme.Info.Render(ansi.Truncate(l.Text, width, "…")), width)
	case diff.Note:
		return gutter + theme.Dim.Render(text)
	}
	return gutter + " " + text
}

// View renders the header and the visible window of the file.
func (v *diffView) View(width, height int) string {
	v.height = height
	out := []string{v.header(width)}
	body := max(height-1, 0)
	if p := v.placeholder(); p != "" {
		out = append(out, theme.Dim.Render(cut(p, width)))
	} else {
		lines := v.cur().lines
		for i := v.off; i < v.off+body && i < v.total(); i++ {
			if i < len(lines) {
				out = append(out, fitStyled(renderLine(lines[i], width), width))
			} else {
				out = append(out, theme.Dim.Render(cut(cutMsg, width)))
			}
		}
	}
	if len(out) > height {
		out = out[:max(height, 0)]
	}
	return strings.Join(out, "\n")
}
