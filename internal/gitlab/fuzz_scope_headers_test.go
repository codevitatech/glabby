package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// FuzzTokenScopesFallback requires an eligible PAT endpoint response to reach
// the OAuth scope endpoint and return its decoded scopes.
func FuzzTokenScopesFallback(f *testing.F) {
	f.Add("api")
	f.Add("read_user")
	f.Add("")

	f.Fuzz(func(t *testing.T, scope string) {
		if len(scope) > 64<<10 {
			t.Skip()
		}
		scope = strings.ToValidUTF8(scope, "\uFFFD")
		scopeBody, err := json.Marshal(struct {
			Scope []string `json:"scope"`
		}{Scope: []string{scope}})
		if err != nil {
			t.Fatal("marshal scope fixture")
		}
		var paths []string
		hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			paths = append(paths, req.URL.Path)
			status, body := http.StatusOK, scopeBody
			if strings.HasSuffix(req.URL.Path, "/personal_access_tokens/self") {
				status, body = http.StatusBadRequest, []byte(`{"message":"OAuth token"}`)
			}
			return &http.Response{
				StatusCode:    status,
				Header:        http.Header{"Content-Type": {"application/json"}},
				Body:          io.NopCloser(bytes.NewReader(body)),
				ContentLength: int64(len(body)),
				Request:       req,
			}, nil
		})}
		c, err := New("https://gitlab.example.com", "fuzz-token", WithHTTPClient(hc))
		if err != nil {
			t.Fatal("create token scopes client")
		}
		got, err := c.TokenScopes(context.Background())
		if err != nil || len(paths) != 2 || !slices.Equal(got, []string{scope}) {
			t.Fatal("TokenScopes did not return the OAuth fallback scopes")
		}
		if paths[0] != "/api/v4/personal_access_tokens/self" || paths[1] != "/oauth/token/info" {
			t.Fatal("TokenScopes used an unexpected fallback request sequence")
		}
	})
}

// FuzzInstanceRunnerPagingHeaders checks page totals and cursors parsed from
// server-controlled response headers.
func FuzzInstanceRunnerPagingHeaders(f *testing.F) {
	f.Add("17", "2")
	f.Add("", "")
	f.Add("not-a-number", "next")

	f.Fuzz(func(t *testing.T, total, next string) {
		if len(total)+len(next) > 64<<10 {
			t.Skip()
		}
		checkRunnerPageHeaders(t, total, next)
	})
}

func checkRunnerPageHeaders(t *testing.T, total, next string) {
	t.Helper()
	header := make(http.Header)
	if total != "" {
		header.Set("X-Total", total)
	}
	header.Set("X-Next-Page", next)
	hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := []byte("[]")
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        header,
			Body:          io.NopCloser(bytes.NewReader(body)),
			ContentLength: int64(len(body)),
			Request:       req,
		}, nil
	})}
	c, err := New("https://gitlab.example.com", "fuzz-token", WithHTTPClient(hc))
	if err != nil {
		t.Fatal("create paging client")
	}
	got, err := c.ListInstanceRunners(context.Background(), testProject, 1)
	wantTotal, validTotal := runnerPageTotal(total)
	if !validTotal {
		if err == nil {
			t.Fatal("ListInstanceRunners accepted an invalid X-Total")
		}
		return
	}
	if err != nil || got.Total != wantTotal || got.Next != next || len(got.Items) != 0 {
		t.Fatal("ListInstanceRunners returned incorrect page headers")
	}
}

func runnerPageTotal(total string) (int, bool) {
	if total == "" {
		return 0, true
	}
	parsed, err := strconv.Atoi(total)
	return parsed, err == nil
}
