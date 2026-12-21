// Package aihandoff validates and prepares configured AI handoff commands.
package aihandoff

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

// Command is a validated command to invoke for an AI handoff.
type Command struct {
	Path       string
	Args       []string
	Tool       string
	InStartDir bool
}

// Parse validates the AI command and resolves its executable path.
func Parse(cfg config.AIConfig, lookPath func(string) (string, error)) (Command, error) {
	argv := cfg.Command
	if len(argv) == 0 {
		return Command{}, fmt.Errorf("ai.command is empty")
	}

	prompts := 0
	for _, arg := range argv {
		if arg == "{prompt}" {
			prompts++
		}
	}
	if prompts != 1 {
		return Command{}, fmt.Errorf(`ai.command needs exactly one "{prompt}" element`)
	}

	if flag := permissiveFlag(toolName(argv[0]), argv[1:]); flag != "" {
		return Command{}, fmt.Errorf("ai.command: %s lets the tool act without asking; remove it", flag)
	}
	if cfg.Workdir != "" && cfg.Workdir != "start" {
		return Command{}, fmt.Errorf(`ai.workdir must be empty or "start"`)
	}

	tool := textsafe.Ident(toolName(argv[0]))
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	path, err := lookPath(argv[0])
	if err != nil {
		return Command{}, fmt.Errorf("ai.command: %s not found", tool)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return Command{}, fmt.Errorf("ai.command: resolve path: %w", err)
	}
	return Command{
		Path:       path,
		Args:       append([]string(nil), argv[1:]...),
		Tool:       tool,
		InStartDir: cfg.Workdir == "start",
	}, nil
}

// toolName is the executable's base name without ".exe".
func toolName(exe string) string {
	return strings.TrimSuffix(filepath.Base(exe), ".exe")
}

func permissiveFlag(tool string, args []string) string {
	for i, arg := range args {
		if flag := permissiveArgument(arg); flag != "" {
			return flag
		}
		// -f is too common to refuse for every tool; for cursor-agent it is --force.
		if tool == "cursor-agent" && arg == "-f" {
			return arg
		}
		if i+1 < len(args) && permissiveValue(arg, args[i+1]) {
			return arg
		}
	}
	return ""
}

func permissiveArgument(arg string) string {
	if isPermissiveFlag(arg) {
		return arg
	}
	if isPermissiveShortCluster(arg) {
		return "-y"
	}
	// A short option with its value attached: codex -anever, -sdanger-full-access.
	if len(arg) > 2 && arg[0] == '-' && arg[1] != '-' && permissiveValue(arg[:2], arg[2:]) {
		return arg[:2]
	}
	base, value, hasValue := strings.Cut(arg, "=")
	if !hasValue {
		return ""
	}
	if isPermissiveFlag(base) || permissiveValue(base, value) {
		return base
	}
	return ""
}

func isPermissiveShortCluster(arg string) bool {
	return len(arg) > 2 && arg[0] == '-' && arg[1] != '-' && strings.Contains(arg[1:], "y")
}

func isPermissiveFlag(flag string) bool {
	switch flag {
	case "--dangerously-skip-permissions", "--allow-dangerously-skip-permissions",
		"--trust-all-tools", "--yolo", "-y",
		// codex, Copilot CLI, aider, cursor-agent (#270).
		"--full-auto", "--dangerously-bypass-approvals-and-sandbox",
		"--allow-all-tools", "--yes-always", "--force":
		return true
	default:
		return false
	}
}

func permissiveValue(flag, value string) bool {
	switch flag {
	case "--permission-mode":
		return value == "bypassPermissions" || value == "acceptEdits"
	case "--approval-mode":
		return value == "yolo" || value == "auto_edit"
	case "--mode":
		return value == "auto" || value == "accept-edits"
	case "-a", "--ask-for-approval":
		return value == "never"
	case "-s", "--sandbox":
		return value == "danger-full-access"
	case "-c", "--config":
		// codex config overrides: key=value, the value possibly quoted.
		key, v, _ := strings.Cut(value, "=")
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(key) {
		case "approval_policy":
			return v == "never"
		case "sandbox_mode":
			return v == "danger-full-access"
		}
		return false
	default:
		return false
	}
}

// Argv returns the executable and arguments with the prompt placeholder replaced.
func (c Command) Argv(prompt string) []string {
	argv := make([]string, len(c.Args)+1)
	argv[0] = c.Path
	for i, arg := range c.Args {
		if arg == "{prompt}" {
			argv[i+1] = prompt
		} else {
			argv[i+1] = arg
		}
	}
	return argv
}
