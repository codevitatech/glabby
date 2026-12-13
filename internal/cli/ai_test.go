package cli

import (
	"os"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/experiments"
)

func TestResolveAIStartupWarnings(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command, warn := resolveAI(
		config.AIConfig{Command: []string{executable, "{prompt}"}},
		map[string]bool{experiments.AIHandoff: true},
	)
	if warn != "ai-handoff needs failure-prompt" || command == nil {
		t.Fatalf("command=%#v warning=%q", command, warn)
	}
	if strings.Contains(warn, "\x1b") {
		t.Fatalf("warning contains escape: %q", warn)
	}

	command, warn = resolveAI(config.AIConfig{Command: []string{"claude"}}, map[string]bool{
		experiments.AIHandoff:     true,
		experiments.FailurePrompt: true,
	})
	if command != nil || warn != `ai.command needs exactly one "{prompt}" element` {
		t.Fatalf("command=%#v warning=%q", command, warn)
	}

	command, warn = resolveAI(config.AIConfig{Command: []string{executable, "{prompt}"}}, nil)
	if command != nil || warn != "" {
		t.Fatalf("off command=%#v warning=%q", command, warn)
	}
}
