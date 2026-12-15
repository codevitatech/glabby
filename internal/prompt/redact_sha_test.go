package prompt

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// shaPositionPattern is the regular expression commitSHAContext replaced (#242).
var shaPositionPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:commit|sha)\s*[:=]?\s*$`)

// The prefix check must answer like the regular expression it replaces.
func TestCommitSHAContextMatchesPattern(t *testing.T) {
	prefixes := []string{
		"", "commit ", "commit", "commit: ", "commit=", "COMMIT ", "Sha:", "sha = ",
		"commit\n", "commit :\t", "see commit ", "x_commit ", "recommit ", "commits ",
		"commit: :", "sha==", "commit:  \n  ", "build sha ", "1commit ", "-sha ",
		"commit ", "token ", "commit::", " sha", "(sha) ", "sha:\r\n",
	}
	for _, p := range prefixes {
		want := shaPositionPattern.MatchString(p)
		if got := commitSHAContext(p); got != want {
			t.Errorf("commitSHAContext(%q) = %v, pattern says %v", p, got, want)
		}
	}
}

// The ratio of 4x the input is checked, never an absolute time: under -race and
// parallel test load the absolute time varies by an order of magnitude (#252).
// Linear code gives about 4, the old quadratic scan about 16.
func TestRedactManySHALinesIsLinear(t *testing.T) {
	line := "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b\n"
	t1 := fastestRedact(strings.Repeat(line, 2000))
	t4 := fastestRedact(strings.Repeat(line, 8000))
	if t1 > 0 && t4 > 10*t1+20*time.Millisecond {
		t.Fatalf("4x input took %v vs %v: not linear", t4, t1)
	}
}

// fastestRedact is the best of three runs, which filters out load spikes.
func fastestRedact(s string) time.Duration {
	best := time.Duration(1<<63 - 1)
	for range 3 {
		start := time.Now()
		Redact(s)
		best = min(best, time.Since(start))
	}
	return best
}
