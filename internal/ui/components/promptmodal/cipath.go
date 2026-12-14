package promptmodal

import (
	"context"
	"regexp"
	"strings"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

const (
	defaultCIConfigPath = ".gitlab-ci.yml"
	maxCIConfigDisplay  = 120
	maxCIConfigRawBytes = 4096
)

// ciExternalPattern is the form GitLab accepts for a file in another project:
// file.yml@group/project[:ref].
var ciExternalPattern = regexp.MustCompile(`^(.+(?:yml|yaml))@(.+)$`)

// ciConfigSpec says where the CI definition lives. At most one of the three
// ways is set: a file of this repository (repoPath, sent as the server gave it,
// and displayPath, cleaned and capped for the prompt), another project or URL
// (external, cleaned and capped; never read), or a value that is not a plain
// file path (unreadable). The zero value means the path is unknown.
type ciConfigSpec struct {
	repoPath    string
	displayPath string
	external    string
	unreadable  bool
}

// parseCIConfigPath reads the ci_config_path the server sent. It is untrusted:
// a file is requested only for a value that holds nothing Text or Clean would
// strip and whose segments are all names, so the request is for exactly the
// file that is shown.
func parseCIConfigPath(raw string) ciConfigSpec {
	truncated := len(raw) > maxCIConfigRawBytes
	if truncated {
		raw = strings.ToValidUTF8(raw[:maxCIConfigRawBytes], "")
	}
	if strings.TrimSpace(raw) == "" {
		return ciConfigSpec{repoPath: defaultCIConfigPath, displayPath: defaultCIConfigPath}
	}
	shown := strings.TrimSpace(prompt.Clean(textsafe.Text(raw)))
	if project, ok := externalCIProject(shown); ok {
		return ciConfigSpec{external: capCIDisplay(project)}
	}
	if truncated || shown != raw || !plainRepoPath(raw) {
		return ciConfigSpec{unreadable: true}
	}
	return ciConfigSpec{repoPath: raw, displayPath: capCIDisplay(raw)}
}

// externalCIProject reports a value that points outside this repository: an
// http(s) URL, or file.yml@group/project with an optional :ref.
func externalCIProject(s string) (string, bool) {
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return s, true
	}
	m := ciExternalPattern.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	project, _, _ := strings.Cut(m[2], ":")
	if project = strings.TrimSpace(project); project == "" {
		project = "another project"
	}
	return project, true
}

// plainRepoPath rejects paths with an empty, "." or ".." segment, which would
// name a directory or climb out of the one asked for.
func plainRepoPath(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func capCIDisplay(s string) string {
	runes := []rune(s)
	if len(runes) <= maxCIConfigDisplay {
		return s
	}
	return string(runes[:maxCIConfigDisplay]) + "…"
}

func loadCIDefinition(m *Model, client gitlab.Client, project, sha string) ciLoadedMsg {
	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	defer cancel()
	cfgPath, err := client.ProjectCIConfigPath(ctx, project)
	if err != nil {
		return ciLoadedMsg{modal: m, err: err}
	}
	spec := parseCIConfigPath(cfgPath)
	if spec.external != "" || spec.unreadable {
		return ciLoadedMsg{modal: m, spec: spec}
	}
	raw, err := client.RepositoryFile(ctx, project, spec.repoPath, sha, maxCIConfigBytes)
	return ciLoadedMsg{modal: m, spec: spec, raw: raw, err: err, extraCalls: 1}
}

// ciJobBlock is the job's block of the file read from path, or a note that the
// job is not in it.
func ciJobBlock(path, config, job string) string {
	if block := ExtractJobBlock(config, job); block != "" {
		return block
	}
	return "(not found in " + path + "; includes are not expanded)"
}
