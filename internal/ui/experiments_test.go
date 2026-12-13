package ui

import (
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
)

func TestContextSwitchKeepsExperiments(t *testing.T) {
	s, _ := newTestShell(t, ratelimit.Stats{})
	s.deps.Experiments = map[string]bool{"some-lab": true}
	s.deps.AI = &aihandoff.Command{Tool: "claude"}
	s.onContextSwitched(contextSwitchedMsg{deps: Deps{Client: &gitlabtest.Fake{}, Context: config.Context{Name: "other"}}})
	if !s.deps.Experiment("some-lab") {
		t.Fatal("experiments lost on context switch")
	}
	if s.deps.AI == nil || s.deps.AI.Tool != "claude" {
		t.Fatal("AI command lost on context switch")
	}
}
