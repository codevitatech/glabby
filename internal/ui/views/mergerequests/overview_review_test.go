package mergerequests

import (
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func labsOverview(f *gitlabtest.Fake, failure, handoff bool) *Overview {
	v := newOverview(f)
	v.deps.Experiments = map[string]bool{experiments.FailurePrompt: failure, experiments.AIHandoff: handoff}
	return v
}

func hasPromptHint(v *Overview) bool {
	for _, h := range v.Hints() {
		if h.Key == "P" {
			return true
		}
	}
	return false
}

func TestOverviewPromptKeyNeedsBothLabsAndBothReads(t *testing.T) {
	for _, c := range []struct{ failure, handoff bool }{{false, false}, {true, false}, {false, true}} {
		v := labsOverview(&gitlabtest.Fake{}, c.failure, c.handoff)
		ovLoad(v, ovDetail(), ovDiffs())
		if hasPromptHint(v) {
			t.Errorf("labs %+v: P is hinted", c)
		}
		v.Update(uitest.Key("P"))
		if v.review != nil {
			t.Errorf("labs %+v: P opened the review", c)
		}
	}

	v := labsOverview(&gitlabtest.Fake{}, true, true)
	v.Update(ui.ResizeMsg{Width: 100, Height: 24})
	if hasPromptHint(v) {
		t.Error("P hinted before the reads loaded")
	}
	v.Update(detailMsg{Project: "g/p", IID: v.mr.IID, Gen: v.gen, Detail: ovDetail()})
	v.Update(uitest.Key("P"))
	if v.review != nil || hasPromptHint(v) {
		t.Error("P works with only the detail loaded")
	}
	v.Update(diffsMsg{Project: "g/p", IID: v.mr.IID, Gen: v.gen, Diffs: ovDiffs()})
	if !hasPromptHint(v) {
		t.Fatal("no P hint with both Labs on and both reads loaded")
	}
}

func TestOverviewPromptOpensBuildsAndCloses(t *testing.T) {
	f := &gitlabtest.Fake{}
	v := labsOverview(f, true, true)
	d := ovDetail()
	d.Fork, d.SourceProject = true, "stranger/payments"
	ovLoad(v, d, ovDiffs())
	_, cmd := v.Update(uitest.Key("P"))
	if cmd == nil || v.review == nil || !v.CapturingInput() {
		t.Fatalf("P: cmd nil %v, review %v, capturing %v", cmd == nil, v.review != nil, v.CapturingInput())
	}
	v.Update(cmd()) // the prepared files arrive
	text := v.review.Result().Text
	for _, want := range []string{
		"# Review merge request !52 in g/p", "stranger/payments:46-cart-seller → main", "approvals 1/2", "Groups the cart items per seller.", "passed #132", "#### cart/seller.go",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt misses %q:\n%s", want, text)
		}
	}
	out := uitest.Strip(v.View(100, 40))
	if !strings.Contains(out, "review prompt for an AI assistant") {
		t.Fatalf("modal not drawn:\n%s", out)
	}
	if calls := len(f.CallNames()); calls != 0 {
		t.Fatalf("P made %d API calls", calls)
	}
	v.Update(uitest.Key("esc"))
	if v.review != nil || v.left {
		t.Fatalf("esc: review %v, left %v; want the modal closed and the overview kept", v.review != nil, v.left)
	}
}
