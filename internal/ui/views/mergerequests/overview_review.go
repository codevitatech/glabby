package mergerequests

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	mrprompt "gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/components/promptmodal"
)

// reviewAvailable is true when both Labs features are on and both reads have
// answered; the review prompt is built from them and makes no request.
func (v *Overview) reviewAvailable() bool {
	return v.deps.Experiment(experiments.FailurePrompt) && v.deps.Experiment(experiments.AIHandoff) && v.haveDetail && v.haveDiffs
}

// openReview opens the review prompt; nothing happens when it is not available.
func (v *Overview) openReview() tea.Cmd {
	if v.reviewAvailable() {
		v.review = promptmodal.OpenReview(v.deps, v.reviewInput())
		return v.review.Start()
	}
	return nil
}

// reviewKey routes a key to the open review prompt.
func (v *Overview) reviewKey(m tea.KeyMsg) tea.Cmd {
	closed, cmd := v.review.StepKey(m)
	if closed {
		v.review = nil
	}
	return cmd
}

// reviewInput is the merge request as the overview holds it; Project is the
// context's, everything else is untrusted text.
func (v *Overview) reviewInput() mrprompt.ReviewInput {
	mr := v.mr
	in := mrprompt.ReviewInput{
		Project: v.deps.Project, IID: mr.IID, Title: mr.Title, Author: mr.Author, State: v.state,
		Source: mr.Source, Target: mr.Target, Labels: mr.Labels, Description: v.detail.Description,
		Files: v.diffs.Files, More: v.diffs.More,
	}
	if v.detail.Fork {
		in.Fork, in.SourceProject = true, v.detail.SourceProject
	}
	if mr.ApprovalsNeeded < 0 {
		in.Approvals = fmt.Sprint(mr.ApprovalsGiven)
	} else {
		in.Approvals = fmt.Sprintf("%d/%d", mr.ApprovalsGiven, mr.ApprovalsNeeded)
	}
	if p := mr.Pipeline; p != nil {
		in.Pipeline = fmt.Sprintf("%s #%d", pipelineLabel(p.Status), pipelineNum(p))
	}
	return in
}

// reviewHints is the overview's hint for the review prompt, if it is available.
func (v *Overview) reviewHints() []ui.Hint {
	if v.reviewAvailable() {
		return []ui.Hint{{Key: "P", Label: "prompt"}}
	}
	return nil
}

// applyReview hands the prepared files to the open review prompt; an answer
// for a closed one is dropped.
func (v *Overview) applyReview(m promptmodal.ReviewPreparedMsg) {
	if v.review != nil {
		v.review.Apply(m)
	}
}
