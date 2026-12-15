package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
)

const mrTestProject = "acme/payments"

func TestMergeRequestDetailSameProject(t *testing.T) {
	raw, err := os.ReadFile("testdata/mergerequest_detail.json")
	if err != nil {
		t.Fatal(err)
	}
	var gotVars map[string]any
	c := serve(t, func() []byte { return raw }, func(_ *http.Request, b []byte) {
		var req map[string]any
		_ = json.Unmarshal(b, &req)
		gotVars, _ = req["variables"].(map[string]any)
	})
	got, err := c.MergeRequestDetail(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if gotVars["p"] != mrTestProject || gotVars["iid"] != "42" {
		t.Fatalf("vars = %v", gotVars)
	}
	want := model.MergeRequestDetail{
		Description:   "Retry transient 429 responses from the gateway.\n\n- Back off with jitter\n- Record attempts",
		State:         "open",
		WebURL:        "https://gitlab.example/acme/payments/-/merge_requests/42",
		SourceProject: "acme/payments",
		TargetProject: "acme/payments",
		Fork:          false,
		FileCount:     3,
		Additions:     24,
		Deletions:     5,
		Files: []model.FileStat{
			{Path: "internal/gateway/charge.go", Additions: 18, Deletions: 4},
			{Path: "internal/gateway/charge_test.go", Additions: 6, Deletions: 0},
			{Path: "internal/gateway/legacy.go", Additions: 0, Deletions: 1},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestMergeRequestDetailFork(t *testing.T) {
	raw, err := os.ReadFile("testdata/mergerequest_detail_fork.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := serve(t, func() []byte { return raw }, nil).MergeRequestDetail(context.Background(), mrTestProject, 43)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "merged" {
		t.Fatalf("State = %q, want merged", got.State)
	}
	if gotLocked := mrState("locked"); gotLocked != "locked" || mrState("weird") != "" {
		t.Fatalf("mrState mapping wrong")
	}
	if !got.Fork || got.SourceProject != "dana/payments" || got.TargetProject != "acme/payments" {
		t.Fatalf("fork detail = %+v", got)
	}
	if got.FileCount != 1 || got.Additions != 7 || got.Deletions != 2 || len(got.Files) != 1 {
		t.Fatalf("fork stats = %+v", got)
	}

	deletedFork := `{"data":{"project":{"mergeRequest":{"description":null,"webUrl":"https://gitlab.example/acme/payments/-/merge_requests/44","sourceProject":null,"targetProject":{"fullPath":"acme/payments"},"diffStatsSummary":{"additions":1,"deletions":0,"fileCount":1},"diffStats":[{"path":"README.md","additions":1,"deletions":0}]}}}}`
	gotDeleted, err := serve(t, func() []byte { return []byte(deletedFork) }, nil).MergeRequestDetail(context.Background(), mrTestProject, 44)
	if err != nil {
		t.Fatal(err)
	}
	if !gotDeleted.Fork || gotDeleted.SourceProject != "" || gotDeleted.TargetProject != "acme/payments" {
		t.Fatalf("deleted fork detail = %+v", gotDeleted)
	}
}

func TestMergeRequestDetailNotFoundAndSanitise(t *testing.T) {
	for _, body := range []string{`{"data":{"project":null}}`, `{"data":{"project":{"mergeRequest":null}}}`} {
		_, err := serve(t, func() []byte { return []byte(body) }, nil).MergeRequestDetail(context.Background(), mrTestProject, 99)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("body %s: err = %v, want ErrNotFound", body, err)
		}
	}

	hostile := `{"data":{"project":{"mergeRequest":{"description":"Line 1\u001b]52;c;aGk=\u0007\u202e\r\n\tIndented line 2\u001b[2J","webUrl":"https://gitlab.example/acme/payments/-/merge_requests/45","sourceProject":{"fullPath":"acme/pay\u200bments"},"targetProject":{"fullPath":"acme/payments"},"diffStatsSummary":null,"diffStats":[{"path":"cmd/\u202emain.go","additions":3,"deletions":1}]}}}}`
	got, err := serve(t, func() []byte { return []byte(hostile) }, nil).MergeRequestDetail(context.Background(), mrTestProject, 45)
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "Line 1\n\tIndented line 2" {
		t.Fatalf("description = %q", got.Description)
	}
	if !got.Fork || !strings.ContainsRune(got.SourceProject, '\ufffd') || !strings.ContainsRune(got.Files[0].Path, '\ufffd') {
		t.Fatalf("spoofed ident fields = %+v", got)
	}
	if got.FileCount != 1 || got.Additions != 3 || got.Deletions != 1 {
		t.Fatalf("fallback summary stats = %+v", got)
	}
}

func TestMergeRequestDiffsPaging(t *testing.T) {
	page1, err := os.ReadFile("testdata/mergerequest_diffs_page1.json")
	if err != nil {
		t.Fatal(err)
	}
	var pages []string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.EscapedPath(), "/projects/acme%2Fpayments/merge_requests/42/diffs") {
			t.Errorf("unexpected path %q", r.URL.EscapedPath())
		}
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page = %q, want 100", r.URL.Query().Get("per_page"))
		}
		p := r.URL.Query().Get("page")
		pages = append(pages, p)
		writePagingFixture(w, p, page1)
	})

	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pages, []string{"1", "2", "3"}) {
		t.Fatalf("pages requested = %v, want [1 2 3]", pages)
	}
	if got.More != 0 || got.Truncated || len(got.Files) != 5 {
		t.Fatalf("diffs = (len=%d, more=%d, trunc=%v)", len(got.Files), got.More, got.Truncated)
	}
	assertDiffSummary(t, got.Files[0], 'M', "internal/gateway/charge.go", "internal/gateway/charge.go", 2, 1)
	assertDiffSummary(t, got.Files[1], 'A', "internal/gateway/charge_test.go", "internal/gateway/charge_test.go", 3, 0)
	assertDiffSummary(t, got.Files[2], 'D', "internal/gateway/legacy.go", "internal/gateway/legacy.go", 0, 2)
	assertDiffSummary(t, got.Files[3], 'R', "internal/gateway/old.go", "internal/gateway/new.go", 1, 1)
	assertDiffSummary(t, got.Files[4], 'M', "README.md", "README.md", 2, 1)
}

func writePagingFixture(w http.ResponseWriter, page string, page1 []byte) {
	w.Header().Set("Content-Type", "application/json")
	switch page {
	case "1":
		w.Header().Set("X-Next-Page", "2")
		_, _ = w.Write(page1)
	case "2":
		w.Header().Set("X-Next-Page", "3")
		_, _ = w.Write([]byte(`[
			{"old_path":"internal/gateway/legacy.go","new_path":"internal/gateway/legacy.go","a_mode":"100644","b_mode":"0","diff":"@@ -1,2 +0,0 @@\n-package gateway\n-var old = 1\n","deleted_file":true},
			{"old_path":"internal/gateway/old.go","new_path":"internal/gateway/new.go","a_mode":"100644","b_mode":"100644","diff":"@@ -1 +1 @@\n-package old\n+package gateway\n","renamed_file":true}
		]`))
	case "3":
		_, _ = w.Write([]byte(`[
			{"old_path":"README.md","new_path":"README.md","a_mode":"100644","b_mode":"100644","diff":"--- a/README.md\n+++ b/README.md\n@@ -1,2 +1,3 @@\n---x\n+--- divider\n+++y\n"}
		]`))
	}
}

func assertDiffSummary(t *testing.T, f model.FileDiff, status byte, oldPath, newPath string, add, del int) {
	t.Helper()
	if f.Status != status || f.OldPath != oldPath || f.NewPath != newPath || f.Additions != add || f.Deletions != del {
		t.Fatalf("file = %+v, want status=%c old=%q new=%q +%d -%d", f, status, oldPath, newPath, add, del)
	}
}

func TestMergeRequestDiffsStopsAt300Files(t *testing.T) {
	var requests atomic.Int32
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := int(requests.Add(1))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page > 3 {
			t.Errorf("fetched page %d past 300-file cap", page)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Next-Page", strconv.Itoa(page+1))
		items := make([]map[string]any, 0, 110)
		for i := range 110 {
			p := fmt.Sprintf("pkg/p%d_f%03d.go", n, i)
			items = append(items, map[string]any{
				"old_path": p, "new_path": p, "a_mode": "100644", "b_mode": "100644", "diff": "@@ -1 +1 @@\n-old\n+new\n",
			})
		}
		_ = json.NewEncoder(w).Encode(items)
	})

	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 3 {
		t.Fatalf("requests = %d, want 3 (must not fetch page 4 to count More)", requests.Load())
	}
	if len(got.Files) != 300 || got.More != 30 || got.Truncated {
		t.Fatalf("len=%d, more=%d, trunc=%v; want 300, 30, false", len(got.Files), got.More, got.Truncated)
	}
}

func TestMergeRequestDiffsCutsFileAt256KiB(t *testing.T) {
	const cap256 = 256 << 10
	asciiDiff := "@@ -1 +1 @@\n+" + strings.Repeat("a", 300<<10)
	utf8Prefix := "@@ -1 +1 @@\n+" + strings.Repeat("b", cap256-13-1)
	utf8Diff := utf8Prefix + "…" + strings.Repeat("c", 40<<10)

	c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"old_path": "big.go", "new_path": "big.go", "a_mode": "100644", "b_mode": "100644", "diff": asciiDiff},
			{"old_path": "utf8.go", "new_path": "utf8.go", "a_mode": "100644", "b_mode": "100644", "diff": utf8Diff},
		})
	})

	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if got.Truncated || len(got.Files) != 2 {
		t.Fatalf("got.Truncated=%v len=%d, want false, 2", got.Truncated, len(got.Files))
	}
	if len(got.Files[0].Diff) != cap256 || !got.Files[0].Truncated {
		t.Fatalf("ascii file: len=%d trunc=%v, want %d true", len(got.Files[0].Diff), got.Files[0].Truncated, cap256)
	}
	if len(got.Files[1].Diff) >= cap256 || !utf8.ValidString(got.Files[1].Diff) || !got.Files[1].Truncated {
		t.Fatalf("utf8 file: len=%d valid=%v trunc=%v", len(got.Files[1].Diff), utf8.ValidString(got.Files[1].Diff), got.Files[1].Truncated)
	}
}

func TestMergeRequestDiffsCutsTotalAt4MiB(t *testing.T) {
	const (
		totalCap = 4 << 20
		eachSize = 250 << 10
	)
	chunk := "@@ -1 +1 @@\n+" + strings.Repeat("x", eachSize-13)
	var requests atomic.Int32
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Next-Page", strconv.Itoa(page+1))
		items := make([]map[string]any, 0, 10)
		for i := range 10 {
			p := fmt.Sprintf("pkg/p%d_f%02d.go", page, i)
			items = append(items, map[string]any{
				"old_path": p, "new_path": p, "a_mode": "100644", "b_mode": "100644", "diff": chunk,
			})
		}
		_ = json.NewEncoder(w).Encode(items)
	})

	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 || !got.Truncated || len(got.Files) != 20 {
		t.Fatalf("requests=%d Truncated=%v len=%d, want 2 true 20", requests.Load(), got.Truncated, len(got.Files))
	}
	if total := sumDiffBytes(got.Files); total != totalCap {
		t.Fatalf("total diff bytes = %d, want %d", total, totalCap)
	}
	if got.Files[15].Truncated || !got.Files[16].Truncated || len(got.Files[16].Diff) != 96<<10 {
		t.Fatalf("boundary files: f15.Trunc=%v f16.Trunc=%v len(f16)=%d", got.Files[15].Truncated, got.Files[16].Truncated, len(got.Files[16].Diff))
	}
	if !got.Files[17].Truncated || got.Files[17].Diff != "" {
		t.Fatalf("post-cap file f17: trunc=%v len=%d", got.Files[17].Truncated, len(got.Files[17].Diff))
	}
}

func sumDiffBytes(files []model.FileDiff) int {
	total := 0
	for _, f := range files {
		total += len(f.Diff)
	}
	return total
}

func TestMergeRequestDiffsExact4MiBBoundary(t *testing.T) {
	chunk := "@@ -1 +1 @@\n+" + strings.Repeat("z", (256<<10)-13)
	items := make([]map[string]any, 0, 16)
	for i := range 16 {
		p := fmt.Sprintf("pkg/f%02d.go", i)
		items = append(items, map[string]any{"old_path": p, "new_path": p, "diff": chunk})
	}
	for _, hasNext := range []bool{false, true} {
		var hits atomic.Int32
		c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if hasNext {
				w.Header().Set("X-Next-Page", "2")
			}
			_ = json.NewEncoder(w).Encode(items)
		})
		got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
		if err != nil {
			t.Fatal(err)
		}
		if hits.Load() != 1 || got.Truncated != hasNext || sumDiffBytes(got.Files) != 4<<20 {
			t.Fatalf("hasNext=%v: hits=%d trunc=%v bytes=%d", hasNext, hits.Load(), got.Truncated, sumDiffBytes(got.Files))
		}
	}
}

func TestMergeRequestDiffsFlagsAndBinary(t *testing.T) {
	items := []map[string]any{
		{"old_path": "huge.go", "new_path": "huge.go", "a_mode": "100644", "b_mode": "100644", "diff": "", "too_large": true},
		{"old_path": "lock.json", "new_path": "lock.json", "a_mode": "100644", "b_mode": "100644", "diff": "", "collapsed": true},
		{"old_path": "api.pb.go", "new_path": "api.pb.go", "a_mode": "100644", "b_mode": "100644", "diff": "@@ -1 +1 @@\n+gen\n", "generated_file": true},
		{"old_path": "logo.png", "new_path": "logo.png", "a_mode": "100644", "b_mode": "100644", "diff": "Binary files a/logo.png and b/logo.png differ\n"},
		{"old_path": "icon.ico", "new_path": "icon.ico", "a_mode": "0", "b_mode": "100644", "diff": "", "new_file": true},
		{"old_path": "font.woff2", "new_path": "font.woff2", "a_mode": "100644", "b_mode": "100644", "diff": ""},
		{"old_path": "nomode.txt", "new_path": "nomode.txt", "a_mode": "", "b_mode": "", "diff": ""},
		{"old_path": "old/name.go", "new_path": "new/name.go", "a_mode": "100644", "b_mode": "100644", "diff": "", "renamed_file": true},
		{"old_path": "run.sh", "new_path": "run.sh", "a_mode": "100644", "b_mode": "100755", "diff": ""},
	}
	c := traceClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	})

	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != len(items) {
		t.Fatalf("len = %d, want %d", len(got.Files), len(items))
	}
	wantFlags := []struct {
		binary, tooLarge, collapsed, generated bool
	}{
		{false, true, false, false},
		{false, false, true, false},
		{false, false, false, true},
		{true, false, false, false},
		{true, false, false, false},
		{true, false, false, false},
		{false, false, false, false},
		{false, false, false, false},
		{false, false, false, false},
	}
	for i, w := range wantFlags {
		f := got.Files[i]
		if f.Binary != w.binary || f.TooLarge != w.tooLarge || f.Collapsed != w.collapsed || f.Generated != w.generated {
			t.Fatalf("file[%d] (%s): got (bin=%v,large=%v,col=%v,gen=%v), want %+v",
				i, f.NewPath, f.Binary, f.TooLarge, f.Collapsed, f.Generated, w)
		}
	}
}

func TestMergeRequestDiffs404FallsBackToChanges(t *testing.T) {
	changesBody, err := os.ReadFile("testdata/mergerequest_changes.json")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.EscapedPath(), "/diffs") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
			return
		}
		_, _ = w.Write(changesBody)
	})
	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || !strings.HasSuffix(paths[0], "/merge_requests/42/diffs") || !strings.HasSuffix(paths[1], "/merge_requests/42/changes") {
		t.Fatalf("paths = %v", paths)
	}
	if !got.Truncated || len(got.Files) != 1 || got.Files[0].NewPath != "internal/gateway/charge.go" || got.Files[0].Additions != 2 {
		t.Fatalf("fallback diffs = %+v", got)
	}

	noOverflow := strings.Replace(string(changesBody), `"overflow": true`, `"overflow": false`, 1)
	c2 := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.EscapedPath(), "/diffs") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(noOverflow))
	})
	got2, err := c2.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil || got2.Truncated || len(got2.Files) != 1 {
		t.Fatalf("no-overflow fallback = (%+v, %v)", got2, err)
	}
}

func TestMergeRequestDiffsSecondPage404NoFallback(t *testing.T) {
	var paths []string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("X-Next-Page", "2")
			_, _ = w.Write([]byte(`[{"old_path":"a.go","new_path":"a.go","diff":"@@ -1 +1 @@\n+a\n"}]`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
	})
	_, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err == nil || StatusCode(err) != http.StatusNotFound || !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v (status %d), want 404 / ErrNotFound", err, StatusCode(err))
	}
	if len(paths) != 2 || strings.HasSuffix(paths[1], "/changes") {
		t.Fatalf("unexpected fallback paths = %v", paths)
	}
}

func TestMergeRequestDiffs403DoesNotFallback(t *testing.T) {
	var paths []string
	c := traceClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"403 Forbidden"}`))
	})
	_, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err == nil || StatusCode(err) != http.StatusForbidden || strings.Contains(err.Error(), "glpat-secret") {
		t.Fatalf("err = %v, want 403 without token leak", err)
	}
	if len(paths) != 1 {
		t.Fatalf("paths = %v, want exactly 1 request (no /changes fallback)", paths)
	}
}

func TestMergeRequestDiffsEndlessNextPageStopsAtCaps(t *testing.T) {
	var hits atomic.Int32
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Next-Page", strconv.Itoa(page+1))
		_, _ = fmt.Fprintf(w, `[{"old_path":"f%d.go","new_path":"f%d.go","diff":"@@ -1 +1 @@\n+x\n"}]`, n, n)
	})
	got, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != maxMRDiffPages || len(got.Files) != maxMRDiffPages {
		t.Fatalf("hits=%d files=%d, want %d", hits.Load(), len(got.Files), maxMRDiffPages)
	}

	for _, tc := range []struct {
		next, body string
	}{
		{"2", `[]`},
		{"1", `[{"old_path":"a.go","new_path":"a.go"}]`},
	} {
		var singleHits atomic.Int32
		sc := fastClient(t, func(w http.ResponseWriter, _ *http.Request) {
			singleHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Next-Page", tc.next)
			_, _ = w.Write([]byte(tc.body))
		})
		if _, err := sc.MergeRequestDiffs(context.Background(), mrTestProject, 42); err != nil {
			t.Fatal(err)
		}
		if singleHits.Load() != 1 {
			t.Fatalf("next=%s: hits=%d, want 1", tc.next, singleHits.Load())
		}
	}
}

func TestMergeRequestOversize50MiBFieldRefused(t *testing.T) {
	chunk := []byte(strings.Repeat("a", 64<<10))
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		prefix, suffix := `[{"old_path":"a.go","new_path":"a.go","diff":"`, `"}]`
		if r.URL.Path == "/api/graphql" {
			prefix, suffix = `{"data":{"project":{"mergeRequest":{"description":"`, `"}}}}`
		}
		_, _ = w.Write([]byte(prefix))
		streamChunks(w, r, chunk, 50<<20)
		_, _ = w.Write([]byte(suffix))
	})
	if _, err := c.MergeRequestDiffs(context.Background(), mrTestProject, 42); !errors.Is(err, ratelimit.ErrBodyTooLarge) {
		t.Fatalf("diffs 50 MiB err = %v, want ErrBodyTooLarge", err)
	}
	if _, err := c.MergeRequestDetail(context.Background(), mrTestProject, 42); !errors.Is(err, ratelimit.ErrBodyTooLarge) {
		t.Fatalf("detail 50 MiB err = %v, want ErrBodyTooLarge", err)
	}
}

func streamChunks(w http.ResponseWriter, r *http.Request, chunk []byte, total int) {
	for sent := 0; sent < total; sent += len(chunk) {
		if _, err := w.Write(chunk); err != nil || r.Context().Err() != nil {
			return
		}
	}
}

func TestToMergeRequestDetailCaps(t *testing.T) {
	raw := mergeRequestDetailNode{Description: strings.Repeat("é", 40<<10)}
	for range 400 {
		raw.DiffStats = append(raw.DiffStats, mergeRequestFileStatRaw{Path: "f"})
	}
	d := toMergeRequestDetail(raw)
	if len(d.Description) > 64<<10 || !utf8.ValidString(d.Description) || len(d.Description) < 64<<10-1 {
		t.Errorf("description = %d bytes, valid=%v", len(d.Description), utf8.ValidString(d.Description))
	}
	if len(d.Files) != 300 {
		t.Errorf("files = %d, want 300", len(d.Files))
	}
}
