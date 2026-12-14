// Package promptmodal renders the redacted failure-prompt preview.
package promptmodal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"gopkg.in/yaml.v3"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/internal/frame"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

const (
	maxWidth         = 96
	maxCIConfigBytes = 256 << 10
	loadTimeout      = 30 * time.Second
)

// Action is the result of handling a key in the prompt preview.
type Action int

// Prompt preview actions.
const (
	NoAction Action = iota
	Copy
	Close
	// Ask hands the prompt to the configured AI tool; only returned when a tool is configured.
	Ask
)

// getwd is the directory glabby started in; a variable so tests can fix it.
var getwd = os.Getwd

type ciLoadedMsg struct {
	modal      *Model
	spec       ciConfigSpec
	raw        []byte
	err        error
	extraCalls int
}

type filesLoadedMsg struct {
	modal *Model
	files []string
	err   error
}

// Model is the state of a failure-prompt preview.
type Model struct {
	deps           ui.Deps
	input          prompt.Input
	options        prompt.Options
	calls          int
	section        int
	offset         int
	ciRequested    bool
	filesRequested bool
	help           bool

	// prep is input cleaned and redacted once; result is the last build and
	// resultOpt its options. View runs on every frame, so it must not redact
	// a large log again (#221).
	prep      *prompt.Prepared
	result    *prompt.Result
	resultOpt prompt.Options
}

// DefaultOptions returns the initial toggle options of a prompt preview.
func DefaultOptions() prompt.Options {
	return prompt.Options{Tail: true, ErrorLines: true, CIDefinition: true, MaxTokens: 4000}
}

// New creates a preview with the failed-section, error-line and CI-definition sections enabled.
func New(input prompt.Input, calls int) *Model {
	return &Model{
		input:   input,
		calls:   calls,
		options: DefaultOptions(),
	}
}

// Open creates a preview wired to deps and starts any enabled initial section reads.
func Open(deps ui.Deps, input prompt.Input, calls int) (*Model, tea.Cmd) {
	return OpenWithOptions(deps, input, DefaultOptions(), calls)
}

// OpenWithOptions creates a preview with explicit initial options and starts any enabled reads.
func OpenWithOptions(deps ui.Deps, input prompt.Input, opt prompt.Options, calls int) (*Model, tea.Cmd) {
	m := &Model{
		deps:    deps,
		input:   input,
		options: opt,
		calls:   calls,
	}
	return m, m.syncLoads()
}

// Hints returns the hints-bar entries while the prompt preview is open.
func Hints() []ui.Hint {
	return []ui.Hint{{Key: "y", Label: "copy"}, {Key: "tab", Label: "toggle section"}, {Key: "esc", Label: "close"}}
}

// Hints returns the hints-bar entries for this preview; the ask key appears only
// when an AI tool is configured.
func (m *Model) Hints() []ui.Hint {
	tool := m.tool()
	if tool == "" {
		return Hints()
	}
	return []ui.Hint{{Key: "y", Label: "copy"}, {Key: "a", Label: "ask " + tool}, {Key: "tab", Label: "toggle section"}, {Key: "esc", Label: "close"}}
}

func (m *Model) tool() string {
	if m == nil || m.deps.AI == nil {
		return ""
	}
	return m.deps.AI.Tool
}

// helpLine explains where the prompt goes when the user presses a.
func (m *Model) helpLine() string {
	dir := "a new empty folder"
	if m.deps.AI.InStartDir {
		if wd, err := getwd(); err == nil {
			dir = fsutil.Tilde(wd)
		}
	}
	tool := m.tool()
	return fmt.Sprintf("a hands this text to %s in %s; if %s uses a remote model, the text leaves this machine.", tool, dir, tool)
}

// ReturnMsg turns the result of a finished AI tool session into a toast message.
// A clean exit gives nil; a tool that ran and failed gives its status; anything
// else (the tool did not start) gives the error text.
func ReturnMsg(err error) tea.Msg {
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return ui.ToastMsg{Text: "ai tool exited: " + aihandoff.Status(err)}
	}
	return ui.ToastMsg{Text: ui.ErrText(err)}
}

func (m *Model) ask() (cmd tea.Cmd, started bool) {
	res, err := m.prepared().Fit(m.options, prompt.MaxArg())
	if err != nil {
		if errors.Is(err, prompt.ErrTooLarge) {
			return ui.Toast(prompt.ErrTooLarge.Error()), false
		}
		return ui.Toast(ui.ErrText(err)), false
	}
	dir := "" // the session makes its own empty temp folder unless InStartDir
	if m.deps.AI.InStartDir {
		if dir, err = getwd(); err != nil {
			return ui.Toast(ui.ErrText(err)), false
		}
	}
	return tea.Exec(m.deps.AI.Session(res.Text, dir), ReturnMsg), true
}

// Result returns the current redacted prompt and its statistics.
func (m *Model) Result() prompt.Result {
	if m.result == nil || m.resultOpt != m.options {
		res := m.prepared().Build(m.options)
		m.result, m.resultOpt = &res, m.options
	}
	return *m.result
}

func (m *Model) prepared() *prompt.Prepared {
	if m.prep == nil {
		m.prep = prompt.Prepare(m.input)
	}
	return m.prep
}

// Update applies a promptmodal async load result when msg belongs to it.
// Safe to call on a nil *Model so late responses after closing are dropped.
func (m *Model) Update(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case ciLoadedMsg:
		if m != nil && msg.modal == m {
			m.applyCI(msg)
		}
		return true
	case filesLoadedMsg:
		if m != nil && msg.modal == m {
			m.applyFiles(msg.files, msg.err)
		}
		return true
	}
	return false
}

func (m *Model) applyCI(msg ciLoadedMsg) {
	m.calls += msg.extraCalls
	m.setCI(msg.spec, msg.raw, msg.err)
	if m.prep != nil {
		m.prep.SetCIDefinition(m.input.CIDefinition)
	}
	m.result = nil
}

func (m *Model) setCI(spec ciConfigSpec, raw []byte, err error) {
	switch {
	case spec.external != "":
		m.input.CIDefinition = fmt.Sprintf("(CI configuration lives in %s; not read)", spec.external)
	case spec.unreadable:
		m.input.CIDefinition = "(CI configuration path is not a plain file path; not read)"
	case spec.displayPath == "": // the project's path could not be fetched
		m.input.CIDefinition = fmt.Sprintf("(could not read the CI configuration path: %s)", ui.ErrText(err))
	case err != nil:
		m.input.CIDefinition = fmt.Sprintf("(could not read %s: %s)", spec.displayPath, ui.ErrText(err))
	default:
		m.input.CIDefinition = ciJobBlock(spec.displayPath, string(raw), m.input.JobName)
	}
}

func (m *Model) applyFiles(files []string, err error) {
	if err != nil {
		m.input.ChangedFilesNote = fmt.Sprintf("(could not read changed files: %s)", ui.ErrText(err))
	} else {
		m.input.ChangedFilesNote = ""
		m.input.ChangedFiles = files
	}
	if m.prep != nil {
		m.prep.SetChangedFiles(m.input.ChangedFiles, m.input.ChangedFilesNote)
	}
	m.result = nil
}

// StepKey handles a key while the modal is open and reports whether it closed.
func (m *Model) StepKey(key tea.KeyMsg) (bool, tea.Cmd) {
	switch m.HandleKey(key) {
	case Close:
		return true, nil
	case Ask:
		// A refused send keeps the modal open; a started session closes it.
		cmd, started := m.ask()
		return started, cmd
	case Copy:
		result := m.Result()
		toast := fmt.Sprintf("✓ prompt copied · ≈%d tokens · %d secrets masked", result.Tokens, result.Masked)
		return true, ui.CopyCmd(m.deps.Clipboard, result.Text, toast)
	}
	return false, m.syncLoads()
}

func (m *Model) syncLoads() tea.Cmd {
	client, project, sha := m.deps.Client, m.input.Project, m.input.SHA
	if client == nil || project == "" || sha == "" {
		return nil
	}
	var cmds []tea.Cmd
	if m.options.CIDefinition && !m.ciRequested {
		m.ciRequested = true
		m.calls++
		cmds = append(cmds, func() tea.Msg {
			return loadCIDefinition(m, client, project, sha)
		})
	}
	if m.options.ChangedFiles && !m.filesRequested {
		m.filesRequested = true
		m.calls++
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
			defer cancel()
			files, err := client.CommitChangedFiles(ctx, project, sha)
			return filesLoadedMsg{modal: m, files: files, err: err}
		})
	}
	if len(cmds) == 0 {
		return nil
	}
	if len(cmds) == 1 {
		return cmds[0]
	}
	return tea.Batch(cmds...)
}

// HandleKey handles preview navigation, section toggles, copy and close.
func (m *Model) HandleKey(key tea.KeyMsg) Action {
	switch key.String() {
	case "esc":
		return Close
	case "y", "Y":
		return Copy
	case "a":
		if m.tool() != "" {
			return Ask
		}
	case "?":
		if m.tool() != "" {
			m.help = !m.help
		}
	case "tab":
		m.section = (m.section + 1) % 4
	case " ":
		m.toggle()
	case "j", "down":
		m.offset++
	case "k", "up":
		m.offset = max(m.offset-1, 0)
	}
	return NoAction
}

func (m *Model) toggle() {
	switch m.section {
	case 0:
		m.options.Tail = !m.options.Tail
	case 1:
		m.options.ErrorLines = !m.options.ErrorLines
	case 2:
		m.options.CIDefinition = !m.options.CIDefinition
	case 3:
		m.options.ChangedFiles = !m.options.ChangedFiles
	}
	m.offset = 0
}

// View renders the preview in a bounded, scrollable modal.
func (m *Model) View(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	boxW := min(width, maxWidth)
	if boxW < 4 {
		return ansi.Truncate("prompt for an AI assistant", boxW, "")
	}
	result := m.Result()
	rows := []string{
		theme.Key.Render("prompt for an AI assistant"),
		m.toggleRow(),
		"",
	}
	preview := strings.Split(strings.TrimSuffix(result.Text, "\n"), "\n")
	var help []string
	if m.help && m.tool() != "" {
		for _, line := range frame.Wrap(m.helpLine(), boxW-4) {
			help = append(help, theme.Dim.Render(line))
		}
	}
	available := max(height-9-len(help), 1)
	m.offset = min(m.offset, max(len(preview)-available, 0))
	end := min(m.offset+available, len(preview))
	for _, line := range preview[m.offset:end] {
		if strings.Contains(line, "[MASKED]") {
			rows = append(rows, theme.StatusStyle(model.StatusPending).Bold(true).Render(line))
		} else {
			rows = append(rows, line)
		}
	}
	rows = append(rows,
		"",
		theme.Dim.Render(fmt.Sprintf("≈ %d tokens · %d log lines · %d secrets masked · %d API calls", result.Tokens, result.LogLines, result.Masked, m.calls)),
	)
	rows = append(rows, help...)
	rows = append(rows, m.keyRow())
	return frame.Box(rows, boxW, 1)
}

func (m *Model) toggleRow() string {
	toggle := func(index int, enabled bool, label string) string {
		mark := " "
		if enabled {
			mark = "x"
		}
		text := "[" + mark + "] " + label
		if index == m.section {
			return theme.Selected.Render(text)
		}
		return text
	}
	return strings.Join([]string{
		toggle(0, m.options.Tail, "failed section tail"),
		toggle(1, m.options.ErrorLines, "error lines ±3"),
		toggle(2, m.options.CIDefinition, "CI job definition"),
		toggle(3, m.options.ChangedFiles, "changed files"),
	}, "  ")
}

func (m *Model) keyRow() string {
	hints := m.Hints()
	parts := make([]string, 0, len(hints))
	for _, hint := range hints {
		parts = append(parts, theme.Key.Render(hint.Key)+" "+hint.Label)
	}
	return strings.Join(parts, "  ")
}

var (
	jobIndexSuffix  = regexp.MustCompile(`\s+\d+/\d+$`)
	jobMatrixSuffix = regexp.MustCompile(`:\s*\[.*\]$`)
)

// baseJobName strips the parallel ("rspec 1/3") and matrix
// ("build: [linux, amd64]") suffix GitLab adds to a job's display name.
func baseJobName(name string) string {
	name = strings.TrimSpace(name)
	if loc := jobMatrixSuffix.FindStringIndex(name); loc != nil {
		return strings.TrimSpace(name[:loc[0]])
	}
	if loc := jobIndexSuffix.FindStringIndex(name); loc != nil {
		return strings.TrimSpace(name[:loc[0]])
	}
	return name
}

// ExtractJobBlock returns one top-level job definition from a CI YAML document.
// Includes and extends are deliberately not expanded.
func ExtractJobBlock(config, name string) string {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(config), &doc); err != nil || len(doc.Content) == 0 {
		return ""
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return ""
	}
	name = baseJobName(name)
	lines := strings.Split(config, "\n")
	start, end := 0, 0
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i]
		if key.Value == name {
			start = key.Line
			end = len(lines) + 1
		} else if start > 0 {
			end = key.Line
			break
		}
	}
	if start == 0 {
		return ""
	}
	// Comment lines right above the next key belong to it, not to this job.
	for end-2 > start-1 && strings.HasPrefix(strings.TrimSpace(lines[end-2]), "#") {
		end--
	}
	return strings.TrimSpace(strings.Join(lines[start-1:end-1], "\n"))
}
