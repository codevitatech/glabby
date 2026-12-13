package runners

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/telemetry"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/listview"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/table"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest/viewtest"
)

var fixedNow = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func fixtures() []model.Runner {
	return []model.Runner{
		{
			ID: 101, Description: "shared-docker-01", Type: "group_type", Status: "online", Busy: true,
			Tags: []string{"docker", "linux", "amd64"}, Version: "19.0.1", Executor: "docker", Platform: "linux/amd64",
			ContactedAt: fixedNow.Add(-12 * time.Second),
		},
		{
			ID: 102, Description: "idle-runner", Type: "project_type", Status: "online",
			Tags: []string{"docker"}, Version: "18.6.0", ContactedAt: fixedNow.Add(-5 * time.Minute),
		},
		{
			ID: 103, Description: "paused-runner", Type: "project_type", Status: "online", Paused: true,
			Version: "19.0.1", ContactedAt: fixedNow.Add(-30 * time.Second),
		},
		{
			ID: 104, Description: "an-offline-runner-with-a-long-description", Type: "group_type", Status: "offline",
			Tags: []string{"gpu", "cuda", "very-long-tag-name"}, Version: "19.0.1", ContactedAt: fixedNow.Add(-3 * time.Hour),
		},
	}
}

func runnerJobs() []model.ProjectJob {
	return []model.ProjectJob{
		{
			Job:         model.Job{ID: 9, Name: "unit", Status: model.StatusRunning, StartedAt: fixedNow.Add(-83 * time.Second)},
			PipelineIID: 42, Ref: "refs/merge-requests/7/head",
		},
		{
			Job:         model.Job{ID: 8, Name: "lint", Status: model.StatusSuccess, Duration: time.Minute, StartedAt: fixedNow.Add(-time.Hour)},
			PipelineIID: 41, Ref: "main",
		},
	}
}

func newTestViewWith(f *gitlabtest.Fake, canWrite bool) *View {
	d := ui.Deps{Client: f, Context: config.Context{Name: "t", Host: "gitlab.com"}, Project: "g/p", CanWrite: canWrite}
	v := newView(d, func() time.Time { return fixedNow })
	// Fire the debounce timer at once; tests never sleep.
	v.after = func(_ time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		return func() tea.Msg { return fn(fixedNow) }
	}
	return v
}

func newTestView() *View { return newTestViewWith(&gitlabtest.Fake{}, true) }

func loaded(v *View, items []model.Runner) *View {
	nv, _ := v.Update(loadedMsg{Key: v.Subscriptions()[0].Key, Items: items})
	return nv.(*View)
}

func key(v *View, s string) (*View, tea.Cmd) {
	nv, cmd := v.Update(uitest.Key(s))
	return nv.(*View), cmd
}

// run executes cmd and feeds its message back into v, following the commands
// that come out of it. Batch members are executed and collected, not fed back.
func run(v *View, cmd tea.Cmd) (*View, []tea.Msg) {
	var out []tea.Msg
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, bc := range b {
				bm := bc()
				out = append(out, bm)
				nv, next := v.Update(bm)
				v = nv.(*View)
				queue = append(queue, next)
			}
			continue
		}
		out = append(out, msg)
		nv, next := v.Update(msg)
		v = nv.(*View)
		queue = append(queue, next)
	}
	return v, out
}

func setProfile(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev); _ = theme.Apply("") })
}

func TestModule(t *testing.T) {
	m := Module()
	if m.Name != "runners" || m.Alias != "rn" || !m.NeedsProject || m.New == nil {
		t.Fatalf("%+v", m)
	}
}

func TestRunnersStatusCells(t *testing.T) {
	setProfile(t)
	v := loaded(newTestView(), fixtures())
	v.frame = 0
	cases := []struct {
		r    model.Runner
		want string
		st   lipgloss.Style
	}{
		{fixtures()[0], "◐ busy", theme.StatusStyle(model.StatusRunning)},
		{fixtures()[1], "● idle", theme.OK},
		{fixtures()[2], "⏸ paused", theme.StatusStyle(model.StatusManual)},
		{fixtures()[3], "○ offline", theme.Dim},
	}
	id := func(s lipgloss.Style) lipgloss.Style { return s }
	for _, c := range cases {
		got := v.statusCell(c.r, id)
		if uitest.Strip(got) != c.want {
			t.Errorf("cell = %q, want %q", uitest.Strip(got), c.want)
		}
		if got != c.st.Render(c.want) {
			t.Errorf("%s: wrong style: %q", c.want, got)
		}
	}
	sum := uitest.Strip(v.Summary(80))
	if want := "4 project/group   ● 2 online  ⏸ 1 paused  ○ 1 offline   + instance"; sum != want {
		t.Fatalf("Summary = %q, want %q", sum, want)
	}
}

func TestRunnersOldVersionFlag(t *testing.T) {
	setProfile(t)
	v := loaded(newTestView(), fixtures())
	newest := newestVersion(v.items)
	if !olderThan("18.6.0", newest) || olderThan("19.0.1", newest) || olderThan("", newest) || olderThan("weird", newest) {
		t.Fatalf("olderThan wrong for newest %v", newest)
	}
	l := table.Compute(columns(), 200-listview.MarkerWidth, colGap)
	old := v.row(fixtures()[1], false, l, newest)
	cur := v.row(fixtures()[0], false, l, newest)
	if !strings.Contains(old, theme.Warn.Render("18.6.0")) {
		t.Errorf("old version not in Pending: %q", old)
	}
	if strings.Contains(cur, theme.Warn.Render("19.0.1")) {
		t.Errorf("newest version flagged: %q", cur)
	}
	for _, c := range []struct{ a, b string }{{"18.10.0", "18.9.0"}, {"v19.0.0-rc1", "18.99.9"}} {
		pa, _ := semver(c.a)
		pb, _ := semver(c.b)
		if compareVersions(pa, pb) <= 0 {
			t.Errorf("%s should be newer than %s", c.a, c.b)
		}
	}
}

func TestRunnersInstanceFetchedOnlyOnI(t *testing.T) {
	f := &gitlabtest.Fake{
		RunnerJobsFn:           func(context.Context, int, int) ([]model.ProjectJob, error) { return nil, nil },
		CountInstanceRunnersFn: func(context.Context, string) (int, error) { return 7, nil },
		ListInstanceRunnersFn: func(context.Context, string, int) (model.Page[model.Runner], error) {
			return model.Page[model.Runner]{Items: []model.Runner{{ID: 900, Description: "instance-one", Type: "instance_type", Status: "online"}}, Total: 7, Next: ""}, nil
		},
	}
	v := loaded(newTestViewWith(f, true), fixtures())
	v, _ = key(v, "j")
	v, _ = key(v, "k")
	if got := f.CallNames(); contains(got, "CountInstanceRunners") || contains(got, "ListInstanceRunners") {
		t.Fatalf("instance data fetched without i: %v", got)
	}
	if !strings.Contains(uitest.Strip(v.View(118, 23)), "hidden · i counts them") {
		t.Fatalf("expected hidden hint:\n%s", uitest.Strip(v.View(118, 23)))
	}
	v, cmd := key(v, "i")
	v, _ = run(v, cmd)
	if n := count(f.CallNames(), "CountInstanceRunners"); n != 1 {
		t.Fatalf("count calls = %d", n)
	}
	if out := uitest.Strip(v.View(118, 23)); !strings.Contains(out, "instance runners · gitlab.com · 7 online of 7") ||
		!strings.Contains(out, "instance-one") {
		t.Fatalf("shown line missing:\n%s", out)
	}
	if got := uitest.Strip(v.Summary(100)); !strings.Contains(got, "4 runners + 1 instance") {
		t.Fatalf("summary = %q", got)
	}
	v, cmd = key(v, "i") // hide
	if cmd != nil {
		t.Fatal("hiding fetched")
	}
	v, cmd = key(v, "i") // show again: cached
	if cmd != nil || count(f.CallNames(), "CountInstanceRunners") != 1 {
		t.Fatalf("refetched: %v", f.CallNames())
	}
	if !strings.Contains(uitest.Strip(v.View(118, 23)), "7 online of 7") {
		t.Fatal("cached count not shown")
	}
}

func TestRunnersInstancePageTwoOnCloseBracket(t *testing.T) {
	pages := 0
	f := &gitlabtest.Fake{
		CountInstanceRunnersFn: func(context.Context, string) (int, error) { return 101, nil },
		ListInstanceRunnersFn: func(_ context.Context, _ string, page int) (model.Page[model.Runner], error) {
			pages++
			if page == 1 {
				return model.Page[model.Runner]{Items: []model.Runner{{ID: 900, Description: "instance-one", Type: "instance_type", Status: "online"}}, Total: 101, Next: "2"}, nil
			}
			return model.Page[model.Runner]{Items: []model.Runner{{ID: 901, Description: "instance-two", Type: "instance_type", Status: "online"}}, Total: 101, Next: ""}, nil
		},
	}
	v := loaded(newTestViewWith(f, true), fixtures())
	v, cmd := key(v, "i")
	v, _ = run(v, cmd)
	v.cur.Sel = len(v.projectVisible())
	v, cmd = key(v, "]")
	v, _ = run(v, cmd)
	if pages != 2 {
		t.Fatalf("page requests = %d", pages)
	}
	out := uitest.Strip(v.View(118, 23))
	if !strings.Contains(out, "instance-two") || strings.Contains(out, "… 100 more") {
		t.Fatalf("page 2 wrong:\n%s", out)
	}
}

func TestRunnersInstanceFilterAppliesAcrossSections(t *testing.T) {
	f := &gitlabtest.Fake{
		CountInstanceRunnersFn: func(context.Context, string) (int, error) { return 1, nil },
		ListInstanceRunnersFn: func(context.Context, string, int) (model.Page[model.Runner], error) {
			return model.Page[model.Runner]{Items: []model.Runner{{ID: 900, Description: "gpu-instance", Type: "instance_type", Status: "online"}}, Total: 1}, nil
		},
	}
	v := loaded(newTestViewWith(f, true), fixtures())
	v, cmd := key(v, "i")
	v, _ = run(v, cmd)
	v, _ = key(v, "/")
	for _, r := range "gpu" {
		v, _ = key(v, string(r))
	}
	v, _ = key(v, "enter")
	out := uitest.Strip(v.View(118, 23))
	if !strings.Contains(out, "gpu-instance") || strings.Contains(out, "idle-runner") {
		t.Fatalf("filter did not span both sections:\n%s", out)
	}
	if !strings.Contains(out, "1 online of 1") {
		t.Fatalf("heading did not use matching rows:\n%s", out)
	}
}

func TestRunnersInstanceHintAndErrorKeepProjectRows(t *testing.T) {
	f := &gitlabtest.Fake{
		CountInstanceRunnersFn: func(context.Context, string) (int, error) { return 3, nil },
		ListInstanceRunnersFn: func(context.Context, string, int) (model.Page[model.Runner], error) {
			return model.Page[model.Runner]{}, errors.New("boom")
		},
	}
	v := loaded(newTestViewWith(f, true), fixtures())
	v, cmd := key(v, "i")
	v, _ = run(v, cmd)
	out := uitest.Strip(v.View(118, 23))
	if !strings.Contains(out, "⚠ could not list instance runners: boom") ||
		!strings.Contains(out, "idle-runner") {
		t.Fatalf("read error replaced project rows:\n%s", out)
	}
	v.instanceItems = []model.Runner{{ID: 900, Description: "instance-one", Type: "instance_type", Status: "online"}}
	v.instanceShown = true
	v.instanceErr = nil
	v.cur.Sel = len(v.projectVisible())
	if v.Hints()[3].Label != "pause: admin only" {
		t.Fatal("instance p hint missing")
	}
	_, cmd = key(v, "p")
	if cmd != nil {
		t.Fatal("p offered or acted on an instance runner")
	}
	v.cur.Sel = 0
	if v.Hints()[3].Label != "pause/resume" {
		t.Fatalf("project p hint = %q, want pause/resume", v.Hints()[3].Label)
	}
}

func TestRunnersInstanceHeadingUsesCountAndTotal(t *testing.T) {
	items := make([]model.Runner, 100)
	for i := range items {
		items[i] = model.Runner{ID: 900 + i, Description: fmt.Sprintf("instance-%d", i), Type: "instance_type", Status: "online"}
	}
	f := &gitlabtest.Fake{
		CountInstanceRunnersFn: func(context.Context, string) (int, error) { return 201, nil },
		ListInstanceRunnersFn: func(context.Context, string, int) (model.Page[model.Runner], error) {
			return model.Page[model.Runner]{Items: items, Total: 250, Next: "2"}, nil
		},
	}
	v := loaded(newTestViewWith(f, true), fixtures())
	v, cmd := key(v, "i")
	batch := cmd().(tea.BatchMsg)
	var pageMsg, countResult tea.Msg
	for _, member := range batch {
		msg := member()
		switch msg.(type) {
		case instancePageMsg:
			pageMsg = msg
		case countMsg:
			countResult = msg
		}
	}
	nv, _ := v.Update(pageMsg)
	v = nv.(*View)
	if out := uitest.Strip(v.View(118, 23)); !strings.Contains(out, "instance runners · gitlab.com · counting online of 250") {
		t.Fatalf("heading before count result:\n%s", out)
	}
	nv, _ = v.Update(countResult)
	v = nv.(*View)
	if out := uitest.Strip(v.View(118, 23)); !strings.Contains(out, "instance runners · gitlab.com · 201 online of 250") {
		t.Fatalf("heading used loaded-page counts instead of API counts:\n%s", out)
	}
}

func TestRunnersInstanceScrollableFrames(t *testing.T) {
	setProfile(t)
	v := loaded(newTestView(), []model.Runner{{
		ID: 101, Description: "project-runner", Type: "project_type", Status: "online",
	}})
	v.instanceShown = true
	v.instanceKnown = true
	v.instanceN = 22
	v.instanceTotal = 22
	v.instanceListed = true
	v.instanceItems = make([]model.Runner, 22)
	for i := range v.instanceItems {
		v.instanceItems[i] = model.Runner{
			ID: 900 + i, Description: fmt.Sprintf("instance-%02d", i+1),
			Type: "instance_type", Status: "online",
		}
	}

	// Keep the section heading with the rows it introduces and scroll the
	// complete list beneath the fixed column header.
	initial := uitest.Strip(v.View(118, 20))
	initialLines := strings.Split(initial, "\n")
	projectLine := lineContaining(initialLines, "project-runner")
	headingLine := lineContaining(initialLines, "instance runners · gitlab.com · 22 online of 22")
	if projectLine < 0 || headingLine != projectLine+1 {
		t.Fatalf("instance heading did not follow project row:\n%s", initial)
	}
	uitest.Golden(t, "testdata/instance-list-initial.golden", initial)

	for range 22 {
		v, _ = key(v, "j")
	}
	scrolled := uitest.Strip(v.View(118, 20))
	scrolledLines := strings.Split(scrolled, "\n")
	last := lineContaining(scrolledLines, "instance-22")
	if last < 0 || !strings.Contains(scrolledLines[last], "▌ ") {
		t.Fatalf("22nd instance runner is not visible and highlighted:\n%s", scrolled)
	}
	uitest.Golden(t, "testdata/instance-list-scrolled.golden", scrolled)
	if strings.Contains(scrolledLines[last], "never") {
		t.Fatalf("instance row rendered unknown contacted_at as never: %s", scrolledLines[last])
	}
}

func TestRunnersInstanceMoreRowLoadsNextPage(t *testing.T) {
	pages := 0
	f := &gitlabtest.Fake{
		ListInstanceRunnersFn: func(_ context.Context, _ string, page int) (model.Page[model.Runner], error) {
			pages++
			if page != 2 {
				t.Fatalf("requested page %d, want 2", page)
			}
			return model.Page[model.Runner]{
				Items: []model.Runner{{ID: 901, Description: "instance-two", Type: "instance_type", Status: "online"}},
				Total: 101,
			}, nil
		},
	}
	v := loaded(newTestViewWith(f, true), []model.Runner{{
		ID: 101, Description: "project-runner", Type: "project_type", Status: "online",
	}})
	v.instanceShown = true
	v.instanceListed = true
	v.instanceTotal = 101
	v.instanceNext = "2"
	v.instanceItems = []model.Runner{{
		ID: 900, Description: "instance-01", Type: "instance_type", Status: "online",
	}}

	frame := uitest.Strip(v.View(118, 20))
	if !strings.Contains(frame, "… 100 more · ] next page (100 per page)") {
		t.Fatalf("missing more row:\n%s", frame)
	}
	v, _ = key(v, "j")
	v, _ = key(v, "j")
	frame = uitest.Strip(v.View(118, 20))
	more := lineContaining(strings.Split(frame, "\n"), "… 100 more")
	if more < 0 || !strings.Contains(strings.Split(frame, "\n")[more], "▌ ") {
		t.Fatalf("more row is not selectable:\n%s", frame)
	}
	v, cmd := key(v, "]")
	v, _ = run(v, cmd)
	if pages != 1 || !strings.Contains(uitest.Strip(v.View(118, 20)), "instance-two") {
		t.Fatalf("more-row selection did not load page 2:\n%s", uitest.Strip(v.View(118, 20)))
	}
}

func TestRunnersInstanceUnknownCellsAndSingularSummary(t *testing.T) {
	setProfile(t)
	v := loaded(newTestView(), []model.Runner{{
		ID: 101, Description: "project-runner", Type: "project_type", Status: "online",
	}})
	v.instanceShown = true
	v.instanceKnown = true
	v.instanceN = 22
	v.instanceTotal = 22
	v.instanceItems = make([]model.Runner, 22)
	for i := range v.instanceItems {
		v.instanceItems[i] = model.Runner{
			ID: 900 + i, Description: fmt.Sprintf("instance-%02d", i+1),
			Type: "instance_type", Status: "online",
		}
	}
	line := lineContaining(strings.Split(uitest.Strip(v.View(200, 20)), "\n"), "instance-01")
	if line < 0 {
		t.Fatal("instance row not rendered")
	}
	row := strings.Split(uitest.Strip(v.View(200, 20)), "\n")[line]
	if strings.Contains(row, "never") || strings.Count(row, "–") < 4 {
		t.Fatalf("unknown instance cells not rendered as dashes: %s", row)
	}
	if got := uitest.Strip(v.Summary(100)); !strings.Contains(got, "1 runner + 22 instance") {
		t.Fatalf("singular summary = %q", got)
	}
}

func lineContaining(lines []string, text string) int {
	for i, line := range lines {
		if strings.Contains(line, text) {
			return i
		}
	}
	return -1
}

func contains(s []string, x string) bool { return count(s, x) > 0 }

func count(s []string, x string) int {
	n := 0
	for _, e := range s {
		if e == x {
			n++
		}
	}
	return n
}

func pauseFake(pausedID *int, pausedTo *bool) *gitlabtest.Fake {
	return &gitlabtest.Fake{
		RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) { return nil, nil },
		SetRunnerPausedFn: func(_ context.Context, id int, p bool) error {
			*pausedID, *pausedTo = id, p
			return nil
		},
	}
}

func TestRunnersPauseConfirm(t *testing.T) {
	var pausedID int
	var pausedTo bool
	f := pauseFake(&pausedID, &pausedTo)
	v := loaded(newTestViewWith(f, true), fixtures())
	v, cmd := key(v, "p")
	if cmd != nil || !v.pending.Active() {
		t.Fatal("p should open a confirm")
	}
	if contains(f.CallNames(), "SetRunnerPaused") {
		t.Fatal("write before confirmation")
	}
	if !strings.Contains(uitest.Strip(v.View(118, 23)), "Pause runner") {
		t.Fatal("modal not rendered")
	}
	v, _ = key(v, "n")
	if v.pending.Active() || contains(f.CallNames(), "SetRunnerPaused") {
		t.Fatal("cancel must not write")
	}
	v, _ = key(v, "p")
	v, cmd = key(v, "y")
	_, msgs := run(v, cmd)
	if pausedID != 101 || !pausedTo {
		t.Fatalf("paused %d to %v", pausedID, pausedTo)
	}
	var toasted, refreshed bool
	for _, m := range msgs {
		switch m := m.(type) {
		case ui.ToastMsg:
			toasted = strings.Contains(m.Text, "paused runner #101")
		case ui.RefreshMsg:
			refreshed = true
		}
	}
	if !toasted || !refreshed {
		t.Fatalf("msgs = %#v", msgs)
	}
	wantAction(t, msgs, telemetry.ActionRunnerAction)
}

func TestRunnersPausedRunnerResumes(t *testing.T) {
	var pausedID int
	var pausedTo bool
	f := pauseFake(&pausedID, &pausedTo)
	v := loaded(newTestViewWith(f, true), fixtures())
	v, _ = key(v, "j")
	v, _ = key(v, "j")
	if !strings.Contains(uitest.Strip(v.View(118, 23)), "p resume") {
		t.Fatal("resume hint missing")
	}
	v, _ = key(v, "p")
	v, cmd := key(v, "y")
	run(v, cmd)
	if pausedID != 103 || pausedTo {
		t.Fatalf("resume sent %d %v", pausedID, pausedTo)
	}
}

// The 403 wording comes from the gitlab layer (see ui.TestEveryWriteErrorIsReadable);
// the view shows the error's user text, and other errors go through ErrText.
func TestRunnersPauseErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		key  string
		want string
	}{
		{"403 user text", userTextErr("forbidden: needs maintainer role"), "enter", "forbidden: needs maintainer role"},
		{"other error", errors.New("boom"), "y", "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var id int
			var to bool
			f := pauseFake(&id, &to)
			f.SetRunnerPausedFn = func(context.Context, int, bool) error { return tt.err }
			v := loaded(newTestViewWith(f, true), fixtures())
			v, _ = key(v, "p")
			v, cmd := key(v, tt.key)
			_, msgs := run(v, cmd)
			if len(msgs) != 1 {
				t.Fatalf("msgs = %#v", msgs)
			}
			if tm, ok := msgs[0].(ui.ToastMsg); !ok || tm.Text != tt.want {
				t.Fatalf("msgs = %#v", msgs)
			}
		})
	}
}

func TestRunnersReadOnlyBlocksPause(t *testing.T) {
	f := &gitlabtest.Fake{RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) { return nil, nil }}
	v := loaded(newTestViewWith(f, false), fixtures())
	v, cmd := key(v, "p")
	if v.pending.Active() || cmd == nil {
		t.Fatal("read-only p must toast, not confirm")
	}
	if tm := cmd().(ui.ToastMsg); tm.Text != "read-only token (needs api scope)" {
		t.Fatalf("toast = %q", tm.Text)
	}
	if contains(f.CallNames(), "SetRunnerPaused") {
		t.Fatal("write called")
	}
}

func TestRunnersEnterPushesJobs(t *testing.T) {
	f := &gitlabtest.Fake{RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) { return runnerJobs(), nil }}
	v := loaded(newTestViewWith(f, true), fixtures())
	v, _ = key(v, "j")
	_, cmd := key(v, "enter")
	if cmd == nil {
		t.Fatal("enter returned no cmd")
	}
	push, ok := cmd().(ui.PushMsg)
	if !ok {
		t.Fatalf("enter did not push: %T", cmd())
	}
	jv := push.View
	if jv.Title() != "runner #102 jobs" || jv.Subscriptions() != nil {
		t.Fatalf("title %q subs %v", jv.Title(), jv.Subscriptions())
	}
	if !strings.Contains(uitest.Strip(jv.View(100, 10)), "loading") {
		t.Fatal("expected loading state")
	}
	msg := jv.Init()()
	jv, _ = jv.Update(msg)
	out := uitest.Strip(jv.View(118, 10))
	for _, want := range []string{"JOB", "unit", "#42", "!7", "lint", "main", "running"} {
		if !strings.Contains(out, want) {
			t.Errorf("jobs view missing %q:\n%s", want, out)
		}
	}
	uitest.ForWidths(t, []int{80, 118, 200}, func(t *testing.T, w int) {
		uitest.AssertFits(t, jv.View(w, 10), w, 10)
	})
	jv, _ = jv.Update(uitest.Key("j"))
	if !strings.Contains(uitest.Strip(jv.View(118, 10)), "▌ ") {
		t.Fatal("no selection marker")
	}
}

func TestRunnersJobsFetchError(t *testing.T) {
	f := &gitlabtest.Fake{RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) {
		return nil, errors.New("boom")
	}}
	jv := ui.View(newJobsView(ui.Deps{Client: f}, model.Runner{ID: 7}, time.Now))
	jv, _ = jv.Update(jv.Init()())
	out := uitest.Strip(jv.View(118, 10))
	if !strings.Contains(out, "could not load jobs") || strings.Contains(out, "no jobs on this runner yet") {
		t.Fatalf("failed fetch must show the error, not the empty state:\n%s", out)
	}
}

func TestRunnersJobsFetchedOnSelectionAndCached(t *testing.T) {
	f := &gitlabtest.Fake{RunnerJobsFn: func(_ context.Context, id int, _ int) ([]model.ProjectJob, error) {
		if id == 101 {
			return runnerJobs(), nil
		}
		return nil, nil
	}}
	now := fixedNow
	v := newTestViewWith(f, true)
	v.now = func() time.Time { return now }
	nv, cmd := v.Update(loadedMsg{Key: v.Subscriptions()[0].Key, Items: fixtures()})
	v = nv.(*View)
	v, _ = run(v, cmd)
	if n := count(f.CallNames(), "RunnerJobs"); n != 1 {
		t.Fatalf("initial fetches = %d", n)
	}
	out := uitest.Strip(v.View(118, 23))
	for _, want := range []string{"running unit #42 !7 1:23", "✓"} {
		if !strings.Contains(out, want) {
			t.Errorf("detail missing %q:\n%s", want, out)
		}
	}
	// Staying inside the TTL does not refetch; moving to another runner does, once.
	v, cmd = key(v, "k")
	if cmd != nil {
		t.Fatal("refetched inside TTL")
	}
	v, cmd = key(v, "j")
	v, _ = run(v, cmd)
	v, cmd = key(v, "k")
	if cmd != nil || count(f.CallNames(), "RunnerJobs") != 2 {
		t.Fatalf("calls = %v", f.CallNames())
	}
	// After the TTL the next selection refreshes.
	now = now.Add(31 * time.Second)
	_, cmd = key(v, "g") // runner 101 again, its entry is stale
	if cmd == nil {
		t.Fatal("expected a fetch after the TTL")
	}
	run(v, cmd)
	if n := count(f.CallNames(), "RunnerJobs"); n != 3 {
		t.Fatalf("calls after TTL = %d", n)
	}
}

func TestRunnersDetailIdle(t *testing.T) {
	f := &gitlabtest.Fake{RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) { return nil, nil }}
	v := newTestViewWith(f, true)
	nv, cmd := v.Update(loadedMsg{Key: v.Subscriptions()[0].Key, Items: fixtures()})
	v, _ = run(nv.(*View), cmd)
	out := uitest.Strip(v.View(118, 23))
	if !strings.Contains(out, "— idle") || !strings.Contains(out, "executor docker · linux/amd64") {
		t.Fatalf("detail wrong:\n%s", out)
	}
	if !strings.Contains(out, "┌─ #101 shared-docker-01") || !strings.Contains(out, "p pause ─┐") {
		t.Fatalf("title/hint wrong:\n%s", out)
	}
}

func TestRunnersContactedTicks(t *testing.T) {
	now := fixedNow
	v := loaded(newTestView(), fixtures())
	v.now = func() time.Time { return now }
	if !strings.Contains(uitest.Strip(v.View(118, 23)), "12s ago") {
		t.Fatal("12s ago missing")
	}
	now = now.Add(8 * time.Second)
	if !strings.Contains(uitest.Strip(v.View(118, 23)), "20s ago") {
		t.Fatal("contacted did not tick")
	}
}

func TestRunnersContactedAgo(t *testing.T) {
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"minutes", fixedNow.Add(-5 * time.Minute), "5m ago"},
		{"hours", fixedNow.Add(-3 * time.Hour), "3h ago"},
		{"days", fixedNow.Add(-49 * time.Hour), "2d ago"},
		{"never", time.Time{}, "never"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := model.Runner{ID: 1, Description: "r", Status: "online", ContactedAt: tt.at}
			v := loaded(newTestView(), []model.Runner{r})
			if out := uitest.Strip(v.View(118, 23)); !strings.Contains(out, tt.want) {
				t.Errorf("want %q in:\n%s", tt.want, out)
			}
		})
	}
}

func TestRunnersSearchAndStates(t *testing.T) {
	v := loaded(newTestView(), fixtures())
	v, _ = key(v, "/")
	if !v.CapturingInput() {
		t.Fatal("search should capture input")
	}
	for _, r := range "gpu" {
		v, _ = key(v, string(r))
	}
	v, _ = key(v, "enter")
	if got := v.visible(); len(got) != 1 || got[0].ID != 104 {
		t.Fatalf("visible = %v", got)
	}
	v, _ = key(v, "esc")
	if len(v.visible()) != 4 {
		t.Fatal("esc should clear the query")
	}

	empty := loaded(newTestView(), nil)
	if !strings.Contains(uitest.Strip(empty.View(100, 23)), "no project or group runners") {
		t.Fatal("empty state missing")
	}
	fresh := newTestView()
	if !strings.Contains(uitest.Strip(fresh.View(100, 23)), "loading") {
		t.Fatal("loading state missing")
	}
	nv, _ := fresh.Update(ui.TickMsg{Frame: 3})
	if nv.(*View).frame != 3 {
		t.Fatal("tick ignored")
	}
}

func TestRunnersStaleResultsIgnored(t *testing.T) {
	v := loaded(newTestView(), fixtures())
	nv, _ := v.Update(loadedMsg{Key: "runners:other/project", Items: nil})
	if len(nv.(*View).items) != 4 {
		t.Fatal("foreign key replaced items")
	}
	nv, _ = v.Update(countMsg{Project: "other", N: 9})
	if nv.(*View).instanceKnown {
		t.Fatal("foreign count accepted")
	}
}

func buildWithJobs() *View {
	f := &gitlabtest.Fake{RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) { return runnerJobs(), nil }}
	v := newTestViewWith(f, true)
	nv, cmd := v.Update(loadedMsg{Key: v.Subscriptions()[0].Key, Items: fixtures()})
	v, _ = run(nv.(*View), cmd)
	return v
}

func TestRunnersWidths(t *testing.T) {
	setProfile(t)
	uitest.ForWidths(t, []int{80, 118, 200}, func(t *testing.T, w int) {
		v := buildWithJobs()
		for _, h := range []int{23, 5, 10} { // normal and short terminals
			uitest.AssertFits(t, v.View(w, h), w, h)
		}
		v, _ = key(v, "p")
		uitest.AssertFits(t, v.View(w, 23), w, 23) // modal overlay
	})
}

func TestRunnersColumnsByWidth(t *testing.T) {
	setProfile(t)
	for _, w := range []int{80, 118, 200} {
		t.Run(fmt.Sprintf("%d", w), func(t *testing.T) {
			header := uitest.Strip(strings.Split(buildWithJobs().View(w, 23), "\n")[1])
			for col, shown := range map[string]bool{"STATUS": true, "DESCRIPTION": true, "JOBS": w >= 118, "CONTACTED": true} {
				if strings.Contains(header, col) != shown {
					t.Errorf("column %s shown=%v want %v\n%s", col, !shown, shown, header)
				}
			}
		})
	}
}

func TestRunnersOtherTheme(t *testing.T) {
	setProfile(t)
	if err := theme.Apply("tech-innovation"); err != nil {
		t.Fatal(err)
	}
	v := buildWithJobs()
	uitest.ForWidths(t, []int{80, 118, 200}, func(t *testing.T, w int) {
		uitest.AssertFits(t, v.View(w, 23), w, 23)
	})
	if got := v.Summary(60); ansi.StringWidth(got) > 60 {
		t.Fatalf("summary too wide: %q", got)
	}
}

func jobsFake() *gitlabtest.Fake {
	return &gitlabtest.Fake{RunnerJobsFn: func(context.Context, int, int) ([]model.ProjectJob, error) { return runnerJobs(), nil }}
}

func TestRunnersStuckLoadingRecovers(t *testing.T) {
	f := jobsFake()
	now := fixedNow
	v := newTestViewWith(f, true)
	v.now = func() time.Time { return now }
	nv, cmd := v.Update(loadedMsg{Key: v.Subscriptions()[0].Key, Items: fixtures()})
	v = nv.(*View)
	if cmd == nil {
		t.Fatal("first load should fetch")
	}
	// The answer goes to another view (after enter), so the entry stays loading.
	if n := count(f.CallNames(), "RunnerJobs"); n != 0 {
		t.Fatalf("calls = %d", n)
	}
	now = now.Add(fetchTimeout / 2)
	if _, cmd = key(v, "g"); cmd != nil {
		t.Fatal("refetched while still in flight")
	}
	now = now.Add(fetchTimeout)
	v, cmd = key(v, "g")
	if cmd == nil {
		t.Fatal("stuck entry never recovers")
	}
	run(v, cmd)
	if n := count(f.CallNames(), "RunnerJobs"); n != 1 {
		t.Fatalf("calls = %d", n)
	}

	// Same for the instance count.
	f.CountInstanceRunnersFn = func(context.Context, string) (int, error) { return 3, nil }
	v, cmd = key(v, "i")
	if cmd == nil {
		t.Fatal("i should count")
	}
	v, _ = key(v, "i")
	if _, cmd = key(v, "i"); cmd != nil {
		t.Fatal("recounted while in flight")
	}
	now = now.Add(2 * fetchTimeout)
	v, _ = key(v, "i")
	if _, cmd = key(v, "i"); cmd == nil {
		t.Fatal("stuck count never recovers")
	}
}

func TestRunnersReloadDoesNotRefetch(t *testing.T) {
	f := jobsFake()
	now := fixedNow
	v := newTestViewWith(f, true)
	v.now = func() time.Time { return now }
	k := v.Subscriptions()[0].Key
	nv, cmd := v.Update(loadedMsg{Key: k, Items: fixtures()})
	v, _ = run(nv.(*View), cmd)
	now = now.Add(31 * time.Second)
	nv, cmd = v.Update(loadedMsg{Key: k, Items: fixtures()})
	if cmd != nil {
		t.Fatal("poll refreshed an expired entry")
	}
	_ = nv
	if n := count(f.CallNames(), "RunnerJobs"); n != 1 {
		t.Fatalf("RunnerJobs calls = %d, want 1", n)
	}
}

func TestRunnersSelectionDebounced(t *testing.T) {
	f := jobsFake()
	var ids []int
	f.RunnerJobsFn = func(_ context.Context, id int, _ int) ([]model.ProjectJob, error) {
		ids = append(ids, id)
		return nil, nil
	}
	v := newTestViewWith(f, true)
	nv, cmd := v.Update(loadedMsg{Key: v.Subscriptions()[0].Key, Items: fixtures()})
	v, _ = run(nv.(*View), cmd)
	ids = nil
	var ticks []tea.Cmd
	for range 3 {
		var c tea.Cmd
		v, c = key(v, "j")
		ticks = append(ticks, c)
	}
	if len(ids) != 0 {
		t.Fatalf("fetched before the timers fired: %v", ids)
	}
	for _, c := range ticks {
		v, _ = run(v, c)
	}
	if len(ids) != 1 || ids[0] != 104 {
		t.Fatalf("fetched %v, want only runner 104", ids)
	}
}

func TestRunnersNarrowSkipsDetail(t *testing.T) {
	v := loaded(newTestView(), fixtures())
	uitest.AssertFits(t, v.View(4, 23), 4, 23)
	if strings.Contains(uitest.Strip(v.View(4, 23)), "┌") {
		t.Fatal("detail box drawn at width 4")
	}
}

func TestRunnersNarrowWidths(t *testing.T) {
	loadedView := loaded(newTestView(), fixtures())
	unloadedView := newTestView()
	jv := newJobsView(ui.Deps{Client: &gitlabtest.Fake{}}, fixtures()[0], func() time.Time { return fixedNow })
	jv.Update(runnerJobsMsg{RunnerID: fixtures()[0].ID, Jobs: runnerJobs()})

	uitest.ForWidths(t, []int{1, 2, 3}, func(t *testing.T, w int) {
		for _, h := range []int{3, 20} {
			uitest.AssertFits(t, loadedView.View(w, h), w, h)
			uitest.AssertFits(t, unloadedView.View(w, h), w, h)
			uitest.AssertFits(t, jv.View(w, h), w, h)
		}
	})
}

type userTextErr string

func (e userTextErr) Error() string    { return "raw: " + string(e) }
func (e userTextErr) UserText() string { return string(e) }

func wantAction(t *testing.T, msgs []tea.Msg, action string) {
	t.Helper()
	if got := viewtest.ToastActions(msgs); !slices.Equal(got, []string{action}) {
		t.Fatalf("toast actions = %v, want [%s]", got, action)
	}
}

func TestInstanceLineDrawsTheNormalisedHost(t *testing.T) {
	for _, host := range []string{"gitlab.com\u0085", "gitlab.com "} {
		v := newTestViewWith(&gitlabtest.Fake{}, false)
		v.deps.Context.Host = host
		v.instanceShown, v.instanceBusy = true, true
		line := v.instanceLine(120)
		if strings.ContainsAny(line, "\u0085 ") || !strings.Contains(line, "gitlab.com") {
			t.Errorf("host %q drawn raw: %q", host, line)
		}
	}
}
