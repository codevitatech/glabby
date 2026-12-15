package mergerequests

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/browser"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/listview"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/promptmodal"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
	"gitlab.com/codevita-solutions/glabby/internal/ui/views/pipeline"
)

const (
	readTimeout   = 30 * time.Second
	descLines     = 4
	loadingText   = "loading merge request…"
	minFileLeftW  = 8 // narrower than this a file row drops its +/- counts
	statusLetters = "ADRM"
)

// detailMsg and diffsMsg carry the two reads of one overview. Project, IID
// and Gen say which load they answer; anything else is stale and dropped.
type detailMsg struct {
	Project string
	IID     int
	Gen     int
	Detail  model.MergeRequestDetail
	Err     error
}

type diffsMsg struct {
	Project string
	IID     int
	Gen     int
	Diffs   model.MergeRequestDiffs
	Err     error
}

// mergedMsg records a merge that went through (not one that waits for the pipeline).
type mergedMsg struct {
	Scope string
	IID   int
}

// Overview is the single merge request screen: metadata, description and the
// changed files. It reads once on open (and on `r`) and never polls.
type Overview struct {
	deps  ui.Deps
	now   func() time.Time
	mr    model.MergeRequest
	state string // "open", "merged", "closed" or "" when unknown
	// act runs the list's approve and merge flows over this one merge request.
	act *View

	detail     model.MergeRequestDetail
	stats      map[string]model.FileStat // detail.Files by path, built when the detail arrives
	haveDetail bool
	detailErr  error
	diffs      model.MergeRequestDiffs
	haveDiffs  bool
	diffsErr   error

	gen  int // bumped by every (re)load; older answers are dropped
	left bool
	cur  listview.Cursor

	// review is the open review prompt (Labs), nil when closed.
	review *promptmodal.Review

	width, height int
	// open starts the OS URL handler; replaced in tests.
	open func(url string) error
}

var (
	_ ui.View          = (*Overview)(nil)
	_ ui.InputCapturer = (*Overview)(nil)
)

// NewOverview builds the overview of mr. The list pushes it with ui.PushMsg.
func NewOverview(d ui.Deps, mr model.MergeRequest) *Overview {
	v := &Overview{deps: d, now: time.Now, open: browser.Default().Open, state: "open"}
	v.act = newView(d, func() time.Time { return v.now() })
	v.setMR(mr)
	return v
}

// setMR stores mr and hands the same copy to the action helper.
func (v *Overview) setMR(mr model.MergeRequest) {
	v.mr = mr
	v.act.items, v.act.loaded = []model.MergeRequest{mr}, true
}

// Title is the crumb label.
func (v *Overview) Title() string { return fmt.Sprintf("!%d", v.mr.IID) }

// Subscriptions is empty: the overview is read once and never polled.
func (v *Overview) Subscriptions() []poller.Job { return nil }

// CapturingInput reports whether the approve confirm or the merge form has focus.
func (v *Overview) CapturingInput() bool { return v.review != nil || v.act.CapturingInput() }

// Hints lists the keys for the hints bar.
func (v *Overview) Hints() []ui.Hint {
	if v.review != nil {
		return v.review.Hints()
	}
	if v.act.CapturingInput() {
		return v.act.Hints()
	}
	ro := !v.deps.CanWrite
	hints := []ui.Hint{
		{Key: "j/k", Label: "move"},
		{Key: "enter", Label: "diff"},
		{Key: "p", Label: "pipeline"},
		{Key: "a", Label: "approve", Disabled: ro},
		{Key: "m", Label: "merge", Disabled: ro},
		{Key: "o", Label: "browser"},
		{Key: "r", Label: "reload"},
	}
	return append(hints, v.reviewHints()...)
}

// Init starts both reads.
func (v *Overview) Init() tea.Cmd { return v.load() }

// load resets the answers and starts the detail and diffs reads.
func (v *Overview) load() tea.Cmd {
	v.gen++
	v.haveDetail, v.haveDiffs, v.detailErr, v.diffsErr = false, false, nil, nil
	v.stats = nil
	client, project, iid, gen := v.deps.Client, v.deps.Project, v.mr.IID, v.gen
	return tea.Batch(
		func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
			defer cancel()
			d, err := client.MergeRequestDetail(ctx, project, iid)
			return detailMsg{Project: project, IID: iid, Gen: gen, Detail: d, Err: err}
		},
		func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
			defer cancel()
			d, err := client.MergeRequestDiffs(ctx, project, iid)
			return diffsMsg{Project: project, IID: iid, Gen: gen, Diffs: d, Err: err}
		},
	)
}

// current reports whether an answer belongs to this view's present load.
func (v *Overview) current(project string, iid, gen int) bool {
	return !v.left && project == v.deps.Project && iid == v.mr.IID && gen == v.gen
}

// Update handles read answers, resizes and keys.
func (v *Overview) Update(msg tea.Msg) (ui.View, tea.Cmd) {
	switch m := msg.(type) {
	case detailMsg:
		if v.current(m.Project, m.IID, m.Gen) {
			v.detail, v.haveDetail, v.detailErr = m.Detail, m.Err == nil, m.Err
			v.stats = statsByPath(m.Detail.Files)
			if m.Err == nil && m.Detail.State != "" {
				v.state = m.Detail.State
			}
		}
	case diffsMsg:
		if v.current(m.Project, m.IID, m.Gen) {
			v.diffs, v.haveDiffs, v.diffsErr = m.Diffs, m.Err == nil, m.Err
			v.cur.Clamp(len(v.diffs.Files))
		}
	case promptmodal.ReviewPreparedMsg:
		v.applyReview(m)
	case approvedMsg:
		if m.Scope == v.act.scope() && m.IID == v.mr.IID {
			v.onApproved(m.Approved)
		}
	case mergedMsg:
		if m.Scope == v.act.scope() && m.IID == v.mr.IID {
			v.state = "merged"
		}
	case ui.ResizeMsg:
		v.width, v.height = m.Width, m.Height
	case tea.KeyMsg:
		return v, v.key(m)
	}
	return v, nil
}

// onApproved shows an approval or its withdrawal before the list polls again.
func (v *Overview) onApproved(on bool) {
	mr := v.mr
	if mr.ApprovedByMe != on {
		mr.ApprovalsGiven = max(mr.ApprovalsGiven+map[bool]int{true: 1, false: -1}[on], 0)
	}
	mr.ApprovedByMe = on
	v.setMR(mr)
}

func (v *Overview) key(m tea.KeyMsg) tea.Cmd {
	if v.review != nil {
		return v.reviewKey(m)
	}
	if v.act.CapturingInput() {
		return v.act.routeKey(m)
	}
	if v.cur.Move(m.String(), len(v.diffs.Files), 0) {
		return nil
	}
	switch m.String() {
	case "enter":
		return v.openFile(v.cur.Sel)
	case "p":
		return pipelineCmd(v.deps, v.mr)
	case "a":
		return v.act.startApprove(false)
	case "u":
		return v.act.startApprove(true)
	case "m":
		return v.act.startMerge()
	case "o":
		return v.openBrowser()
	case "r":
		return v.load()
	case "P":
		return v.openReview()
	case "esc":
		v.Leave()
		return func() tea.Msg { return ui.PopMsg{} }
	}
	return nil
}

// Leave marks the view as popped so late answers are dropped; the shell calls
// it on every pop.
func (v *Overview) Leave() { v.left = true }

// openFile pushes the diff view on file index; esc there moves the cursor here.
func (v *Overview) openFile(index int) tea.Cmd {
	if !v.haveDiffs || index < 0 || index >= len(v.diffs.Files) {
		return nil
	}
	files := make([]model.FileDiff, len(v.diffs.Files))
	for i, f := range v.diffs.Files {
		f.Additions, f.Deletions = v.fileCounts(f)
		files[i] = f
	}
	dv := newDiffView(v.deps, v.mr, files, index, v.detail.WebURL)
	dv.open = v.open
	dv.onLeave = func(i int) { v.cur.Sel = i }
	return func() tea.Msg { return ui.PushMsg{View: dv} }
}

// openBrowser opens the merge request page when it is a link on the context's
// host; anything else is copied with the reason.
func (v *Overview) openBrowser() tea.Cmd {
	raw := v.detail.WebURL
	if !v.haveDetail || raw == "" {
		return ui.Toast("link not loaded yet")
	}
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

// pipelineCmd pushes the head pipeline graph of mr.
func pipelineCmd(d ui.Deps, mr model.MergeRequest) tea.Cmd {
	if mr.Pipeline == nil || mr.Pipeline.IID <= 0 {
		return ui.Toast("no pipeline")
	}
	nv := pipeline.New(d, d.Project, mr.Pipeline.IID)
	return func() tea.Msg { return ui.PushMsg{View: nv} }
}

// cut is untrusted single-line text, made safe and cut to width with an ellipsis.
func cut(s string, width int) string { return ansi.Truncate(textsafe.Text(s), max(width, 0), "…") }

// fitStyled cuts an already styled line to width.
func fitStyled(s string, width int) string { return ansi.Truncate(s, max(width, 0), "…") }

func stateStyle(state string) lipgloss.Style {
	switch state {
	case "merged":
		return theme.Info
	case "closed":
		return theme.Dim
	}
	return theme.OK
}

func (v *Overview) titleLine(width int) string {
	return lipgloss.NewStyle().Bold(true).Render(cut(fmt.Sprintf("!%d  %s", v.mr.IID, v.mr.Title), width))
}

func (v *Overview) stateLine(width int) string {
	var parts []string
	if v.state != "" {
		parts = append(parts, stateStyle(v.state).Render("● "+v.state))
	}
	source := textsafe.Ident(v.mr.Source)
	if v.haveDetail && v.detail.Fork {
		parts = append(parts, theme.Warn.Render("fork"))
		source = textsafe.Ident(v.detail.SourceProject) + ":" + source
	}
	parts = append(parts, fmt.Sprintf("%s → %s from %s", textsafe.Text(v.mr.Author), textsafe.Ident(v.mr.Target), source))
	line := strings.Join(parts, " ") + theme.Dim.Render(" · updated "+v.agoText(v.mr.UpdatedAt))
	return fitStyled(line, width)
}

func (v *Overview) agoText(t time.Time) string {
	return v.act.agoText(t)
}

func (v *Overview) factsLine(width int) string {
	var parts []string
	kv := func(k, val string) string { return theme.Dim.Render(k+" ") + val }
	mr := v.mr
	if mr.ApprovalsGiven > 0 || mr.ApprovalsNeeded > 0 {
		s := fmt.Sprintf("%d/%d", mr.ApprovalsGiven, mr.ApprovalsNeeded)
		if mr.ApprovalsNeeded < 0 {
			s = fmt.Sprint(mr.ApprovalsGiven)
		}
		if len(mr.ApprovedBy) > 0 {
			s += " " + theme.Dim.Render("("+textsafe.Text(strings.Join(mr.ApprovedBy, ", "))+")")
		}
		parts = append(parts, kv("approvals", s))
	}
	if p := mr.Pipeline; p != nil {
		parts = append(parts, kv("pipeline", theme.StatusStyle(p.Status).Render(pipelineLabel(p.Status))+" "+theme.Dim.Render(fmt.Sprintf("#%d", pipelineNum(p)))))
	}
	if len(mr.Labels) > 0 {
		labels := make([]string, len(mr.Labels))
		for i, l := range mr.Labels {
			labels[i] = textsafe.Text(l)
		}
		parts = append(parts, kv("labels", strings.Join(labels, "  ")))
	}
	return fitStyled(strings.Join(parts, "   "), width)
}

func (v *Overview) descriptionLines(width int) []string {
	if !v.haveDetail {
		return nil
	}
	desc := strings.TrimSpace(strings.ReplaceAll(v.detail.Description, "\r\n", "\n"))
	if desc == "" {
		return nil
	}
	var out []string
	lines := strings.SplitN(desc, "\n", descLines+1)
	for _, l := range lines[:min(len(lines), descLines)] {
		out = append(out, theme.Dim.Render(cut("  "+l, width)))
	}
	return out
}

// View renders the header, the description and the changed files.
func (v *Overview) View(width, height int) string {
	lines := []string{v.titleLine(width), v.stateLine(width), v.factsLine(width), ""}
	lines = append(lines, v.descriptionLines(width)...)
	lines = append(lines, v.fileArea(width, height-len(lines))...)
	if len(lines) > height {
		lines = lines[:max(height, 0)]
	}
	out := strings.Join(lines, "\n")
	switch {
	case v.review != nil:
		return ui.Overlay(out, v.review.View(width, height), width, height)
	case v.act.mergeForm != nil:
		return ui.Overlay(out, v.act.mergeForm.View(width, height), width, height)
	case v.act.pending.Active():
		return ui.Overlay(out, v.act.pending.View(width), width, height)
	}
	return out
}
