package prompt

import (
	"strings"
	"testing"
	"time"
)

func TestRedactMasksKeysAfterLeadingPlus(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"plain", "+KEY=v", "+KEY=[MASKED]"},
		{"colon", "+KEY: v", "+KEY: [MASKED]"},
		{"export", "+export KEY=v", "+export KEY=[MASKED]"},
		{"spaces", "+  password: v", "+  password: [MASKED]"},
		{"dash", "-OLD_TOKEN=v", "-OLD_TOKEN=[MASKED]"},
		{"later line", "ok\n+DB_PASSWORD=hunter2\n+API_KEY: s3cr3t", "ok\n+DB_PASSWORD=[MASKED]\n+API_KEY: [MASKED]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, n := Redact(tt.in)
			if got != tt.want || n != strings.Count(got, maskToken) {
				t.Fatalf("Redact(%q) = (%q, %d), want %q", tt.in, got, n, tt.want)
			}
			if _, c := redactCounted(tt.in); c != strings.Count(tt.want, maskToken) {
				t.Fatalf("redactCounted count = %d", c)
			}
		})
	}
}

func TestRedactWhitespaceRunsAreLinear(t *testing.T) {
	patterns := map[string]string{"spaces": " ", "tabs": "\t", "alternating": "a ", "mixed": " \t"}
	for name, unit := range patterns {
		t.Run(name, func(t *testing.T) {
			measure := func(n int) time.Duration {
				in := strings.Repeat(unit, n/len(unit))
				best := time.Duration(1<<62 - 1)
				for range 3 {
					start := time.Now()
					redactCounted(in)
					best = min(best, time.Since(start))
				}
				return best
			}
			small, large := measure(64<<10), measure(256<<10)
			if large > 12*max(small, time.Millisecond) {
				t.Fatalf("not linear: 64KiB %v, 256KiB %v", small, large)
			}
		})
	}
}

func TestRedactSecretAfterLongWhitespaceRun(t *testing.T) {
	in := "x" + strings.Repeat(" ", 5000) + "TOKEN=abc"
	got, n := redactCounted(in)
	if n != 1 || !strings.HasSuffix(got, "TOKEN=[MASKED]") {
		t.Fatalf("got count %d, tail %q", n, got[len(got)-20:])
	}
}
