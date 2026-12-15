package pipeline

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
)

var _ ui.PipelineWatcher = (*View)(nil)

// Watch implements ui.PipelineWatcher for the Labs game: it lends out the
// graph's own poller job. It is false until the first graph has loaded and
// once the pipeline and its available downstream pipelines are terminal.
func (v *View) Watch() (ui.PipelineWatch, bool) {
	if !v.loaded || allTerminal(v.graph) {
		return ui.PipelineWatch{}, false
	}
	key := v.key()
	return ui.PipelineWatch{
		Job: v.graphJob,
		IID: v.iid,
		Status: func(msg tea.Msg) (model.Status, time.Duration, bool) {
			m, ok := msg.(LoadedMsg)
			if !ok || m.Key != key {
				return "", 0, false
			}
			return m.Graph.Pipeline.Status, m.Graph.Pipeline.Duration, true
		},
		Start: v.last,
		// The game is on top and gets the graph message; the graph view
		// takes it from there so it stays current (and sends the finish
		// notice) while buried.
		Apply: func(msg tea.Msg) tea.Cmd {
			if m, ok := msg.(LoadedMsg); ok && m.Key == key {
				return v.applyGraph(m.Graph)
			}
			return nil
		},
	}, true
}
