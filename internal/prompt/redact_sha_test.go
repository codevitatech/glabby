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

// Every scanner of #266 to #269 must stay linear on hostile input: 4x the text
// takes about 4x, never 16x (#252: ratio, not absolute time).
//
// The bound is 7x: linear scans measured 3.9 to 4.2 (with and without -race),
// the mildly quadratic list-item check of round 3 measured 9 to 10 at 1 MiB.
//
// Under -race every scan runs about 20x slower, so the inputs shrink to a
// quarter: 42 inputs at 1 MiB took 320 s there (49 now). A quadratic scan still shows
// a ratio near 16 at that size.
func TestRedactAuditRulesAreLinear(t *testing.T) {
	mib := 1 << 20
	if raceEnabled {
		mib /= 4
	}
	hostile := map[string]string{
		"equals":         strings.Repeat("a.b.c=", mib/6),
		"at signs":       strings.Repeat("a@", mib/2),
		"angle brackets": strings.Repeat("<", mib),
		"open tags":      strings.Repeat("<password>x", mib/11),
		"nested tags":    strings.Repeat("<a><password>", mib/13),
		"begin no end":   strings.Repeat("-----BEGIN PGP PRIVATE"+" KEY BLOCK-----\n", mib/40),
		"begin one line": strings.Repeat("-----BEGIN RSA PRIVATE"+" KEY-----", mib/32),
		"scheme repeats": strings.Repeat("://", mib/3),
		"scheme then at": strings.Repeat("a://x", mib/5) + "@",
		"scheme colons":  strings.Repeat("x://u:p", mib/7) + "@h",
		"userinfo":       "https://" + strings.Repeat("u:p", mib/3) + "@h/",
		"userinfo slash": "https://u:" + strings.Repeat("p/", mib/2) + "@h/",
		"dash u":         strings.Repeat("curl -u a:b -u ", mib/15),
		"env lines":      strings.Repeat("ENV DB_PASS x\n", mib/14),
		"key attrs":      strings.Repeat(`<add key="a" `, mib/13),
		"name esc":       strings.Repeat("name:a\\,", mib/8),
		"name esc eq":    strings.Repeat("name = a\\;", mib/10),
		"header anchor":  strings.Repeat("password:&", mib/10),
		"header tag":     strings.Repeat("password:!a,", mib/12),
		"header tag eq":  strings.Repeat("token=!x;", mib/9),
		"pairs tf next":  "name = \"DB_PASSWORD\"\n" + strings.Repeat("value=null;", mib/11),
		"value esc":      strings.Repeat("password:t.Token\\,", mib/17),
		"pairs one line": strings.Repeat(`{"name":"DB_PASSWORD","value":null} `, mib/36),
		"pairs next":     "- name: DB_PASSWORD\n" + strings.Repeat("value: null, ", mib/13),
		"pairs many":     strings.Repeat("- name: DB_PASSWORD\n  value: null\n", mib/34),
		"block scalar":   strings.Repeat("password: |\n  x\n", mib/18),
		"block blanks":   "password: |\n" + strings.Repeat("\n", mib),
		"block bare":     strings.Repeat("password: |\n", mib/13),
		"plist":          strings.Repeat("<key>API_TOKEN</key>\n", mib/21),
		"tag quotes":     strings.Repeat(`<a x="`, mib/6),
		"tag long":       strings.Repeat(`<a key="k" `+strings.Repeat("z", 100)+`="`, mib/120),
		"escapes":        "a.password=" + strings.Repeat(`a\,`, mib/3),
		"go concat":      strings.Repeat("\"-----BEGIN PRIVATE"+" KEY-----\\n\" +\n", mib/32),
		"flags":          "curl " + strings.Repeat("-uaa:b ", mib/7),
		"far at":         strings.Repeat("x://u:1/", mib/16) + "@" + strings.Repeat("h", mib/2),
		"far at tail":    strings.Repeat("x://u:1/", mib/16) + "@" + strings.Repeat("h/@", mib/6),
		"block header":   strings.Repeat("password: |x ", mib/13),
		"block header c": strings.Repeat("password: | # ", mib/14),
		"block indic":    strings.Repeat("password: |2-+ ", mib/15),
		"pair diff":      strings.Repeat("-  - name: DB_PASSWORD\n-    value: x\n", mib/36),
		"pair eq":        strings.Repeat("name = \"DB_PASSWORD\" value = x\n", mib/30),
		"plist diff":     strings.Repeat("+<key>API_TOKEN</key>\n+", mib/24),
		"tag diff":       strings.Repeat("+<a key=\"k\"\n+", mib/14),
		"tag bare":       strings.Repeat("<a b c d key=\"k\" ", mib/18),
		"env gutter":     strings.Repeat("   3 | ENV A b\nStep 3/7 : ENV", mib/26),
		"env gutter big": strings.Repeat(" ", mib/2) + "| ENV DB_PASS x\n",
		"block diff":     "+password: |\n" + strings.Repeat("+  s\n context: a\n", mib/20),
		"dotted spaces":  strings.Repeat("a.b.c = x ", mib/10),
		"fields":         "curl " + strings.Repeat("x/ ", mib/3),
	}
	for name, in := range hostile {
		t.Run(name, func(t *testing.T) {
			quarter := in[:len(in)/4]
			t1 := fastestRedact(quarter)
			t4 := fastestRedact(in)
			if t1 > 0 && t4 > 7*t1+50*time.Millisecond {
				t.Errorf("4x input took %v vs %v: not linear", t4, t1)
			}
		})
	}
}
