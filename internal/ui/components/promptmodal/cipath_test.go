package promptmodal

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestParseCIConfigPath(t *testing.T) {
	longExternal := ".gitlab-ci.yml@" + strings.Repeat("group/", 40) + "project:main"
	longRepo := strings.Repeat("dir/", 40) + "ci.yml"

	tests := []struct {
		name            string
		raw             string
		wantRepoPath    string
		wantDisplayPath string
		wantExternal    string
		wantUnreadable  bool
		wantCapped      bool
	}{
		{name: "empty defaults to .gitlab-ci.yml", raw: "", wantRepoPath: ".gitlab-ci.yml", wantDisplayPath: ".gitlab-ci.yml"},
		{name: "whitespace defaults to .gitlab-ci.yml", raw: "   \t\n  ", wantRepoPath: ".gitlab-ci.yml", wantDisplayPath: ".gitlab-ci.yml"},
		{name: "same-repo custom path", raw: "ci/main.yml", wantRepoPath: "ci/main.yml", wantDisplayPath: "ci/main.yml"},
		{name: "path with an @ but no yml before it stays in this repo", raw: "ci/team@home/main.yml", wantRepoPath: "ci/team@home/main.yml", wantDisplayPath: "ci/team@home/main.yml"},
		{name: "other project without ref", raw: "ci/base.yml@group/project", wantExternal: "group/project"},
		{name: "other project yaml extension", raw: "ci/base.yaml@group/project", wantExternal: "group/project"},
		{name: "other project with ref", raw: ".gitlab-ci.yml@group/sub/project:release/v1.2", wantExternal: "group/sub/project"},
		{name: "http URL", raw: "http://ci.example.test/pipeline.yml", wantExternal: "http://ci.example.test/pipeline.yml"},
		{name: "https URL any case", raw: "HTTPS://ci.example.test/org/pipeline.yml", wantExternal: "HTTPS://ci.example.test/org/pipeline.yml"},
		{name: "other scheme is no URL and has an empty segment", raw: "ftp://ci.example.test/p.yml", wantUnreadable: true},
		{name: "hostile external with escapes and bidi", raw: ".gitlab-ci.yml@group/\x1b[31mproj\x1b[0m\x1b]52;c;aGk=\x07\u202e\x00:main", wantExternal: "group/proj"},
		{name: "hostile same-repo is not read", raw: "ci/\x1b[2J\x1b]0;evil\x07main\u200b.yml", wantUnreadable: true},
		{name: "same-repo with a tab is not read", raw: "ci/a\tb.yml", wantUnreadable: true},
		{name: "dot segment", raw: "ci/./main.yml", wantUnreadable: true},
		{name: "dot dot segment", raw: "../main.yml", wantUnreadable: true},
		{name: "lone dot dot", raw: "..", wantUnreadable: true},
		{name: "lone dot", raw: ".", wantUnreadable: true},
		{name: "empty segment", raw: "ci//main.yml", wantUnreadable: true},
		{name: "leading slash", raw: "/ci.yml", wantUnreadable: true},
		{name: "trailing slash", raw: "ci/", wantUnreadable: true},
		{name: "very long external path is capped", raw: longExternal, wantCapped: true},
		{name: "very long same-repo path display is capped", raw: longRepo, wantRepoPath: longRepo, wantCapped: true},
		{name: "oversize same-repo value is cut, so not read", raw: strings.Repeat("a/", 3000) + "ci.yml", wantUnreadable: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseCIConfigPath(tc.raw)
			if got.unreadable != tc.wantUnreadable {
				t.Fatalf("parseCIConfigPath(%q).unreadable = %v, want %v", tc.raw, got.unreadable, tc.wantUnreadable)
			}
			if tc.wantCapped {
				checkCappedCISpec(t, got, tc.wantRepoPath)
				return
			}
			if got.repoPath != tc.wantRepoPath || got.displayPath != tc.wantDisplayPath || got.external != tc.wantExternal {
				t.Fatalf("parseCIConfigPath(%q) = %+v, want repo=%q display=%q external=%q",
					tc.raw, got, tc.wantRepoPath, tc.wantDisplayPath, tc.wantExternal)
			}
		})
	}
}

func checkCappedCISpec(t *testing.T, got ciConfigSpec, wantRepoPath string) {
	t.Helper()
	if got.repoPath != wantRepoPath {
		t.Fatalf("repoPath = %q, want %q", got.repoPath, wantRepoPath)
	}
	shown := got.external
	if wantRepoPath != "" {
		shown = got.displayPath
	}
	if !strings.HasSuffix(shown, "…") {
		t.Fatalf("shown = %q, want trailing ellipsis", shown)
	}
	if n := utf8.RuneCountInString(shown); n > maxCIConfigDisplay+1 {
		t.Fatalf("shown rune count = %d, want <= %d", n, maxCIConfigDisplay+1)
	}
	if strings.Contains(shown, ":main") {
		t.Fatalf("shown = %q, ref suffix was not stripped before capping", shown)
	}
}

func openAndLoadCI(t *testing.T, fc *gitlabtest.Fake) *Model {
	t.Helper()
	const fullSHA = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	input := prompt.Input{Project: "g/p", SHA: fullSHA, JobName: "unit", SectionLines: []string{"error"}}
	m, cmd := Open(ui.Deps{Client: fc}, input, 0)
	if cmd == nil || !m.Update(cmd()) {
		t.Fatal("did not load CI definition")
	}
	return m
}

func TestPromptModalReadsCustomCIConfigPath(t *testing.T) {
	var gotPath string
	fc := &gitlabtest.Fake{
		ProjectCIConfigPathFn: func(context.Context, string) (string, error) {
			return "ci/main.yml", nil
		},
		RepositoryFileFn: func(_ context.Context, _, path, _ string, _ int64) ([]byte, error) {
			gotPath = path
			return []byte("unit:\n  script: go test ./...\n"), nil
		},
	}
	m := openAndLoadCI(t, fc)
	if gotPath != "ci/main.yml" {
		t.Fatalf("RepositoryFile path = %q, want ci/main.yml", gotPath)
	}
	if !strings.Contains(m.Result().Text, "go test ./...") {
		t.Fatalf("job block missing:\n%s", m.Result().Text)
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath", "RepositoryFile"}) {
		t.Fatalf("calls = %v", got)
	}
	if !strings.Contains(uitest.Strip(m.View(118, 30)), "2 API calls") {
		t.Fatal("want 2 API calls")
	}
}

func TestPromptModalCIConfigPathInlineMessages(t *testing.T) {
	readErr := &gitlab.HTTPError{StatusCode: 404, Op: "repository file"}
	projErr := &gitlab.HTTPError{StatusCode: 500, Op: "project ci config path"}

	tests := []struct {
		name      string
		fc        *gitlabtest.Fake
		want      string
		wantCalls []string
	}{
		{
			name: "custom path read error",
			fc: &gitlabtest.Fake{
				ProjectCIConfigPathFn: func(context.Context, string) (string, error) { return "ci/main.yml", nil },
				RepositoryFileFn:      func(context.Context, string, string, string, int64) ([]byte, error) { return nil, readErr },
			},
			want:      "(could not read ci/main.yml: " + ui.ErrText(readErr) + ")",
			wantCalls: []string{"ProjectCIConfigPath", "RepositoryFile"},
		},
		{
			name: "custom path missing job",
			fc: &gitlabtest.Fake{
				ProjectCIConfigPathFn: func(context.Context, string) (string, error) { return "ci/main.yml", nil },
				RepositoryFileFn: func(context.Context, string, string, string, int64) ([]byte, error) {
					return []byte("other:\n  script: make\n"), nil
				},
			},
			want:      "(not found in ci/main.yml; includes are not expanded)",
			wantCalls: []string{"ProjectCIConfigPath", "RepositoryFile"},
		},
		{
			name: "project fetch error skips repository file and names no path",
			fc: &gitlabtest.Fake{
				ProjectCIConfigPathFn: func(context.Context, string) (string, error) { return "", projErr },
			},
			want:      "(could not read the CI configuration path: " + ui.ErrText(projErr) + ")",
			wantCalls: []string{"ProjectCIConfigPath"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := openAndLoadCI(t, tc.fc)
			if !strings.Contains(m.Result().Text, tc.want) {
				t.Fatalf("missing %q in:\n%s", tc.want, m.Result().Text)
			}
			if got := tc.fc.CallNames(); !reflect.DeepEqual(got, tc.wantCalls) {
				t.Fatalf("calls = %v, want %v", got, tc.wantCalls)
			}
		})
	}
}

func TestPromptModalCIConfigPathUnreadable(t *testing.T) {
	const want = "(CI configuration path is not a plain file path; not read)"
	for name, cfg := range map[string]string{
		"dot dot":       "../secret.yml",
		"dot":           ".",
		"empty segment": "ci//main.yml",
		"leading slash": "/ci.yml",
		"escape":        "ci/\x1b[2Jmain.yml",
	} {
		t.Run(name, func(t *testing.T) {
			fc := &gitlabtest.Fake{
				ProjectCIConfigPathFn: func(context.Context, string) (string, error) { return cfg, nil },
			}
			m := openAndLoadCI(t, fc)
			text := m.Result().Text
			if !strings.Contains(text, want) || strings.ContainsRune(text, 0x1b) {
				t.Fatalf("want %q and no escape in:\n%s", want, text)
			}
			if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath"}) {
				t.Fatalf("calls = %v, want only [ProjectCIConfigPath]", got)
			}
		})
	}
}

func TestPromptModalCIConfigPathExternalAndHostile(t *testing.T) {
	urlWithCreds := "https://alice:" + "urlcred@ci.example.test/pipeline.yml"
	hostileToken := "ci.yml@acme/\x1b[31mglpat" + "-secret123\x1b]52;c;aGk=\x07:v1"

	cases := []struct {
		name       string
		cfg        string
		want       string
		wantMasked int
	}{
		{name: "project", cfg: "ci/base.yml@acme/shared-ci", want: "(CI configuration lives in acme/shared-ci; not read)"},
		{name: "project with ref", cfg: "ci/base.yml@acme/shared-ci:main", want: "(CI configuration lives in acme/shared-ci; not read)"},
		{
			name: "URL with credentials", cfg: urlWithCreds,
			want:       "(CI configuration lives in https://[MASKED]ci.example.test/pipeline.yml; not read)",
			wantMasked: 1,
		},
		{
			name: "hostile project name", cfg: hostileToken,
			want:       "(CI configuration lives in acme/[MASKED]; not read)",
			wantMasked: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fc := &gitlabtest.Fake{
				ProjectCIConfigPathFn: func(context.Context, string) (string, error) { return tc.cfg, nil },
			}
			m := openAndLoadCI(t, fc)
			checkExternalCIModal(t, m, fc, tc.want, tc.wantMasked)
		})
	}
}

func checkExternalCIModal(t *testing.T, m *Model, fc *gitlabtest.Fake, want string, wantMasked int) {
	t.Helper()
	res := m.Result()
	if !strings.Contains(res.Text, want) {
		t.Fatalf("missing %q in:\n%s", want, res.Text)
	}
	if strings.ContainsAny(res.Text, "\x1b\x07") || strings.Contains(res.Text, "urlcred") || strings.Contains(res.Text, "glpat-") {
		t.Fatalf("leaked hostile or secret text:\n%s", res.Text)
	}
	if res.Masked != wantMasked {
		t.Fatalf("Masked = %d, want %d", res.Masked, wantMasked)
	}
	if got := fc.CallNames(); !reflect.DeepEqual(got, []string{"ProjectCIConfigPath"}) {
		t.Fatalf("calls = %v, want only [ProjectCIConfigPath]", got)
	}
	if !strings.Contains(uitest.Strip(m.View(118, 30)), "1 API calls") {
		t.Fatal("want 1 API calls")
	}
}
