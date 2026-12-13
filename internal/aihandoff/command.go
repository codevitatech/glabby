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

	if flag := permissiveFlag(argv[1:]); flag != "" {
		return Command{}, fmt.Errorf("ai.command: %s lets the tool act without asking; remove it", flag)
	}
	if cfg.Workdir != "" && cfg.Workdir != "start" {
		return Command{}, fmt.Errorf(`ai.workdir must be empty or "start"`)
	}

	tool := filepath.Base(argv[0])
	tool = strings.TrimSuffix(tool, ".exe")
	tool = textsafe.Ident(tool)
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

func permissiveFlag(args []string) string {
	for i, arg := range args {
		if flag := permissiveArgument(arg); flag != "" {
			return flag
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
		"--trust-all-tools", "--yolo", "-y":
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
