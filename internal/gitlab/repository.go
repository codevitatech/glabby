package gitlab

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"

	gl "gitlab.com/gitlab-org/api/client-go"

	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

const (
	maxRepositoryFileBytes int64 = 256 << 10
	commitDiffPageSize           = 100
	maxCommitChangedFiles        = 200
)

func (c *client) RepositoryFile(ctx context.Context, project, path, ref string, limit int64) ([]byte, error) {
	if limit <= 0 || limit > maxRepositoryFileBytes {
		limit = maxRepositoryFileBytes
	}
	u := fmt.Sprintf("%s/api/v4/projects/%s/repository/files/%s/raw?%s",
		c.baseURL, gl.PathEscape(project), gl.PathEscape(path), url.Values{"ref": {ref}}.Encode())
	req, err := c.newRawRequest(withBodyMode(ratelimit.WithMaxBody(ctx, limit), modeRaw), http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("repository file: cannot build request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.requestFailure(ctx, "repository file", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, c.statusError(resp, "repository file")
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, readFailure(ctx.Err, "repository file", err)
	}
	return body, nil
}

type restCommitDiff struct {
	NewPath string `json:"new_path"`
	OldPath string `json:"old_path"`
}

func (c *client) CommitChangedFiles(ctx context.Context, project, sha string) ([]string, error) {
	endpoint := fmt.Sprintf("projects/%s/repository/commits/%s/diff", gl.PathEscape(project), gl.PathEscape(sha))
	var out []string
	seen := make(map[string]struct{})
	maxPages := maxCommitChangedFiles / commitDiffPageSize
	for page := 1; page <= maxPages && len(out) < maxCommitChangedFiles; page++ {
		raw, nextPage, err := c.commitDiffPage(ctx, endpoint, page)
		if err != nil {
			return nil, otherReadError("commit changed files", 0, err)
		}
		out = appendDiffPaths(out, seen, raw)
		if len(raw) == 0 || nextPage <= page {
			break
		}
	}
	return out, nil
}

func (c *client) commitDiffPage(ctx context.Context, endpoint string, page int) ([]restCommitDiff, int, error) {
	opt := struct {
		PerPage int `url:"per_page"`
		Page    int `url:"page"`
	}{PerPage: commitDiffPageSize, Page: page}
	req, err := c.rest.NewRequest(http.MethodGet, endpoint, opt, []gl.RequestOptionFunc{gl.WithContext(ctx)})
	if err != nil {
		return nil, 0, err
	}
	var raw []restCommitDiff
	resp, err := c.rest.Do(req, &raw)
	if err != nil {
		return nil, 0, err
	}
	next := 0
	if resp != nil {
		next = int(resp.NextPage)
	}
	return raw, next, nil
}

func appendDiffPaths(out []string, seen map[string]struct{}, raw []restCommitDiff) []string {
	for _, item := range raw {
		if len(out) >= maxCommitChangedFiles {
			break
		}
		p := item.NewPath
		if p == "" {
			p = item.OldPath
		}
		p = textsafe.Text(p)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}
