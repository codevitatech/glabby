package mergerequests

import (
	"fmt"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func edgeFiles() []model.FileDiff {
	huge := "@@ -1,1 +1,1 @@\n-" + strings.Repeat("old ", 60000) + "\n+" + strings.Repeat("宽é\t", 40000) + "\n"
	hostile := "@@ -1 +1 @@\n-a\x1b]52;c;ZXZpbA==\x07b\n+\x1b[2J\x1b[31mred\x9b0m\r\x00\n \\ No newline\n"
	var many strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&many, "@@ -%d,1 +%d,1 @@\n-x\n+y\n", i*3+1, i*3+1)
	}
	return []model.FileDiff{
		{OldPath: "bin.png", NewPath: "bin.png", Status: 'M', Binary: true},
		{OldPath: "old.go", NewPath: "new.go", Status: 'R'},
		{OldPath: "gone.go", Status: 'D', Diff: "@@ -1,2 +0,0 @@\n-a\n-b\n"},
		{NewPath: "added.go", Status: 'A', Diff: "@@ -0,0 +1 @@\n+a\n"},
		{OldPath: "huge.txt", NewPath: "huge.txt", Status: 'M', Diff: huge, Truncated: true},
		{OldPath: "host.txt", NewPath: "host.txt", Status: 'M', Diff: hostile},
		{OldPath: "many.txt", NewPath: "many.txt", Status: 'M', Diff: many.String()},
		{OldPath: "big", NewPath: "big", Status: 'M', TooLarge: true},
		{},
	}
}

// Every kind of file, every key, every size: nothing panics, nothing
// overflows the frame and no control byte reaches the terminal.
func TestDiffViewEveryFileKindEveryKeyFits(t *testing.T) {
	keys := []string{"j", "k", "down", "up", "pgdown", "pgup", "ctrl+f", "ctrl+b", "g", "G", "home", "end", "n", "N", "]", "[", " ", "x"}
	for _, sz := range [][2]int{{1, 1}, {2, 3}, {13, 5}, {80, 24}, {118, 30}, {200, 60}} {
		w, h := sz[0], sz[1]
		v := newDV(edgeFiles(), 0)
		v.Update(ui.ResizeMsg{Width: w, Height: h})
		for range 3 {
			for _, k := range keys {
				v.Update(uitest.Key(k))
				out := v.View(w, h)
				if uitest.Dirty(out) {
					t.Fatalf("%dx%d after %q: control bytes in frame %q", w, h, k, out)
				}
				uitest.AssertFits(t, uitest.Strip(out), w, h)
			}
		}
		for i := range edgeFiles() {
			v.show(i)
			v.Update(uitest.Key("n"))
			v.Update(uitest.Key("G"))
			uitest.AssertFits(t, uitest.Strip(v.View(w, h)), w, h)
		}
	}
}

// A file with no hunks never leaves the hunk counter at 0/0 nonsense.
func TestDiffViewHeaderCounts(t *testing.T) {
	v := newDV(edgeFiles(), 2)
	if h := uitest.Strip(v.View(100, 6)); !strings.Contains(h, "file 3/9 · hunk 1/1") {
		t.Fatalf("deleted file header:\n%s", h)
	}
	v.show(0)
	if h := uitest.Strip(v.View(100, 6)); !strings.Contains(h, "hunk 0/0") || !strings.Contains(h, "binary file") {
		t.Fatalf("binary file:\n%s", h)
	}
}

// 2000 hunks: n and N walk them without a quadratic stall (the test would
// time out under -race otherwise) and reach the last one.
func TestDiffViewManyHunks(t *testing.T) {
	v := newDV(edgeFiles(), 6)
	v.Update(ui.ResizeMsg{Width: 100, Height: 20})
	for range 2000 {
		v.Update(uitest.Key("n"))
	}
	if h := uitest.Strip(v.View(100, 20)); !strings.Contains(h, "hunk 2000/2000") {
		t.Fatalf("last hunk not reached:\n%s", h)
	}
}

// 300 files plus "more": the overview scrolls to the end and enter opens the
// last one.
func TestOverviewHugeMergeRequest(t *testing.T) {
	var files []model.FileDiff
	for i := range 300 {
		files = append(files, model.FileDiff{OldPath: fmt.Sprintf("d/%d.go", i), NewPath: fmt.Sprintf("d/%d.go", i), Status: 'M', Diff: "@@ -1 +1 @@\n-a\n+b\n"})
	}
	for _, sz := range [][2]int{{80, 24}, {200, 60}} {
		ov := newOverview(&gitlabtest.Fake{})
		ov.Update(ui.ResizeMsg{Width: sz[0], Height: sz[1]})
		ovLoad(ov, ovDetail(), model.MergeRequestDiffs{Files: files, More: 1700, Truncated: true})
		ov.Update(ui.ResizeMsg{Width: sz[0], Height: sz[1]})
		for _, k := range []string{"G", "end", "pgdown", "j"} {
			ov.Update(uitest.Key(k))
			uitest.AssertFits(t, uitest.Strip(ov.View(sz[0], sz[1])), sz[0], sz[1])
		}
		out := uitest.Strip(ov.View(sz[0], sz[1]))
		if !strings.Contains(out, "299.go") || !strings.Contains(out, "1700") {
			t.Errorf("%v: end of list or the more-count missing:\n%s", sz, out)
		}
	}
}

// An MR with no files and no pipeline: overview, keys and p behave.
func TestOverviewEmptyMergeRequestNoPipeline(t *testing.T) {
	mr := ovMR()
	mr.Pipeline = nil
	ov := NewOverview(deps(&gitlabtest.Fake{}, true), mr)
	ovLoad(ov, model.MergeRequestDetail{}, model.MergeRequestDiffs{})
	for _, k := range []string{"enter", "j", "k", "G", "p", "o", "P", "a", "u", "r"} {
		_, cmd := ov.Update(uitest.Key(k))
		uitest.Msgs(cmd)
		uitest.AssertFits(t, uitest.Strip(ov.View(80, 24)), 80, 24)
		ov.Update(uitest.Key("esc"))
		ov.left = false
	}
	_, cmd := ov.Update(uitest.Key("p"))
	if got := toasts(cmd); len(got) != 1 || got[0] != "no pipeline" {
		t.Fatalf("p without pipeline: %v", got)
	}
}
