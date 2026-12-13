package joblog

import (
	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/promptmodal"
)

func (v *View) promptAvailable() bool {
	return v.deps.Experiment(experiments.FailurePrompt) && v.haveState && v.state.Status == model.StatusFailed
}

func (v *View) openPrompt() tea.Cmd {
	if !v.promptAvailable() {
		return nil
	}
	input := prompt.Input{
		Project: v.project, Ref: v.state.Ref, SHA: v.state.SHA,
		JobName: v.state.Name, Stage: v.state.Stage, Runner: v.state.Runner,
		JobID: v.jobID, PipelineIID: v.state.PipelineIID, Duration: v.state.Duration,
	}
	lines := v.doc.Lines()
	if section := v.failedSection(); section >= 0 && section < len(v.idx.tops) {
		start := v.idx.tops[section]
		end := len(lines)
		if section+1 < len(v.idx.tops) {
			end = v.idx.tops[section+1]
		}
		if start < len(lines) {
			input.FailedSection = lines[start].Section
			input.SectionLines = make([]string, 0, end-start)
			for i := start; i < end && i < len(lines); i++ {
				if !lines[i].Header {
					input.SectionLines = append(input.SectionLines, lines[i].Text)
				}
			}
			input.TotalLines = len(input.SectionLines)
		}
	}
	var cmd tea.Cmd
	v.prompt, cmd = promptmodal.Open(v.deps, input, 0)
	return cmd
}

func (v *View) promptKey(m tea.KeyMsg) tea.Cmd {
	closed, cmd := v.prompt.StepKey(m)
	if closed {
		v.prompt = nil
	}
	return cmd
}
