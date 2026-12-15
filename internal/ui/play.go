package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/poller"
)

// PipelineWatch is what the Labs game borrows from a running pipeline's graph
// view: the graph's own poller job (the game polls nothing itself), the
// pipeline IID, and a reader for the graph message that job produces.
type PipelineWatch struct {
	Job poller.Job
	IID int
	// Status extracts the pipeline status and duration from a poller message;
	// ok is false for messages that are not this pipeline's graph.
	Status func(tea.Msg) (model.Status, time.Duration, bool)
	// Start is the pipeline's status when the watch was taken; the game
	// shows its finish card only on a change from a non-terminal Start.
	Start model.Status
	// Apply hands a graph message the game received to the graph view
	// underneath, which is buried and would otherwise never see it. It
	// returns the graph view's own commands (the finish notice comes from
	// there, once). Optional.
	Apply func(tea.Msg) tea.Cmd
}

// PipelineWatcher is implemented by the pipeline graph view. Watch returns
// false when there is nothing running to watch (the pipeline and its
// downstream pipelines are all terminal).
type PipelineWatcher interface {
	Watch() (PipelineWatch, bool)
}

// commands are the palette's built-in commands; experiment commands appear
// only while their experiment is on.
func (s *Shell) commands() []Command {
	cmds := builtinCommands()
	if s.deps.Experiment(experiments.Play) {
		cmds = append(cmds, Command{
			Name: "play", Alias: "play", Description: "Friday 17:00 while the pipeline runs (Labs)",
			Run: (*Shell).runPlay,
		})
	}
	return cmds
}

// runPlay opens the game over the top view's running pipeline.
func (s *Shell) runPlay() tea.Cmd {
	if w, ok := s.top().(PipelineWatcher); ok && s.deps.NewPlay != nil {
		if pw, running := w.Watch(); running {
			if v := s.deps.NewPlay(s.deps, pw); v != nil {
				return func() tea.Msg { return PushMsg{View: v} }
			}
		}
	}
	return Toast("no running pipeline")
}
