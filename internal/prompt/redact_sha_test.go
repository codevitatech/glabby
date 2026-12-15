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

func TestRedactManySHALinesIsLinear(t *testing.T) {
	line := "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b\n"
	small := strings.Repeat(line, 2000)
	large := strings.Repeat(line, 8000)
	start := time.Now()
	Redact(small)
	t1 := time.Since(start)
	start = time.Now()
	Redact(large)
	t4 := time.Since(start)
	if t4 > 2*time.Second {
		t.Fatalf("8000 sha lines took %v", t4)
	}
	if t1 > 0 && t4 > 12*t1+50*time.Millisecond {
		t.Fatalf("4x input took %v vs %v: not linear", t4, t1)
	}
}
