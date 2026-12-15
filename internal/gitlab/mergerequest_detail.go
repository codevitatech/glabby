package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	gl "gitlab.com/gitlab-org/api/client-go"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

const (
	mrDiffPageSize      = 100
	maxMRDiffFiles      = 300
	maxMRDiffPages      = 10
	maxFileDiffBytes    = 256 << 10
	maxMRDiffTotalBytes = 4 << 20
	maxMRDescription    = 64 << 10
	maxMRDiffStats      = 300
)

const mergeRequestDetailQuery = `query($p: ID!, $iid: String!) {
  project(fullPath: $p) {
    mergeRequest(iid: $iid) {
      state
      description
      webUrl
      sourceProject { fullPath }
      targetProject { fullPath }
      diffStatsSummary { additions deletions fileCount }
      diffStats { path additions deletions }
    }
  }
}`

type mergeRequestDetailData struct {
	Project *struct {
		MergeRequest *mergeRequestDetailNode `json:"mergeRequest"`
	} `json:"project"`
}

type mergeRequestDetailNode struct {
	State         string                      `json:"state"`
	Description   string                      `json:"description"`
	WebURL        string                      `json:"webUrl"`
	SourceProject *struct{ FullPath string }  `json:"sourceProject"`
	TargetProject *struct{ FullPath string }  `json:"targetProject"`
	DiffStatsSum  *mergeRequestDiffSummaryRaw `json:"diffStatsSummary"`
	DiffStats     []mergeRequestFileStatRaw   `json:"diffStats"`
}

type mergeRequestDiffSummaryRaw struct {
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
	FileCount int `json:"fileCount"`
}

type mergeRequestFileStatRaw struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

func (c *client) MergeRequestDetail(ctx context.Context, project string, iid int) (model.MergeRequestDetail, error) {
	var data mergeRequestDetailData
	vars := map[string]any{"p": project, "iid": strconv.Itoa(iid)}
	if err := c.graphql(ctx, mergeRequestDetailQuery, vars, &data); err != nil {
		return model.MergeRequestDetail{}, err
	}
	if data.Project == nil {
		return model.MergeRequestDetail{}, notFound("project %q not found or not accessible", project)
	}
	mr := data.Project.MergeRequest
	if mr == nil {
		return model.MergeRequestDetail{}, notFound("merge request !%d not found", iid)
	}
	return toMergeRequestDetail(*mr), nil
}

func toMergeRequestDetail(mr mergeRequestDetailNode) model.MergeRequestDetail {
	d := model.MergeRequestDetail{
		Description: cleanKeepLayout(capUTF8(mr.Description, maxMRDescription)),
		WebURL:      textsafe.Ident(mr.WebURL),
		State:       mrState(mr.State),
	}
	if mr.SourceProject != nil {
		d.SourceProject = textsafe.Ident(mr.SourceProject.FullPath)
	}
	if mr.TargetProject != nil {
		d.TargetProject = textsafe.Ident(mr.TargetProject.FullPath)
	}
	d.Fork = d.SourceProject != d.TargetProject
	if len(mr.DiffStats) > 0 {
		stats := mr.DiffStats[:min(len(mr.DiffStats), maxMRDiffStats)]
		d.Files = make([]model.FileStat, 0, len(stats))
		for _, st := range stats {
			d.Files = append(d.Files, model.FileStat{
				Path:      textsafe.Ident(st.Path),
				Additions: max(st.Additions, 0),
				Deletions: max(st.Deletions, 0),
			})
		}
	}
	if mr.DiffStatsSum != nil {
		d.Additions = max(mr.DiffStatsSum.Additions, 0)
		d.Deletions = max(mr.DiffStatsSum.Deletions, 0)
		d.FileCount = max(mr.DiffStatsSum.FileCount, 0)
	} else {
		d.FileCount = len(d.Files)
		for _, f := range d.Files {
			d.Additions += f.Additions
			d.Deletions += f.Deletions
		}
	}
	return d
}

// mrState maps GitLab's MergeRequestState to the overview's words; anything
// unknown is left empty, so no state is drawn.
func mrState(s string) string {
	switch s {
	case "opened":
		return "open"
	case "merged", "closed", "locked":
		return s
	}
	return ""
}

type restMRDiff struct {
	OldPath       string `json:"old_path"`
	NewPath       string `json:"new_path"`
	AMode         string `json:"a_mode"`
	BMode         string `json:"b_mode"`
	Diff          string `json:"diff"`
	NewFile       bool   `json:"new_file"`
	RenamedFile   bool   `json:"renamed_file"`
	DeletedFile   bool   `json:"deleted_file"`
	TooLarge      bool   `json:"too_large"`
	Collapsed     bool   `json:"collapsed"`
	GeneratedFile bool   `json:"generated_file"`
}

type restMRChanges struct {
	Changes  []*restMRDiff `json:"changes"`
	Overflow bool          `json:"overflow"`
}

func (c *client) MergeRequestDiffs(ctx context.Context, project string, iid int) (model.MergeRequestDiffs, error) {
	endpoint := fmt.Sprintf("projects/%s/merge_requests/%d/diffs", gl.PathEscape(project), iid)
	var acc diffAccumulator
	for page := 1; page <= maxMRDiffPages; page++ {
		raw, nextPage, err := c.mrDiffPage(ctx, endpoint, page)
		if err != nil {
			if page == 1 && isNotFoundStatus(err) {
				return c.mergeRequestChanges(ctx, project, iid)
			}
			return model.MergeRequestDiffs{}, mrDiffReadError(err)
		}
		acc.addAll(raw)
		if stopDiffPaging(&acc, len(raw), page, nextPage) {
			break
		}
	}
	return acc.out, nil
}

func stopDiffPaging(acc *diffAccumulator, pageItems, page, nextPage int) bool {
	if pageItems == 0 || nextPage <= page || len(acc.out.Files) >= maxMRDiffFiles {
		return true
	}
	if acc.totalBytes >= maxMRDiffTotalBytes {
		acc.out.Truncated = true
		return true
	}
	return false
}

func isNotFoundStatus(err error) bool {
	return StatusCode(err) == http.StatusNotFound || errors.Is(err, gl.ErrNotFound)
}

func (c *client) mrDiffPage(ctx context.Context, endpoint string, page int) ([]*restMRDiff, int, error) {
	opt := struct {
		PerPage int `url:"per_page"`
		Page    int `url:"page"`
	}{PerPage: mrDiffPageSize, Page: page}
	req, err := c.rest.NewRequest(http.MethodGet, endpoint, opt, []gl.RequestOptionFunc{gl.WithContext(ctx)})
	if err != nil {
		return nil, 0, err
	}
	var raw []*restMRDiff
	resp, err := c.rest.Do(req, &raw)
	if err != nil {
		return nil, 0, err
	}
	if raw == nil {
		return nil, 0, invalidResponse("merge request diffs")
	}
	next := 0
	if resp != nil {
		next = int(resp.NextPage)
	}
	return raw, next, nil
}

func (c *client) mergeRequestChanges(ctx context.Context, project string, iid int) (model.MergeRequestDiffs, error) {
	endpoint := fmt.Sprintf("projects/%s/merge_requests/%d/changes", gl.PathEscape(project), iid)
	req, err := c.rest.NewRequest(http.MethodGet, endpoint, nil, []gl.RequestOptionFunc{gl.WithContext(ctx)})
	if err != nil {
		return model.MergeRequestDiffs{}, mrDiffReadError(err)
	}
	var raw *restMRChanges
	if _, err := c.rest.Do(req, &raw); err != nil {
		return model.MergeRequestDiffs{}, mrDiffReadError(err)
	}
	if raw == nil {
		return model.MergeRequestDiffs{}, invalidResponse("merge request diffs")
	}
	var acc diffAccumulator
	acc.addAll(raw.Changes)
	if raw.Overflow {
		acc.out.Truncated = true
	}
	return acc.out, nil
}

func mrDiffReadError(err error) error {
	if isNotFoundStatus(err) && StatusCode(err) == 0 {
		detail := http.StatusText(http.StatusNotFound)
		return &writeError{
			text:    "merge request diffs: " + detail,
			httpErr: &HTTPError{StatusCode: http.StatusNotFound, Op: "merge request diffs", Message: detail},
			cause:   errors.Join(ErrNotFound, err),
		}
	}
	return otherReadError("merge request diffs", 0, err)
}

type diffAccumulator struct {
	out        model.MergeRequestDiffs
	totalBytes int
}

func (a *diffAccumulator) addAll(items []*restMRDiff) {
	for _, item := range items {
		if item == nil {
			continue
		}
		if len(a.out.Files) >= maxMRDiffFiles {
			a.out.More++
			continue
		}
		a.out.Files = append(a.out.Files, a.toFileDiff(item))
	}
}

func (a *diffAccumulator) toFileDiff(item *restMRDiff) model.FileDiff {
	rawDiff := item.Diff
	var fileTrunc bool
	if len(rawDiff) > maxFileDiffBytes {
		rawDiff = clipBytes(rawDiff, maxFileDiffBytes)
		fileTrunc = true
	}
	diff := cleanKeepLayout(rawDiff)
	add, del := countDiffLines(diff)
	binary := strings.HasPrefix(diff, "Binary files ") || emptyBinary(item, add, del)

	rem := maxMRDiffTotalBytes - a.totalBytes
	if len(diff) > rem {
		diff = clipBytes(diff, rem)
		fileTrunc = true
		a.out.Truncated = true
	}
	a.totalBytes += len(diff)

	return model.FileDiff{
		OldPath:   textsafe.Ident(item.OldPath),
		NewPath:   textsafe.Ident(item.NewPath),
		Status:    diffStatus(item),
		Diff:      diff,
		Binary:    binary,
		TooLarge:  item.TooLarge,
		Collapsed: item.Collapsed,
		Generated: item.GeneratedFile,
		Truncated: fileTrunc,
		Additions: add,
		Deletions: del,
	}
}

// emptyBinary reports an empty diff that can only be a binary file. A pure
// rename and a mode-only change are empty too, and are not binary.
func emptyBinary(item *restMRDiff, add, del int) bool {
	if item.Diff != "" || item.TooLarge || item.Collapsed || item.AMode == "" || item.BMode == "" || add != 0 || del != 0 {
		return false
	}
	if item.RenamedFile {
		return false
	}
	modeOnly := !item.NewFile && !item.DeletedFile && item.AMode != item.BMode
	return !modeOnly
}

func diffStatus(item *restMRDiff) byte {
	switch {
	case item.NewFile:
		return 'A'
	case item.DeletedFile:
		return 'D'
	case item.RenamedFile:
		return 'R'
	default:
		return 'M'
	}
}

func countDiffLines(diff string) (additions, deletions int) {
	hasHunk := strings.HasPrefix(diff, "@@") || strings.Contains(diff, "\n@@")
	inHunk := !hasHunk
	for len(diff) > 0 {
		line := diff
		if i := strings.IndexByte(diff, '\n'); i >= 0 {
			line, diff = diff[:i], diff[i+1:]
		} else {
			diff = ""
		}
		if strings.HasPrefix(line, "@@") {
			inHunk = true
			continue
		}
		if !inHunk || len(line) == 0 {
			continue
		}
		additions, deletions = countHunkLine(line, hasHunk, additions, deletions)
	}
	return additions, deletions
}

func countHunkLine(line string, hasHunk bool, add, del int) (int, int) {
	switch line[0] {
	case '+':
		if hasHunk || !strings.HasPrefix(line, "+++ ") {
			add++
		}
	case '-':
		if hasHunk || !strings.HasPrefix(line, "--- ") {
			del++
		}
	}
	return add, del
}

// cleanKeepLayout makes multi-line prose or diff text safe for the terminal
// while preserving LF newlines and tabs. Standalone CR and CRLF CRs are dropped.
func cleanKeepLayout(s string) string {
	if isCleanMultilineASCII(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		i := strings.IndexAny(s, "\n\r\t")
		if i < 0 {
			b.WriteString(textsafe.Text(s))
			break
		}
		if i > 0 {
			b.WriteString(textsafe.Text(s[:i]))
		}
		if s[i] != '\r' {
			b.WriteByte(s[i])
		}
		s = s[i+1:]
	}
	return b.String()
}

func isCleanMultilineASCII(s string) bool {
	for i := range len(s) {
		c := s[i]
		if (c < 0x20 && c != '\n' && c != '\t') || c >= 0x7f {
			return false
		}
	}
	return true
}
