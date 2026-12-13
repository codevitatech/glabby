package pipeline

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/trace"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/promptmodal"
)

type promptTraceMsg struct {
	job   model.Job
	lines []trace.Line
	err   error
}

func (v *View) promptAvailable() bool {
	c, ok := v.current()
	return v.deps.Experiment(experiments.FailurePrompt) && ok && c.kind == kindJob &&
		c.job.Status == model.StatusFailed && !c.job.Bridge && c.job.ID > 0
}

func (v *View) openPrompt() tea.Cmd {
	if v.promptLoading || !v.promptAvailable() {
		return nil
	}
	c, _ := v.current()
	if entry := v.tailCache[c.job.ID]; entry != nil {
		var cmd tea.Cmd
		v.prompt, cmd = promptmodal.Open(v.deps, promptInput(v.project, v.graph.Pipeline, c.job, entry.doc.Lines()), 0)
		return cmd
	}
	v.promptLoading = true
	project, client, job := v.project, v.deps.Client, c.job
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		data, _, err := client.JobTrace(ctx, project, job.ID, 0)
		if err != nil {
			return promptTraceMsg{job: job, err: err}
		}
		var doc trace.Doc
		doc.Append(data)
		doc.Close()
		return promptTraceMsg{job: job, lines: append([]trace.Line(nil), doc.Lines()...)}
	}
}

func (v *View) onPromptTrace(m promptTraceMsg) tea.Cmd {
	v.promptLoading = false
	c, ok := v.current()
	if !ok || c.kind != kindJob || c.job.ID != m.job.ID || !v.promptAvailable() {
		return nil
	}
	if m.err != nil {
		return ui.Toast(ui.ErrText(m.err))
	}
	var cmd tea.Cmd
	v.prompt, cmd = promptmodal.Open(v.deps, promptInput(v.project, v.graph.Pipeline, m.job, m.lines), 1)
	return cmd
}

func pipelineSHA(p model.Pipeline) string {
	if p.FullSHA != "" {
		return p.FullSHA
	}
	return p.SHA
}

func promptInput(project string, pipeline model.Pipeline, job model.Job, lines []trace.Line) prompt.Input {
	input := prompt.Input{
		Project: project, Ref: pipeline.Ref, SHA: pipelineSHA(pipeline), JobName: job.Name, Stage: job.Stage,
		Runner: job.Runner, FailureReason: job.FailureMessage, PipelineIID: pipeline.IID,
		JobID: job.ID, Duration: job.Duration, AllowFailure: job.AllowFailure,
	}
	input.FailedSection, input.SectionLines = failedSectionLines(lines)
	input.TotalLines = len(input.SectionLines)
	return input
}

func failedSectionLines(lines []trace.Line) (string, []string) {
	start, end := 0, len(lines)
	for i, line := range lines {
		if line.Header && line.Depth == 0 && line.Section == "step_script" {
			start = i
			end = nextTopSection(lines, i+1)
		}
	}
	if end == 0 {
		return "", nil
	}
	var section string
	if lines[start].Header {
		section = lines[start].Section
	}
	var content []string
	for _, line := range lines[start:end] {
		if line.Text != "" {
			content = append(content, line.Text)
		}
	}
	return section, content
}

func nextTopSection(lines []trace.Line, start int) int {
	for i := start; i < len(lines); i++ {
		if lines[i].Header && lines[i].Depth == 0 {
			return i
		}
	}
	return len(lines)
}

func (v *View) promptKey(m tea.KeyMsg) tea.Cmd {
	closed, cmd := v.prompt.StepKey(m)
	if closed {
		v.prompt = nil
	}
	return cmd
}
