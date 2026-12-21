package aihandoff

import (
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/config"
)

func qaLook(p string) (string, error) { return "/usr/bin/" + p, nil }

func TestQAPermissiveForms(t *testing.T) {
	refused := [][]string{
		{"codex", "--full-auto", "{prompt}"},
		{"codex", "--full-auto=true", "{prompt}"},
		{"codex", "--dangerously-bypass-approvals-and-sandbox", "{prompt}"},
		{"codex", "-a", "never", "{prompt}"},
		{"codex", "-a=never", "{prompt}"},
		{"codex", "-anever", "{prompt}"},
		{"codex", "--ask-for-approval", "never", "{prompt}"},
		{"codex", "--ask-for-approval=never", "{prompt}"},
		{"codex", "-s", "danger-full-access", "{prompt}"},
		{"codex", "--sandbox=danger-full-access", "{prompt}"},
		{"codex", "-sdanger-full-access", "{prompt}"},
		{"codex", "-c", "approval_policy=never", "{prompt}"},
		{"codex", "-c", `approval_policy="never"`, "{prompt}"},
		{"codex", "-c", `approval_policy = 'never'`, "{prompt}"},
		{"codex", "--config=approval_policy=never", "{prompt}"},
		{"codex", "--config", "sandbox_mode=danger-full-access", "{prompt}"},
		{"copilot", "--allow-all-tools", "{prompt}"},
		{"aider", "--yes-always", "{prompt}"},
		{"cursor-agent", "-f", "{prompt}"},
		{"cursor-agent", "--force", "{prompt}"},
		{"cursor-agent.exe", "-f", "{prompt}"},
		{"/opt/bin/cursor-agent", "-f", "{prompt}"},
	}
	for _, argv := range refused {
		if _, err := Parse(config.AIConfig{Command: argv}, qaLook); err == nil {
			t.Errorf("%q accepted, want refused", strings.Join(argv, " "))
		}
	}
	safe := [][]string{
		{"codex", "-a", "on-request", "{prompt}"},
		{"codex", "-s", "workspace-write", "{prompt}"},
		{"codex", "-c", "model=o3", "{prompt}"},
		{"codex", "-c", `approval_policy="on-request"`, "{prompt}"},
		{"codex", "--ask-for-approval=untrusted", "{prompt}"},
		{"aider", "--model", "sonnet", "{prompt}"},
		{"aider", "-f", "file.txt", "{prompt}"}, // -f is only force for cursor-agent
		{"claude", "--model", "opus", "{prompt}"},
		{"copilot", "--allow-tool", "shell(git status)", "{prompt}"},
	}
	for _, argv := range safe {
		if _, err := Parse(config.AIConfig{Command: argv}, qaLook); err != nil {
			t.Errorf("%q refused: %v", strings.Join(argv, " "), err)
		}
	}
}
