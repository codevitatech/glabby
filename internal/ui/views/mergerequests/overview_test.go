package mergerequests

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest/viewtest"
)

func ovMR() model.MergeRequest {
	mr := fixtures()[0]
	mr.ApprovedBy = []string{"alice"}
	return mr
}

func ovDetail() model.MergeRequestDetail {
	return model.MergeRequestDetail{
		Description:   "Groups the cart items per seller.\n\nSecond paragraph.\nThird.\nFourth line.\nFifth line is cut.",
		WebURL:        "https://gitlab.com/acme/payments/-/merge_requests/52",
		SourceProject: "acme/payments", TargetProject: "acme/payments",
		FileCount: 4, Additions: 410, Deletions: 20,
		Files: []model.FileStat{{Path: "cart/seller.go", Additions: 300, Deletions: 12}, {Path: "cart/new.go", Additions: 110}},
	}
}

func ovDiffs() model.MergeRequestDiffs {
	return model.MergeRequestDiffs{Files: []model.FileDiff{
		{OldPath: "cart/seller.go", NewPath: "cart/seller.go", Status: 'M', Additions: 1, Deletions: 1},
		{OldPath: "cart/new.go", NewPath: "cart/new.go", Status: 'A'},
		{OldPath: "old/name.go", NewPath: "new/name.go", Status: 'R', Additions: 2, Deletions: 3},
		{OldPath: "gone.go", NewPath: "gone.go", Status: 'D', Deletions: 40},
	}}
}

func newOverview(f *gitlabtest.Fake) *Overview {
	v := NewOverview(deps(f, true), ovMR())
	v.now = func() time.Time { return fixedNow }
	return v
}

func ovLoad(v *Overview, d model.MergeRequestDetail, df model.MergeRequestDiffs) *Overview {
	v.Update(ui.ResizeMsg{Width: 100, Height: 24})
	v.Update(detailMsg{Project: "g/p", IID: v.mr.IID, Gen: v.gen, Detail: d})
	v.Update(diffsMsg{Project: "g/p", IID: v.mr.IID, Gen: v.gen, Diffs: df})
	return v
}

func TestOverviewGolden(t *testing.T) {
	v := newOverview(&gitlabtest.Fake{})
	v.Init()
	ovLoad(v, ovDetail(), ovDiffs())
	got := uitest.Strip(v.View(100, 16))
	uitest.Golden(t, "testdata/overview_open.golden", got)
	for _, s := range []string{
		"!52  feat(cart)", "● open", "mert → main from 46-cart-seller", "approvals 1/2 (alice)", "pipeline passed #132",
		"changed files (4) · +410 −20", "old/name.go → new/name.go", "+300 −12",
	} {
		if !strings.Contains(got, s) {
			t.Errorf("render misses %q", s)
		}
	}
	if strings.Contains(got, "Fifth") {
		t.Error("description shows more than 4 lines")
	}
}

func TestOverviewFork(t *testing.T) {
	v := newOverview(&gitlabtest.Fake{})
	d := ovDetail()
	d.Fork, d.SourceProject = true, "stranger/payments"
	ovLoad(v, d, ovDiffs())
	uitest.Golden(t, "testdata/overview_fork.golden", uitest.Strip(v.View(100, 16)))
}

func TestOverviewTooLargeAndMore(t *testing.T) {
	v := newOverview(&gitlabtest.Fake{})
	df := ovDiffs()
	df.Files[0].TooLarge = true
	df.More = 3
	ovLoad(v, ovDetail(), df)
	got := uitest.Strip(v.View(100, 16))
	uitest.Golden(t, "testdata/overview_more.golden", got)
	if !strings.Contains(got, "+3 more files · o opens in the browser") {
		t.Errorf("missing more row:\n%s", got)
	}
}

func TestOverviewLoadingAndError(t *testing.T) {
	v := newOverview(&gitlabtest.Fake{})
	v.Update(ui.ResizeMsg{Width: 100, Height: 24})
	if got := uitest.Strip(v.View(100, 24)); !strings.Contains(got, "loading merge request…") {
		t.Errorf("no loading text:\n%s", got)
	}
	v.Update(diffsMsg{Project: "g/p", IID: 52, Gen: v.gen, Err: errors.New("boom")})
	if got := uitest.Strip(v.View(100, 24)); !strings.Contains(got, "boom") {
		t.Errorf("no error text:\n%s", got)
	}
	_, cmd := v.Update(uitest.Key("r"))
	if cmd == nil || v.haveDiffs || v.diffsErr != nil {
		t.Error("r must reload and clear the error")
	}
}

func TestOverviewDropsStaleMessages(t *testing.T) {
	v := newOverview(&gitlabtest.Fake{})
	v.Init()
	gen := v.gen
	v.Update(detailMsg{Project: "g/p", IID: 99, Gen: gen, Detail: ovDetail()})
	v.Update(detailMsg{Project: "other/p", IID: 52, Gen: gen, Detail: ovDetail()})
	v.Update(diffsMsg{Project: "g/p", IID: 52, Gen: gen - 1, Diffs: ovDiffs()})
	if v.haveDetail || v.haveDiffs {
		t.Fatal("a mismatching answer was drawn")
	}
	v.Update(uitest.Key("esc"))
	v.Update(detailMsg{Project: "g/p", IID: 52, Gen: gen, Detail: ovDetail()})
	if v.haveDetail {
		t.Fatal("an answer after esc was drawn")
	}
}

func TestOverviewReadsThroughClient(t *testing.T) {
	f := &gitlabtest.Fake{
		MergeRequestDetailFn: func(_ context.Context, project string, iid int) (model.MergeRequestDetail, error) {
			if project != "g/p" || iid != 52 {
				t.Errorf("detail read %s !%d", project, iid)
			}
			return ovDetail(), nil
		},
		MergeRequestDiffsFn: func(context.Context, string, int) (model.MergeRequestDiffs, error) { return ovDiffs(), nil },
	}
	d := &viewtest.Driver{View: newOverview(f)}
	d.Open()
	got := uitest.Strip(d.View.View(100, 16))
	if !strings.Contains(got, "cart/seller.go") || !strings.Contains(got, "Groups the cart") {
		t.Fatalf("not loaded:\n%s", got)
	}
}

func TestOverviewNoSubscriptions(t *testing.T) {
	if got := newOverview(&gitlabtest.Fake{}).Subscriptions(); len(got) != 0 {
		t.Fatalf("subscriptions = %v", got)
	}
}

func TestOverviewCursorAndEnterSeam(t *testing.T) {
	v := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), ovDiffs())
	for _, k := range []string{"j", "j", "down"} {
		v.Update(uitest.Key(k))
	}
	if v.cur.Sel != 3 {
		t.Fatalf("sel = %d", v.cur.Sel)
	}
	v.Update(uitest.Key("g"))
	if v.cur.Sel != 0 {
		t.Fatalf("g: sel = %d", v.cur.Sel)
	}
	if _, cmd := v.Update(uitest.Key("enter")); cmd == nil {
		t.Error("enter must open the diff view")
	}
	found := false
	for _, h := range v.Hints() {
		found = found || (h.Key == "enter" && h.Label == "diff")
	}
	if !found {
		t.Error("enter diff must be hinted")
	}
}

func TestOverviewPipelineKey(t *testing.T) {
	v := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), ovDiffs())
	_, cmd := v.Update(uitest.Key("p"))
	ms := uitest.Msgs(cmd)
	if len(ms) != 1 {
		t.Fatalf("msgs = %v", ms)
	}
	if push, ok := ms[0].(ui.PushMsg); !ok || push.View.Title() != "#132" {
		t.Fatalf("msg = %#v", ms[0])
	}
}

func TestOverviewOpenBrowser(t *testing.T) {
	var opened []string
	clip := &viewtest.Clip{}
	v := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), ovDiffs())
	v.open = func(u string) error { opened = append(opened, u); return nil }
	v.deps.Clipboard = clip
	_, cmd := v.Update(uitest.Key("o"))
	if got := toasts(cmd); len(got) != 1 || got[0] != "opened in the browser" || len(opened) != 1 {
		t.Fatalf("toasts %v opened %v", got, opened)
	}
	bad := ovDetail()
	bad.WebURL = "https://evil.example/x"
	v.Update(detailMsg{Project: "g/p", IID: 52, Gen: v.gen, Detail: bad})
	_, cmd = v.Update(uitest.Key("o"))
	got := toasts(cmd)
	if len(got) != 1 || got[0] != "copied link: link is not on gitlab.com" || len(opened) != 1 || len(clip.Got) != 1 || clip.Got[0] != bad.WebURL {
		t.Fatalf("toasts %v opened %v clip %v", got, opened, clip.Got)
	}
}

func TestOverviewOpenFailureCopies(t *testing.T) {
	clip := &viewtest.Clip{}
	v := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), ovDiffs())
	v.open = func(string) error { return errors.New("no opener") }
	v.deps.Clipboard = clip
	_, cmd := v.Update(uitest.Key("o"))
	if got := toasts(cmd); len(got) != 1 || got[0] != "copied link: no opener" || len(clip.Got) != 1 {
		t.Fatalf("toasts %v clip %v", got, clip.Got)
	}
}

func TestOverviewApproveAndMerge(t *testing.T) {
	f := &gitlabtest.Fake{}
	v := ovLoad(newOverview(f), ovDetail(), ovDiffs())
	if _, cmd := v.Update(uitest.Key("a")); cmd != nil || !v.CapturingInput() {
		t.Fatal("a must open a confirm")
	}
	if got := uitest.Strip(v.View(100, 24)); !strings.Contains(got, "Approve") {
		t.Errorf("no dialog:\n%s", got)
	}
	_, cmd := v.Update(uitest.Key("y"))
	var approved bool
	for _, m := range uitest.Msgs(cmd) {
		if a, ok := m.(approvedMsg); ok {
			approved = true
			v.Update(a)
		}
	}
	if !approved || v.mr.ApprovalsGiven != 2 || !v.mr.ApprovedByMe {
		t.Fatalf("approved=%v mr=%+v", approved, v.mr)
	}
	v.Update(uitest.Key("m"))
	if !v.CapturingInput() {
		t.Fatal("m must open the merge form")
	}
	uitest.AssertFits(t, v.View(80, 24), 80, 24)
	v.Update(mergedMsg{Scope: v.act.scope(), IID: 52})
	if v.state != "merged" {
		t.Fatalf("state = %q", v.state)
	}
}

func TestOverviewReadOnly(t *testing.T) {
	v := NewOverview(deps(&gitlabtest.Fake{}, false), ovMR())
	_, cmd := v.Update(uitest.Key("a"))
	if got := toasts(cmd); len(got) != 1 {
		t.Fatalf("toasts = %v", got)
	}
}

var bidi = string(rune(0x202e))

func TestOverviewHostileText(t *testing.T) {
	mr := ovMR()
	mr.Title = "t\x1b]52;c;ZXZpbA==\x07\x1b[2J" + strings.Repeat("x", 500)
	v := NewOverview(deps(&gitlabtest.Fake{}, true), mr)
	d := ovDetail()
	d.Description = "\x1b]52;c;ZXZpbA==\x07evil" + bidi + strings.Repeat("y", 1000)
	df := ovDiffs()
	df.Files[0].NewPath = "a\x1b[2Jb" + bidi + strings.Repeat("z", 400)
	ovLoad(v, d, df)
	out := v.View(80, 24)
	if strings.ContainsAny(out, "\x07"+bidi) || strings.Contains(out, "]52") {
		t.Fatalf("unsafe text drawn: %q", out)
	}
	uitest.AssertFits(t, out, 80, 24)
}

func TestOverviewFitsEverySize(t *testing.T) {
	v := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), func() model.MergeRequestDiffs { d := ovDiffs(); d.More = 2; return d }())
	uitest.CheckScreen(t, func(w, h int) string { return v.View(w, h) })
}

var _ tea.Msg = detailMsg{}

// The state comes from the server, not from the list's filter (#214 review).
func TestOverviewStateFromServer(t *testing.T) {
	v := newOverview(&gitlabtest.Fake{})
	v.state = ""
	d := ovDetail()
	d.State = "merged"
	ovLoad(v, d, ovDiffs())
	if out := uitest.Strip(v.View(100, 16)); !strings.Contains(out, "● merged") {
		t.Fatalf("server state not drawn:\n%s", out)
	}
}

func TestOverviewDescriptionLinesAndCounts(t *testing.T) {
	d := ovDetail()
	d.Description = strings.Repeat("line\n", 5000)
	v := ovLoad(newOverview(&gitlabtest.Fake{}), d, ovDiffs())
	if got := len(v.descriptionLines(80)); got != descLines {
		t.Errorf("description lines = %d, want %d", got, descLines)
	}
	if a, del := v.fileCounts(ovDiffs().Files[0]); a != 300 || del != 12 {
		t.Errorf("fileCounts = %d, %d; want the detail's 300, 12", a, del)
	}
	if a, del := v.fileCounts(ovDiffs().Files[3]); a != 0 || del != 40 {
		t.Errorf("fileCounts fallback = %d, %d", a, del)
	}
}
