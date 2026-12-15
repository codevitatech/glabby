package promptmodal

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/internal/frame"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

// newSession builds the AI tool session; a variable so tests can watch it.
var newSession = func(c *aihandoff.Command, text, dir string) tea.ExecCommand {
	return c.Session(text, dir)
}

// startSession hands text to the configured AI tool through the aihandoff
// guards (one argv element, empty temporary folder unless ai.workdir is start).
// started is false when nothing ran and the modal must stay open.
func startSession(deps ui.Deps, text string) (cmd tea.Cmd, started bool) {
	dir := "" // the session makes its own empty temp folder unless InStartDir
	if deps.AI.InStartDir {
		var err error
		if dir, err = getwd(); err != nil {
			return ui.Toast(ui.ErrText(err)), false
		}
	}
	return tea.Exec(newSession(deps.AI, text, dir), ReturnMsg), true
}

// helpLine explains where the prompt goes when the user presses a.
func helpLine(deps ui.Deps) string {
	dir := "a new empty folder"
	if deps.AI.InStartDir {
		if wd, err := getwd(); err == nil {
			dir = fsutil.Tilde(wd)
		}
	}
	tool := deps.AI.Tool
	return fmt.Sprintf("a hands this text to %s in %s; if %s uses a remote model, the text leaves this machine.", tool, dir, tool)
}

// helpRows is the help line wrapped and dimmed for a box of width boxW.
func helpRows(deps ui.Deps, boxW int) []string {
	var rows []string
	for _, line := range frame.Wrap(helpLine(deps), boxW-4) {
		rows = append(rows, theme.Dim.Render(line))
	}
	return rows
}

func keyRow(hints []ui.Hint) string {
	parts := make([]string, 0, len(hints))
	for _, hint := range hints {
		parts = append(parts, theme.Key.Render(hint.Key)+" "+hint.Label)
	}
	return strings.Join(parts, "  ")
}
