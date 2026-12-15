package cli

import (
	"time"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/state"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/views/play"
)

// wirePlay prepares the play experiment. With it off nothing is read or set.
func wirePlay(deps *ui.Deps, exps map[string]bool) {
	if !exps[experiments.Play] {
		return
	}
	deps.NewPlay = func(d ui.Deps, w ui.PipelineWatch) ui.View { return play.New(d, w, time.Now) }
	if b, err := state.DefaultBest(); err == nil {
		deps.Best = b
	}
}
