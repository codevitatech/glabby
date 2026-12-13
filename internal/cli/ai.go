package cli

import (
	"os/exec"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/experiments"
)

func resolveAI(cfg config.AIConfig, enabled map[string]bool) (*aihandoff.Command, string) {
	if !enabled[experiments.AIHandoff] {
		return nil, ""
	}

	warn := ""
	if !enabled[experiments.FailurePrompt] {
		warn = "ai-handoff needs failure-prompt"
	}
	command, err := aihandoff.Parse(cfg, exec.LookPath)
	if err != nil {
		return nil, joinToast(warn, err.Error())
	}
	return &command, warn
}
