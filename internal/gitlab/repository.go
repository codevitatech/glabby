package gitlab

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"

	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

const (
	maxRepositoryFileBytes int64 = 256 << 10
	commitDiffPageSize           = 100
	maxCommitChangedFiles        = 200
)

type restProjectCIConfig struct {
	CIConfigPath string `json:"ci_config_path"`
}

// ProjectCIConfigPath returns the value as the server sent it. It is untrusted
// text: a caller shows it cleaned, and reads a file only when the value is
// already clean and is a plain path.
func (c *client) ProjectCIConfigPath(ctx context.Context, project string) (string, error) {
	if v, ok := c.cachedCIConfigPath(project); ok {
		return v, nil
	}
	v, err := c.fetchCIConfigPath(ctx, project)
	if err == nil {
		c.storeCIConfigPath(project, v)
	}
	return v, err
}

// ciConfigPathTTL is how long a project's ci_config_path is reused. The
// failure prompt reads it on every open, and the setting rarely changes, so
// one read of the whole project per project and TTL is enough (#227).
const ciConfigPathTTL = 10 * time.Minute

// maxCIConfigPathEntries bounds the cache; past it the cache starts over.
const maxCIConfigPathEntries = 256

type ciPathEntry struct {
	value   string
	expires time.Time
}

func (c *client) cachedCIConfigPath(project string) (string, bool) {
	c.ciPathMu.Lock()
	defer c.ciPathMu.Unlock()
	e, ok := c.ciPath[project]
	if !ok || !c.clock().Before(e.expires) {
		return "", false
	}
	return e.value, true
}

func (c *client) storeCIConfigPath(project, value string) {
	c.ciPathMu.Lock()
	defer c.ciPathMu.Unlock()
	if c.ciPath == nil || len(c.ciPath) >= maxCIConfigPathEntries {
		c.ciPath = map[string]ciPathEntry{}
	}
	c.ciPath[project] = ciPathEntry{value: value, expires: c.clock().Add(ciConfigPathTTL)}
}

func (c *client) fetchCIConfigPath(ctx context.Context, project string) (string, error) {
	endpoint := fmt.Sprintf("projects/%s", gl.PathEscape(project))
	req, err := c.rest.NewRequest(http.MethodGet, endpoint, nil, []gl.RequestOptionFunc{gl.WithContext(ctx)})
	if err != nil {
		return "", otherReadError("project ci config path", 0, err)
	}
	var raw *restProjectCIConfig
	if _, err := c.rest.Do(req, &raw); err != nil {
		return "", otherReadError("project ci config path", 0, err)
	}
	if raw == nil {
		return "", invalidResponse("project ci config path")
	}
	return raw.CIConfigPath, nil
}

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
