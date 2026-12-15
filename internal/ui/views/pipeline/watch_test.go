package pipeline

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
	"gitlab.com/codevita-solutions/glabby/internal/ui/views/play"
)

func TestWatchRunningPipeline(t *testing.T) {
	g := fixtureGraph()
	g.Pipeline.Status = model.StatusRunning
	g.Pipeline.Duration = 95 * time.Second
	v := loadedView(g)
	w, ok := v.Watch()
	if !ok {
		t.Fatal("running pipeline not watchable")
	}
	if w.IID != 42 || w.Job.Key != v.graphJob.Key || w.Job.Interval != v.graphJob.Interval {
		t.Fatalf("watch = %+v", w)
	}
	if st, d, ok := w.Status(LoadedMsg{Key: v.key(), Graph: g}); !ok || st != model.StatusRunning || d != 95*time.Second {
		t.Fatalf("status = %v %v %v", st, d, ok)
	}
	if _, _, ok := w.Status(LoadedMsg{Key: "graph:other:1", Graph: g}); ok {
		t.Fatal("foreign graph accepted")
	}
	if _, _, ok := w.Status("nope"); ok {
		t.Fatal("foreign message accepted")
	}
}

func TestWatchFalseWhenNotLoadedOrTerminal(t *testing.T) {
	if _, ok := New(newDeps(), "g/p", 42).(*View).Watch(); ok {
		t.Fatal("unloaded view watchable")
	}
	g := fixtureGraph()
	g.Pipeline.Status = model.StatusSuccess
	g.Downstream = nil
	if _, ok := loadedView(g).Watch(); ok {
		t.Fatal("terminal pipeline watchable")
	}
	g.Downstream = []model.PipelineRef{{Status: model.StatusRunning}}
	if _, ok := loadedView(g).Watch(); !ok {
		t.Fatal("running downstream should keep it watchable")
	}
}

// playOver builds the game over a real, loaded pipeline view.
func playOver(g model.PipelineGraph) (*View, ui.View) {
	v := loadedView(g)
	w, _ := v.Watch()
	return v, play.New(v.deps, w, func() time.Time { return fixedNow })
}

func notices(cmd tea.Cmd) int {
	n := 0
	for _, m := range uitest.Msgs(cmd) {
		if _, ok := m.(ui.NotifyMsg); ok {
			n++
		}
	}
	return n
}

func TestGameKeepsTheBuriedGraphCurrent(t *testing.T) {
	g := fixtureGraph()
	g.Downstream = nil
	v, game := playOver(g)
	done := fixtureGraph()
	done.Downstream = nil
	done.Pipeline.Status = model.StatusSuccess
	_, cmd := game.Update(LoadedMsg{Key: v.key(), Graph: done})
	if n := notices(cmd); n != 1 {
		t.Fatalf("notices = %d, want 1", n)
	}
	if _, ok := v.Watch(); ok {
		t.Fatal("the graph is still pre-game after the game saw the end")
	}
	// Back on the graph: its next load of the same end is silent.
	if _, cmd := v.Update(LoadedMsg{Key: v.key(), Graph: done}); notices(cmd) != 0 {
		t.Fatal("second finish notice")
	}
}

func TestParentDoneWithRunningDownstreamShowsNoCard(t *testing.T) {
	g := fixtureGraph() // downstream #7 running
	g.Pipeline.Status = model.StatusSuccess
	v, game := playOver(g)
	_, cmd := game.Update(LoadedMsg{Key: v.key(), Graph: g})
	if notices(cmd) != 0 {
		t.Fatal("notice for an already finished parent")
	}
	game.Update(ui.ResizeMsg{Width: 118, Height: 25})
	if out := uitest.Strip(game.View(118, 25)); strings.Contains(out, "pipeline #42") {
		t.Fatalf("pipeline card right after starting:\n%s", out)
	}
}
