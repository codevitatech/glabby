package mergerequests

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

const twoHunks = "@@ -1,4 +1,4 @@ func a\n one\n-two\n+TWO\n three\n four\n@@ -20,3 +20,4 @@ func b\n x\n+added\n y\n z\n"

func dvFiles() []model.FileDiff {
	return []model.FileDiff{
		{OldPath: "cart/seller.go", NewPath: "cart/seller.go", Status: 'M', Diff: twoHunks, Additions: 2, Deletions: 1},
		{OldPath: "cart/new.go", NewPath: "cart/new.go", Status: 'A', Diff: "@@ -0,0 +1,2 @@\n+a\n+b\n", Additions: 2},
		{OldPath: "big.bin", NewPath: "big.bin", Status: 'M', TooLarge: true},
	}
}

func newDV(files []model.FileDiff, index int) *diffView {
	d := ui.Deps{Context: config.Context{Name: "t", Host: "gitlab.com"}, Project: "g/p"}
	v := newDiffView(d, ovMR(), files, index, "https://gitlab.com/acme/payments/-/merge_requests/52")
	v.Update(ui.ResizeMsg{Width: 104, Height: 12})
	return v
}

func dvPress(v *diffView, keys ...string) {
	for _, k := range keys {
		v.Update(uitest.Key(k))
	}
}

func TestDiffViewGolden(t *testing.T) {
	v := newDV(dvFiles(), 0)
	got := uitest.Strip(v.View(104, 12))
	uitest.Golden(t, "testdata/diffview_two_hunks.golden", got)
	for _, s := range []string{"file 1/3 · hunk 1/2 · +2 −1", "@@ -1,4 +1,4 @@ func a", "    2       -two", "        2 +TWO"} {
		if !strings.Contains(got, s) {
			t.Errorf("render misses %q:\n%s", s, got)
		}
	}
	if v.Title() != "seller.go" {
		t.Errorf("title = %q", v.Title())
	}
}

func TestDiffViewHunkKeys(t *testing.T) {
	v := newDV(dvFiles(), 0)
	dvPress(v, "n")
	if v.off != 6 || v.hunkNo() != 2 {
		t.Fatalf("n: off=%d hunk=%d", v.off, v.hunkNo())
	}
	dvPress(v, "n")
	if v.off != 6 {
		t.Fatalf("n at the last hunk moved to %d", v.off)
	}
	dvPress(v, "N")
	if v.off != 0 || v.hunkNo() != 1 {
		t.Fatalf("N: off=%d hunk=%d", v.off, v.hunkNo())
	}
	dvPress(v, "N")
	if v.off != 0 {
		t.Fatalf("N at the first hunk moved to %d", v.off)
	}
}

func TestDiffViewFileKeys(t *testing.T) {
	v := newDV(dvFiles(), 0)
	dvPress(v, "n", "]")
	if v.index != 1 || v.off != 0 || !strings.Contains(uitest.Strip(v.View(104, 12)), "file 2/3 · hunk 1/1") {
		t.Fatalf("]: index=%d off=%d", v.index, v.off)
	}
	dvPress(v, "]", "]", "]")
	if v.index != 2 {
		t.Fatalf("] past the last file: index=%d", v.index)
	}
	dvPress(v, "[", "[", "[")
	if v.index != 0 {
		t.Fatalf("[ past the first file: index=%d", v.index)
	}
}

func TestDiffViewParsesOnce(t *testing.T) {
	v := newDV(dvFiles(), 0)
	p := v.parsed[0]
	v.View(104, 12)
	v.View(104, 12)
	dvPress(v, "]", "[")
	if v.parsed[0] != p {
		t.Error("file 0 was parsed again")
	}
	if _, ok := v.parsed[2]; ok {
		t.Error("a file not shown was parsed")
	}
}

func TestDiffViewScroll(t *testing.T) {
	v := newDV(dvFiles(), 0)
	dvPress(v, "j", "j")
	if v.off != 2 {
		t.Fatalf("off=%d", v.off)
	}
	dvPress(v, "k", "k", "k")
	if v.off != 0 {
		t.Fatalf("off=%d", v.off)
	}
	v.Update(ui.ResizeMsg{Width: 104, Height: 5})
	dvPress(v, "G")
	if v.off == 0 {
		t.Fatal("G did not scroll")
	}
	dvPress(v, "g")
	if v.off != 0 {
		t.Fatal("g did not return")
	}
	v.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if v.off != 4 {
		t.Fatalf("pgdn off=%d", v.off)
	}
}

func TestDiffViewPlaceholders(t *testing.T) {
	v := newDV(dvFiles(), 2)
	if got := uitest.Strip(v.View(104, 12)); !strings.Contains(got, "too large · o opens in the browser") {
		t.Errorf("no placeholder:\n%s", got)
	}
	for _, f := range []model.FileDiff{{NewPath: "b", Collapsed: true}, {NewPath: "c", TooLarge: true}} {
		w := newDV([]model.FileDiff{f}, 0)
		if got := uitest.Strip(w.View(104, 12)); !strings.Contains(got, "too large · o opens in the browser") {
			t.Errorf("%+v: no placeholder", f)
		}
	}
	tr := newDV([]model.FileDiff{{NewPath: "t", Diff: "@@ -1 +1 @@\n-a\n+b\n", Truncated: true}}, 0)
	if got := uitest.Strip(tr.View(104, 12)); !strings.Contains(got, "diff cut at 256 KiB · o opens in the browser") {
		t.Errorf("no cut line:\n%s", got)
	}
}

func TestDiffViewHostile(t *testing.T) {
	text := "@@ -9999999999,1 +0,0 @@\n" +
		"+\x1b]52;c;ZXZpbA==\x07evil\x1b[2J\n" +
		"+bidi \u202eabc\u202c end\n" +
		"+nul\x00byte\n" +
		"+" + strings.Repeat("界", 1<<19) + "\n" +
		"-" + strings.Repeat("x", 1<<20) + "\n"
	for _, w := range []int{20, 60, 104} {
		v := newDV([]model.FileDiff{{OldPath: "p\x1b[2J", NewPath: "p\x1b]52;c;x\x07", Diff: text}}, 0)
		out := v.View(w, 12)
		uitest.AssertFits(t, out, w, 12)
		plain := ansi.Strip(out)
		for _, bad := range []string{"\x1b]", "\x00", "\u202e", "\x07"} {
			if strings.Contains(plain, bad) {
				t.Errorf("width %d: output has %q", w, bad)
			}
		}
		if strings.Contains(out, "\x1b[2J") || strings.Contains(out, "\x1b]52") {
			t.Errorf("width %d: output has a control sequence", w)
		}
		_ = v.Title()
	}
}

func TestDiffViewEscReturnsToFile(t *testing.T) {
	ov := ovLoad(newOverview(&gitlabtest.Fake{}), ovDetail(), ovDiffs())
	cmd := ov.openFile(1)
	ms := uitest.Msgs(cmd)
	if len(ms) != 1 {
		t.Fatalf("msgs = %v", ms)
	}
	push, ok := ms[0].(ui.PushMsg)
	if !ok {
		t.Fatalf("msg = %T", ms[0])
	}
	dv := push.View.(*diffView)
	if dv.index != 1 {
		t.Fatalf("index = %d", dv.index)
	}
	// per-file counts come from the detail stats, not the diff
	if dv.files[0].Additions != 300 || dv.files[0].Deletions != 12 {
		t.Errorf("counts = +%d −%d", dv.files[0].Additions, dv.files[0].Deletions)
	}
	dv.Update(uitest.Key("]"))
	_, cmd = dv.Update(uitest.Key("esc"))
	if ms := uitest.Msgs(cmd); len(ms) != 1 {
		t.Fatalf("esc msgs = %v", ms)
	} else if _, ok := ms[0].(ui.PopMsg); !ok {
		t.Fatalf("esc msg = %T", ms[0])
	}
	if ov.cur.Sel != 2 {
		t.Fatalf("overview cursor = %d, want 2", ov.cur.Sel)
	}
}

type fakeClip struct{ got string }

func (c *fakeClip) Copy(s string) error { c.got = s; return nil }

func TestDiffViewOpenBrowser(t *testing.T) {
	v := newDV(dvFiles(), 0)
	var opened string
	v.open = func(u string) error { opened = u; return nil }
	_, cmd := v.Update(uitest.Key("o"))
	uitest.Msgs(cmd)
	// sha1("cart/seller.go")
	if !strings.HasPrefix(opened, "https://gitlab.com/acme/payments/-/merge_requests/52/diffs#") || len(opened) != len("https://gitlab.com/acme/payments/-/merge_requests/52/diffs#")+40 {
		t.Fatalf("opened %q", opened)
	}

	clip := &fakeClip{}
	w := newDV(dvFiles(), 0)
	w.deps.Clipboard = clip
	w.webURL = "https://evil.example/x"
	w.open = func(string) error { t.Fatal("foreign host opened"); return nil }
	_, cmd = w.Update(uitest.Key("o"))
	ms := uitest.Msgs(cmd)
	if !strings.HasPrefix(clip.got, "https://evil.example/x/diffs#") || len(ms) != 1 {
		t.Fatalf("clip %q msgs %v", clip.got, ms)
	}
}
