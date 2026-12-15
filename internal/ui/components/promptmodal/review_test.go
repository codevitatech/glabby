package promptmodal

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func reviewFixture() prompt.ReviewInput {
	return prompt.ReviewInput{
		Project: "acme/payments", IID: 52, Title: "feat(cart): group items per seller", Author: "mert",
		State: "open", Source: "46-cart-seller", Target: "main", Labels: []string{"backend"},
		Approvals: "1/2", Pipeline: "passed #132", Description: "Groups the cart items per seller.",
		Files: []model.FileDiff{
			{NewPath: "cart/seller.go", Status: 'M', Additions: 1, Deletions: 1, Diff: "@@ -1,2 +1,2 @@\n-old\n+new\n"},
			{NewPath: ".env.production", Status: 'A', Additions: 1, Diff: "@@ -0,0 +1 @@\n+MODE=production\n"},
			{NewPath: "docs/readme.md", Status: 'M', Additions: 1, Diff: "@@ -1 +1 @@\n-a\n+b\n"},
		},
	}
}

func reviewDeps(tool string) ui.Deps {
	d := ui.Deps{Clipboard: &copyRecorder{}}
	if tool != "" {
		d.AI = &aihandoff.Command{Path: "/bin/" + tool, Tool: tool, Args: []string{"{prompt}"}}
	}
	return d
}

func press(r *Review, keys ...string) {
	for _, k := range keys {
		r.StepKey(uitest.Key(k))
	}
}

func TestReviewGolden(t *testing.T) {
	r := OpenReview(reviewDeps("aitool"), reviewFixture())
	uitest.Golden(t, "testdata/review_preview.golden", uitest.Strip(r.View(100, 36)))
	press(r, "f")
	uitest.Golden(t, "testdata/review_files.golden", uitest.Strip(r.View(100, 14)))
}

func TestReviewSectionRowAndStats(t *testing.T) {
	r := OpenReview(reviewDeps("claude"), reviewFixture())
	out := uitest.Strip(r.View(118, 40))
	for _, want := range []string{
		"review prompt for an AI assistant",
		"[x] metadata  [x] description  [x] diff 2/3 files  [x] pipeline",
		"1 file skipped", "2 of 3 files", "0 API calls", "y copy  a ask claude  tab section  f files  esc close",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	press(r, "tab", "tab", " ") // diff section off
	if res := r.Result(); res.Text == "" || strings.Contains(res.Text, "### Files") {
		t.Fatalf("diff still in the prompt:\n%s", res.Text)
	}
	press(r, "tab", "tab") // wraps to metadata
	if r.section != 0 {
		t.Fatalf("section = %d after wrap, want 0", r.section)
	}
}

func TestReviewSpaceIncludesSkippedFile(t *testing.T) {
	r := OpenReview(reviewDeps("claude"), reviewFixture())
	if got := r.Result().Skipped; len(got) != 1 || got[0] != ".env.production" {
		t.Fatalf("skipped = %v", got)
	}
	press(r, "f", "j", " ") // cursor on .env.production
	files := uitest.Strip(r.View(100, 14))
	if !strings.Contains(files, "[x] .env.production") {
		t.Fatalf("file not ticked:\n%s", files)
	}
	res := r.Result()
	if len(res.Skipped) != 0 || len(res.Included) != 3 || !strings.Contains(res.Text, "MODE=production") {
		t.Fatalf("after space: skipped=%v included=%v", res.Skipped, res.Included)
	}
	press(r, "esc")
	out := uitest.Strip(r.View(118, 40))
	if strings.Contains(out, "skipped") || !strings.Contains(out, "3 of 3 files") {
		t.Fatalf("stats did not change:\n%s", out)
	}
	press(r, " ") // back in the preview, space toggles the section, not the file
	if r.opt.Metadata {
		t.Fatal("space in the preview did not toggle the section")
	}
}

func TestReviewFilesEscReturnsAndEscCloses(t *testing.T) {
	r := OpenReview(reviewDeps(""), reviewFixture())
	if closed, _ := r.StepKey(uitest.Key("f")); closed {
		t.Fatal("f closed")
	}
	if closed, _ := r.StepKey(uitest.Key("esc")); closed || r.files {
		t.Fatal("esc in the file list should return to the preview")
	}
	press(r, "f", "enter")
	if r.files {
		t.Fatal("enter should return to the preview")
	}
	if closed, _ := r.StepKey(uitest.Key("esc")); !closed {
		t.Fatal("esc in the preview should close")
	}
}

func TestReviewDroppedFileNote(t *testing.T) {
	in := reviewFixture()
	big := strings.Repeat("+some added line of code here\n", 1800) // ~52 KiB
	in.Files = []model.FileDiff{
		{NewPath: "a.go", Status: 'M', Diff: "@@ -1 +1 @@\n" + big},
		{NewPath: "b.go", Status: 'M', Diff: "@@ -1 +1 @@\n" + big},
		{NewPath: "c.go", Status: 'M', Diff: "@@ -1 +1 @@\n" + big},
	}
	r := OpenReview(reviewDeps("claude"), in)
	if len(r.Result().Dropped) == 0 {
		t.Fatalf("nothing dropped, text %d bytes", len(r.Result().Text))
	}
	want := fmt.Sprintf("dropped: over the %d KiB cap", prompt.MaxArg()>>10)
	press(r, "f")
	if out := uitest.Strip(r.View(110, 14)); !strings.Contains(out, want) || !strings.Contains(uitest.Strip(r.View(110, 14)), "KiB") {
		t.Fatalf("no drop note %q:\n%s", want, out)
	}
	press(r, "esc")
	if out := uitest.Strip(r.View(118, 40)); !strings.Contains(out, "dropped over the cap") {
		t.Fatalf("stats lack the dropped count:\n%s", out)
	}
}

func TestReviewAskRefusedWhenNotFitting(t *testing.T) {
	in := reviewFixture()
	in.Description = strings.Repeat("word ", 40<<10) // 200 KiB, over both caps
	r := OpenReview(reviewDeps("claude"), in)
	closed, cmd := r.StepKey(uitest.Key("a"))
	if closed || cmd == nil {
		t.Fatalf("a on a prompt that does not fit: closed=%v cmd nil=%v", closed, cmd == nil)
	}
	msg, _ := cmd().(ui.ToastMsg)
	want := fmt.Sprintf("prompt is over the %d KiB limit even without optional files; y copies it", prompt.MaxArg()>>10)
	if msg.Text != want {
		t.Fatalf("toast = %q, want %q", msg.Text, want)
	}
	if closed, cmd := r.StepKey(uitest.Key("y")); !closed || cmd == nil {
		t.Fatal("y must still copy")
	}
}

func TestReviewNoAskWithoutTool(t *testing.T) {
	r := OpenReview(reviewDeps(""), reviewFixture())
	out := uitest.Strip(r.View(118, 40))
	if strings.Contains(out, "a ask") || !strings.Contains(out, "y copy  tab section  f files  esc close") {
		t.Fatalf("key row without tool:\n%s", out)
	}
	if closed, cmd := r.StepKey(uitest.Key("a")); closed || cmd != nil {
		t.Fatal("a without a tool did something")
	}
}

func TestReviewCopyCopiesFullText(t *testing.T) {
	d := reviewDeps("claude")
	rec := &copyRecorder{}
	d.Clipboard = rec
	r := OpenReview(d, reviewFixture())
	closed, cmd := r.StepKey(uitest.Key("y"))
	if !closed || cmd == nil {
		t.Fatal("y did not close with a copy")
	}
	toast, _ := cmd().(ui.ToastMsg)
	if rec.text != r.Result().Text || !strings.Contains(toast.Text, "prompt copied") {
		t.Fatalf("copied %d bytes, toast %q", len(rec.text), toast.Text)
	}
}

func TestReviewHelp(t *testing.T) {
	r := OpenReview(reviewDeps("claude"), reviewFixture())
	press(r, "?")
	if out := uitest.Strip(r.View(118, 40)); !strings.Contains(out, "a hands this text to claude in a new empty folder") {
		t.Fatalf("help missing:\n%s", out)
	}
}

// The preview is built once per option change, not once per frame (#221).
func TestReviewBuildsOncePerChange(t *testing.T) {
	r := OpenReview(reviewDeps("claude"), reviewFixture())
	r.View(100, 30)
	first := r.result
	r.View(100, 30)
	if r.result != first {
		t.Fatal("View rebuilt the prompt")
	}
	press(r, " ")
	r.View(100, 30)
	if r.result == first {
		t.Fatal("toggle did not rebuild")
	}
}

func TestReviewTiny(t *testing.T) {
	r := OpenReview(reviewDeps("claude"), reviewFixture())
	for _, w := range []int{0, 3, 20, 60} {
		out := r.View(w, 12)
		if w > 0 {
			uitest.AssertFits(t, out, w, 12)
		}
	}
	press(r, "f")
	uitest.AssertFits(t, r.View(60, 8), 60, 8)
}

// The send runs through aihandoff: the prompt is one argv element and the
// tool starts in a new empty temporary directory.
func TestReviewAskRunsThroughAIHandoff(t *testing.T) {
	t.Setenv("GO_WANT_REVIEW_HELPER", "1")
	d := reviewDeps("")
	d.AI = &aihandoff.Command{Path: os.Args[0], Tool: "tool", Args: []string{"-test.run=^TestReviewHelperProcess$", "--", "{prompt}"}}
	var gotText, gotDir string
	var session tea.ExecCommand
	prev := newSession
	newSession = func(c *aihandoff.Command, text, dir string) tea.ExecCommand {
		gotText, gotDir = text, dir
		session = prev(c, text, dir)
		return session
	}
	t.Cleanup(func() { newSession = prev })

	r := OpenReview(d, reviewFixture())
	closed, cmd := r.StepKey(uitest.Key("a"))
	if !closed || cmd == nil || session == nil {
		t.Fatalf("a did not start a session: closed=%v", closed)
	}
	if gotDir != "" || gotText != r.Result().Text {
		t.Fatalf("session got dir %q (want the aihandoff temp folder) and %d bytes", gotDir, len(gotText))
	}
	var out strings.Builder
	session.SetStdin(strings.NewReader("\n"))
	session.SetStdout(&out)
	if err := session.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	s := out.String()
	start := strings.Index(s, "{")
	end := strings.Index(s, "}\n")
	var res struct {
		Args    []string
		Dir     string
		Entries []string
	}
	if start < 0 || end < 0 {
		t.Fatalf("helper output: %q", s)
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Args) != 1 || res.Args[0] != strings.ReplaceAll(gotText, "\x00", "") {
		t.Fatalf("prompt not one argv element: %d args", len(res.Args))
	}
	if !strings.HasPrefix(filepath.Base(res.Dir), "glabby-ai-") || len(res.Entries) != 0 {
		t.Fatalf("workdir %q entries %v", res.Dir, res.Entries)
	}
}

func TestReviewHelperProcess(_ *testing.T) {
	if os.Getenv("GO_WANT_REVIEW_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	wd, _ := os.Getwd()
	entries, _ := os.ReadDir(".")
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	_ = json.NewEncoder(os.Stdout).Encode(struct {
		Args    []string
		Dir     string
		Entries []string
	}{args, wd, names})
	os.Exit(0)
}

func hostileReviewInput(n int) prompt.ReviewInput {
	in := reviewFixture()
	in.Files = nil
	chunk := strings.Repeat("A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8S9t\n", 3) + "-----BEGIN KEY-----\n"
	for i := range n {
		in.Files = append(in.Files, model.FileDiff{
			NewPath: fmt.Sprintf("pkg/f%d.go", i), Status: 'M', Additions: 1,
			Diff: "@@ -1 +1 @@\n" + strings.Repeat("+"+chunk, 14<<10/len(chunk)+1),
		})
	}
	return in
}

// A toggle renders from the prepared files; it must not clean or redact again
// (#248). Changing the diff under the modal proves the cache is what is read.
func TestReviewToggleDoesNotRedactAgain(t *testing.T) {
	r := OpenReview(reviewDeps(""), reviewFixture())
	before := r.Result().Text
	r.input.Files[0].Diff = "@@ -1 +1 @@\n+CHANGED_AFTER_PREPARE\n"
	press(r, "tab", "tab", " ", " ") // diff off and on again
	if got := r.Result().Text; got != before || strings.Contains(got, "CHANGED_AFTER_PREPARE") {
		t.Fatalf("toggle rebuilt the files:\n%s", got)
	}
}

// The whole toggle sequence must cost a fraction of the preparation; no
// absolute bound, so a loaded machine does not flake it (#252).
func TestReviewToggleFastOnHostileInput(t *testing.T) {
	in := hostileReviewInput(60)
	var prepared, toggles time.Duration
	for range 3 {
		r := OpenReview(reviewDeps(""), in)
		start := time.Now()
		r.Result() // prepares once
		p := time.Since(start)
		start = time.Now()
		press(r, "f", " ", "enter", "tab", "tab", " ", " ")
		r.Result()
		d := time.Since(start)
		if prepared == 0 || p < prepared {
			prepared = p
		}
		if toggles == 0 || d < toggles {
			toggles = d
		}
	}
	if toggles >= prepared/5 {
		t.Fatalf("toggles took %v, preparing %v; want under a fifth (no re-redaction)", toggles, prepared)
	}
}

func TestReviewStartPreparesOffTheUIGoroutine(t *testing.T) {
	r := OpenReview(reviewDeps("claude"), reviewFixture())
	cmd := r.Start()
	if out := uitest.Strip(r.View(100, 30)); !strings.Contains(out, "preparing") {
		t.Fatalf("no loading state:\n%s", out)
	}
	if closed, _ := r.StepKey(uitest.Key("y")); closed {
		t.Fatal("y acted while loading")
	}
	msg := cmd().(ReviewPreparedMsg)
	r.Apply(msg)
	if out := uitest.Strip(r.View(100, 36)); !strings.Contains(out, "cart/seller.go") {
		t.Fatalf("not rendered after apply:\n%s", out)
	}
}
