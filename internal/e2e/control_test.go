//go:build linux

package e2e

import (
	"strings"
	"testing"
	"time"
)

// TestControlFriendlyWritesSucceed is the positive control of the redirect and
// failure tests: against a friendly server a retry reports success, so the
// absence of the success text elsewhere means something.
func TestControlFriendlyWritesSucceed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, route, want string
		keys              []string
	}{
		{"retry job", "job-retry", "retried job compile", []string{"?#1428", "\r", "?compile", "r", "y"}},
		{"retry pipeline", "pipe-retry", "retried pipeline", []string{"?#1428", "r", "y"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, newFake(t, true, nil))
			s := w.start()
			s.mustSeeUI(8 * time.Second)
			s.drive(c.keys)
			s.mustSee(c.want, 5*time.Second)
			if n := w.gl.count(c.route); n != 1 {
				t.Fatalf("%d writes", n)
			}
			cleanScreen(t, s, false)
			s.quit()
			w.mustNotLeak()
		})
	}
}

func TestWritesRetryAtMostTwice(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, route string
		keys        []string
	}{
		{"retry job", "job-retry", []string{"?#1428", "\r", "?compile", "r", "y"}},
		{"retry pipeline", "pipe-retry", []string{"?#1428", "r", "y"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			gl := newFake(t, true, answerOn(c.route, retryAfter("0")))
			w := newWorld(t, gl)
			s := w.start()
			s.mustSeeUI(8 * time.Second)
			s.drive(c.keys)
			waitCount(t, gl, c.route)
			gl.waitIdle(500*time.Millisecond, 4*time.Second)
			if n := gl.count(c.route); n != 3 {
				t.Fatalf("%d requests for %s; want one attempt and two retries", n, c.route)
			}
			if strings.Contains(s.text(), "retried ") {
				t.Fatal("a throttled write reported success")
			}
			cleanScreen(t, s, false)
			s.quit()
		})
	}
}
