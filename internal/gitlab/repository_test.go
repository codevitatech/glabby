package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
)

func TestProjectCIConfigPath(t *testing.T) {
	var gotPath string
	var body string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})

	body = `{"id":4242,"ci_config_path":"ci/main.yml"}`
	got, err := c.ProjectCIConfigPath(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	if got != "ci/main.yml" {
		t.Fatalf("ProjectCIConfigPath = %q, want %q", got, "ci/main.yml")
	}
	if !strings.HasSuffix(gotPath, "/projects/acme%2Fshop%2Fshop-api") {
		t.Fatalf("escaped path = %q", gotPath)
	}

	// Each case below reads another project: a project's answer is cached.
	body = `{"id":4242,"ci_config_path":null}`
	got, err = c.ProjectCIConfigPath(context.Background(), "acme/null")
	if err != nil || got != "" {
		t.Fatalf("null ci_config_path = (%q, %v), want (\"\", nil)", got, err)
	}

	// The value is returned as sent: the caller decides what is readable and
	// cleans it for display (an altered path could read another file).
	body = `{"id":4242,"ci_config_path":"ci/\u001b[31mmain.yml\u202e"}`
	got, err = c.ProjectCIConfigPath(context.Background(), "acme/raw")
	if err != nil || got != "ci/\x1b[31mmain.yml\u202e" {
		t.Fatalf("raw ci_config_path = (%q, %v), want it unchanged", got, err)
	}
}

func TestProjectCIConfigPathCachedPerProject(t *testing.T) {
	calls := map[string]int{}
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.EscapedPath()]++
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"ci_config_path":"ci/main.yml"}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := New(srv.URL, "glpat-secret", WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	c := cl.(boundClient).c
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	ctx := context.Background()
	read := func(project string) string {
		t.Helper()
		got, err := c.ProjectCIConfigPath(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	for range 2 {
		if got := read("acme/a"); got != "ci/main.yml" {
			t.Fatalf("ProjectCIConfigPath = %q", got)
		}
	}
	read("acme/b")
	if calls["/api/v4/projects/acme%2Fa"] != 1 || calls["/api/v4/projects/acme%2Fb"] != 1 {
		t.Fatalf("calls = %v, want one per project", calls)
	}

	now = now.Add(ciConfigPathTTL + time.Second)
	read("acme/a")
	if calls["/api/v4/projects/acme%2Fa"] != 2 {
		t.Fatalf("calls = %v, want a new read after the TTL", calls)
	}

	// A failure is not cached: the next open reads again.
	fail = true
	if _, err := c.ProjectCIConfigPath(ctx, "acme/c"); err == nil {
		t.Fatal("want an error")
	}
	fail = false
	read("acme/c")
	if calls["/api/v4/projects/acme%2Fc"] != 2 {
		t.Fatalf("calls = %v, want the failed read retried", calls)
	}
}

func TestProjectCIConfigPathStatusError(t *testing.T) {
	c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"500 Internal Server Error"}`))
	})
	_, err := c.ProjectCIConfigPath(context.Background(), testProject)
	if err == nil || StatusCode(err) != http.StatusInternalServerError || strings.Contains(err.Error(), "glpat-secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestRepositoryFileReadsRawAtRef(t *testing.T) {
	const sha = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	var gotPath, gotRef string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotRef = r.URL.Query().Get("ref")
		_, _ = w.Write([]byte("unit:\n  script: go test ./...\n"))
	})
	raw, err := c.RepositoryFile(context.Background(), testProject, "ci/.gitlab-ci.yml", sha, maxRepositoryFileBytes)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "unit:\n  script: go test ./...\n" {
		t.Fatalf("raw = %q", raw)
	}
	if !strings.HasSuffix(gotPath, "/projects/acme%2Fshop%2Fshop-api/repository/files/ci%2F%2Egitlab-ci%2Eyml/raw") {
		t.Fatalf("escaped path = %q", gotPath)
	}
	if gotRef != sha {
		t.Fatalf("ref = %q, want %q", gotRef, sha)
	}
}

func TestRepositoryFileCapsAt256KiB(t *testing.T) {
	oversize := bytes.Repeat([]byte("a"), int(maxRepositoryFileBytes)+1)
	c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(oversize)
	})
	for _, limit := range []int64{0, maxRepositoryFileBytes, 1 << 20} {
		_, err := c.RepositoryFile(context.Background(), testProject, ".gitlab-ci.yml", "deadbeef", limit)
		if !errors.Is(err, ratelimit.ErrBodyTooLarge) {
			t.Fatalf("limit %d: err = %v, want ErrBodyTooLarge", limit, err)
		}
	}
	_, err := c.RepositoryFile(context.Background(), testProject, ".gitlab-ci.yml", "deadbeef", 16)
	if !errors.Is(err, ratelimit.ErrBodyTooLarge) {
		t.Fatalf("small limit: err = %v, want ErrBodyTooLarge", err)
	}
}

func TestRepositoryFileStatusError(t *testing.T) {
	c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, err := c.RepositoryFile(context.Background(), testProject, ".gitlab-ci.yml", "deadbeef", maxRepositoryFileBytes)
	if err == nil || StatusCode(err) != http.StatusInternalServerError || strings.Contains(err.Error(), "glpat-secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestCommitChangedFilesPathsAndLimit(t *testing.T) {
	const sha = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	var gotPaths []string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.URL.EscapedPath())
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page <= 1 {
			w.Header().Set("X-Next-Page", "2")
			items := make([]map[string]string, 0, 120)
			items = append(items, map[string]string{"new_path": "", "old_path": "deleted.go", "diff": "@@ -1 +0,0 @@"})
			for i := 1; i < 120; i++ {
				items = append(items, map[string]string{"new_path": fmt.Sprintf("pkg/f%03d.go", i), "old_path": fmt.Sprintf("pkg/f%03d.go", i)})
			}
			_ = json.NewEncoder(w).Encode(items)
			return
		}
		items := make([]map[string]string, 0, 120)
		for i := 120; i < 240; i++ {
			items = append(items, map[string]string{"new_path": fmt.Sprintf("pkg/f%03d.go", i)})
		}
		_ = json.NewEncoder(w).Encode(items)
	})
	files, err := c.CommitChangedFiles(context.Background(), testProject, sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 200 {
		t.Fatalf("len(files) = %d, want 200", len(files))
	}
	if files[0] != "deleted.go" || files[1] != "pkg/f001.go" || files[199] != "pkg/f199.go" {
		t.Fatalf("unexpected sample paths: %q, %q, %q", files[0], files[1], files[199])
	}
	if len(gotPaths) != 2 || !strings.HasSuffix(gotPaths[0], "/projects/acme%2Fshop%2Fshop-api/repository/commits/"+sha+"/diff") {
		t.Fatalf("requests = %v", gotPaths)
	}
}

func TestCommitChangedFilesStatusError(t *testing.T) {
	const sha = "a1f3c9e3d4b5a6978877665544332211aabbccdd"
	c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"500 Internal Server Error"}`))
	})
	_, err := c.CommitChangedFiles(context.Background(), testProject, sha)
	if err == nil || StatusCode(err) != http.StatusInternalServerError || strings.Contains(err.Error(), "glpat-secret") || strings.Contains(err.Error(), sha) {
		t.Fatalf("err = %v", err)
	}
}
