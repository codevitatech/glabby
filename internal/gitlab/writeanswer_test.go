package gitlab

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A write whose answer nothing reads must not fail because the answer is big:
// PUT /runners/:id lists every project of the runner, the approve answer every
// suggested approver.
func hugeAnswer() string {
	return `{"projects":[` + strings.Repeat(`{},`, 1000) + `{}],"suggested_approvers":[` +
		strings.Repeat(`{},`, 1000) + `{}]}`
}

type unreadWrite struct {
	name string
	op   string
	call func(c Client) error
}

func unreadWrites() []unreadWrite {
	ctx := context.Background()
	return []unreadWrite{
		{"approve", "approve merge request", func(c Client) error { return c.ApproveMergeRequest(ctx, testProject, 1) }},
		{"merge", "merge merge request", func(c Client) error { return c.MergeMergeRequest(ctx, testProject, 1, MergeOptions{}) }},
		{"runner", "update runner", func(c Client) error { return c.SetRunnerPaused(ctx, 7, true) }},
		{"stop environment", "stop environment", func(c Client) error { return c.StopEnvironment(ctx, testProject, 3) }},
		{"schedule", "update schedule", func(c Client) error { return c.SetScheduleActive(ctx, testProject, 9, true) }},
	}
}

func TestUnreadWriteAnswersAreNotDecoded(t *testing.T) {
	for _, w := range unreadWrites() {
		t.Run(w.name, func(t *testing.T) {
			c := actionClient(t, func(rw http.ResponseWriter, _ *http.Request) {
				rw.Header().Set("Content-Type", "application/json")
				_, _ = rw.Write([]byte(hugeAnswer()))
			})
			if err := w.call(c); err != nil {
				t.Fatalf("write succeeded but reported %v", err)
			}
		})
	}
}

type errorCase struct {
	name     string
	status   int
	location string
	code     int // StatusCode(err)
	want     func(w unreadWrite) string
}

func TestUnreadWriteAnswersKeepErrorStatus(t *testing.T) {
	cases := []errorCase{
		{"403", http.StatusForbidden, "", 403, func(unreadWrite) string { return "forbidden: nope" }},
		{"500", http.StatusInternalServerError, "", 500, func(w unreadWrite) string { return w.op + ": nope" }},
		{"405", http.StatusMethodNotAllowed, "", 405, notAllowedText},
		{"406", http.StatusNotAcceptable, "", 406, notAllowedText},
		{"409", http.StatusConflict, "", 409, func(unreadWrite) string { return "conflict: nope" }},
		{"302 with Location", http.StatusFound, "/landed", 0, func(unreadWrite) string {
			return "the server redirects a request that must not be redirected; check the context host"
		}},
		{"302 without Location", http.StatusFound, "", 302, func(w unreadWrite) string { return w.op + ": nope" }},
	}
	for _, tc := range cases {
		for _, w := range unreadWrites() {
			t.Run(tc.name+"/"+w.name, func(t *testing.T) { checkErrorCase(t, tc, w) })
		}
	}
}

func checkErrorCase(t *testing.T, tc errorCase, w unreadWrite) {
	t.Helper()
	c := actionClient(t, func(rw http.ResponseWriter, _ *http.Request) {
		if tc.location != "" {
			rw.Header().Set("Location", tc.location)
		}
		rw.WriteHeader(tc.status)
		_, _ = rw.Write([]byte(`{"message":"nope"}`))
	})
	err := w.call(c)
	if err == nil {
		t.Fatalf("status %d must fail", tc.status)
	}
	if got := StatusCode(err); got != tc.code {
		t.Fatalf("StatusCode = %d, want %d (%v)", got, tc.code, err)
	}
	if tc.location != "" && !IsRedirectRefused(err) {
		t.Fatalf("a redirect must be refused: %v", err)
	}
	if got, want := err.Error(), tc.want(w); got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
}

func notAllowedText(w unreadWrite) string {
	if w.op == "merge merge request" {
		return "not mergeable: nope"
	}
	return "not allowed: nope"
}

func TestUnreadWriteAnswerEndlessBodyEnds(t *testing.T) {
	for _, w := range unreadWrites() {
		t.Run(w.name, func(t *testing.T) {
			c := actionClient(t, func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Type", "application/json")
				chunk := []byte(strings.Repeat(" ", 1<<16))
				for r.Context().Err() == nil {
					if _, err := rw.Write(chunk); err != nil {
						return
					}
				}
			})
			done := make(chan struct{})
			go func() { _ = w.call(c); close(done) }()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("an endless 2xx body hung the write")
			}
		})
	}
}
