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
	checkGrowth(t, strings.Repeat(line, 2000), strings.Repeat(line, 8000), 10, 20*time.Millisecond)
}

// checkGrowth fails when big takes more than factor times small plus slack. Both
// count as the best of three runs. The runs of big stop at the first one within
// the bound: the best of three could only be faster, so the answer is the same.
func checkGrowth(t *testing.T, small, big string, factor int, slack time.Duration) {
	t.Helper()
	base := fastestRedact(small)
	bound := time.Duration(factor)*base + slack
	best := time.Duration(1<<63 - 1)
	for range 3 {
		start := time.Now()
		Redact(big)
		best = min(best, time.Since(start))
		if best <= bound {
			return
		}
	}
	t.Errorf("%d bytes took %v, %d bytes %v: not linear", len(big), best, len(small), base)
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
	hostile := map[string]func(n int) string{
		"names beside": func(n int) string {
			return strings.Repeat("password is Correct-Horse-Battery-Staple-Wordy-Sentence ", n/56)
		},
		"lines above":           func(n int) string { return strings.Repeat("# c\nCorrect-Horse-Battery-Staple-Wordy-Sentence\n", n/48) },
		"long blank lines":      func(n int) string { return strings.Repeat("\n", n) + namePhrase },
		"code span keys":        func(n int) string { return strings.Repeat("`key: a` ", n/9) },
		"bare key lists":        func(n int) string { return `"keys": [` + strings.Repeat(`"a",`, n/4) },
		"qualified keys":        func(n int) string { return strings.Repeat("API key: ", n/9) },
		"blanks then key":       func(n int) string { return "x" + strings.Repeat(" ", n) + "key: a" },
		"digests in names":      func(n int) string { return strings.Repeat("password=(sha256:"+rndHex+" ", n/82) },
		"long name run":         func(n int) string { return strings.Repeat("Name-", n/5) },
		"long camel run":        func(n int) string { return strings.Repeat("LongName", n/8) },
		"slice bounds":          func(n int) string { return strings.Repeat("a[k:v]", n/6) },
		"slice key bounds":      func(n int) string { return strings.Repeat("a[key:v]", n/8) },
		"bare keys":             func(n int) string { return strings.Repeat(`key:a\,`, n/7) },
		"bare key words":        func(n int) string { return strings.Repeat("key: ab_cd.ef/gh-ij, ", n/21) },
		"bare key in pair":      func(n int) string { return "name: DB_PASSWORD " + strings.Repeat("key: a, ", n/8) },
		"image references":      func(n int) string { return strings.Repeat("a:1@sha256:"+rndHex+" ", n/76) },
		"image tags":            func(n int) string { return "a:" + strings.Repeat("1.", n/2) + "@sha256:x" },
		"equals":                func(n int) string { return strings.Repeat("a.b.c=", n/6) },
		"at signs":              func(n int) string { return strings.Repeat("a@", n/2) },
		"angle brackets":        func(n int) string { return strings.Repeat("<", n) },
		"open tags":             func(n int) string { return strings.Repeat("<password>x", n/11) },
		"nested tags":           func(n int) string { return strings.Repeat("<a><password>", n/13) },
		"begin no end":          func(n int) string { return strings.Repeat("-----BEGIN PGP PRIVATE"+" KEY BLOCK-----\n", n/40) },
		"begin one line":        func(n int) string { return strings.Repeat("-----BEGIN RSA PRIVATE"+" KEY-----", n/32) },
		"scheme repeats":        func(n int) string { return strings.Repeat("://", n/3) },
		"scheme then at":        func(n int) string { return strings.Repeat("a://x", n/5) + "@" },
		"scheme colons":         func(n int) string { return strings.Repeat("x://u:p", n/7) + "@h" },
		"userinfo":              func(n int) string { return "https://" + strings.Repeat("u:p", n/3) + "@h/" },
		"userinfo slash":        func(n int) string { return "https://u:" + strings.Repeat("p/", n/2) + "@h/" },
		"dash u":                func(n int) string { return strings.Repeat("curl -u a:b -u ", n/15) },
		"env lines":             func(n int) string { return strings.Repeat("ENV DB_PASS x\n", n/14) },
		"key attrs":             func(n int) string { return strings.Repeat(`<add key="a" `, n/13) },
		"name esc":              func(n int) string { return strings.Repeat("name:a\\,", n/8) },
		"name esc eq":           func(n int) string { return strings.Repeat("name = a\\;", n/10) },
		"header anchor":         func(n int) string { return strings.Repeat("password:&", n/10) },
		"header tag":            func(n int) string { return strings.Repeat("password:!a,", n/12) },
		"header tag eq":         func(n int) string { return strings.Repeat("token=!x;", n/9) },
		"pairs tf next":         func(n int) string { return "name = \"DB_PASSWORD\"\n" + strings.Repeat("value=null;", n/11) },
		"value esc":             func(n int) string { return strings.Repeat("password:t.Token\\,", n/17) },
		"pairs one line":        func(n int) string { return strings.Repeat(`{"name":"DB_PASSWORD","value":null} `, n/36) },
		"pairs next":            func(n int) string { return "- name: DB_PASSWORD\n" + strings.Repeat("value: null, ", n/13) },
		"pairs many":            func(n int) string { return strings.Repeat("- name: DB_PASSWORD\n  value: null\n", n/34) },
		"block scalar":          func(n int) string { return strings.Repeat("password: |\n  x\n", n/18) },
		"block blanks":          func(n int) string { return "password: |\n" + strings.Repeat("\n", n) },
		"block bare":            func(n int) string { return strings.Repeat("password: |\n", n/13) },
		"plist":                 func(n int) string { return strings.Repeat("<key>API_TOKEN</key>\n", n/21) },
		"tag quotes":            func(n int) string { return strings.Repeat(`<a x="`, n/6) },
		"tag long":              func(n int) string { return strings.Repeat(`<a key="k" `+strings.Repeat("z", 100)+`="`, n/120) },
		"escapes":               func(n int) string { return "a.password=" + strings.Repeat(`a\,`, n/3) },
		"go concat":             func(n int) string { return strings.Repeat("\"-----BEGIN PRIVATE"+" KEY-----\\n\" +\n", n/32) },
		"flags":                 func(n int) string { return "curl " + strings.Repeat("-uaa:b ", n/7) },
		"far at":                func(n int) string { return strings.Repeat("x://u:1/", n/16) + "@" + strings.Repeat("h", n/2) },
		"far at tail":           func(n int) string { return strings.Repeat("x://u:1/", n/16) + "@" + strings.Repeat("h/@", n/6) },
		"block header":          func(n int) string { return strings.Repeat("password: |x ", n/13) },
		"block header c":        func(n int) string { return strings.Repeat("password: | # ", n/14) },
		"block indic":           func(n int) string { return strings.Repeat("password: |2-+ ", n/15) },
		"pair diff":             func(n int) string { return strings.Repeat("-  - name: DB_PASSWORD\n-    value: x\n", n/36) },
		"pair eq":               func(n int) string { return strings.Repeat("name = \"DB_PASSWORD\" value = x\n", n/30) },
		"plist diff":            func(n int) string { return strings.Repeat("+<key>API_TOKEN</key>\n+", n/24) },
		"tag diff":              func(n int) string { return strings.Repeat("+<a key=\"k\"\n+", n/14) },
		"tag bare":              func(n int) string { return strings.Repeat("<a b c d key=\"k\" ", n/18) },
		"env gutter":            func(n int) string { return strings.Repeat("   3 | ENV A b\nStep 3/7 : ENV", n/26) },
		"env gutter big":        func(n int) string { return strings.Repeat(" ", n/2) + "| ENV DB_PASS x\n" },
		"block diff":            func(n int) string { return "+password: |\n" + strings.Repeat("+  s\n context: a\n", n/20) },
		"dotted spaces":         func(n int) string { return strings.Repeat("a.b.c = x ", n/10) },
		"fields":                func(n int) string { return "curl " + strings.Repeat("x/ ", n/3) },
		"escaped open":          func(n int) string { return strings.Repeat(`{\"password\": \"`, n/16) },
		"escaped quotes":        func(n int) string { return strings.Repeat(`\\\"`, n/4) },
		"backslashes":           func(n int) string { return strings.Repeat(`\`, n) },
		"escaped key":           func(n int) string { return `\"password\": \"` + strings.Repeat(`\\\"`, n/4) },
		"escaped array":         func(n int) string { return strings.Repeat(`\"tokens\": [`, n/13) },
		"escaped value":         func(n int) string { return strings.Repeat(`\"name\":\"DB_PASSWORD\",\"value\":null,`, n/40) },
		"parent lines":          func(n int) string { return strings.Repeat("password:\n", n/10) },
		"parent one":            func(n int) string { return strings.Repeat("password:{", n/10) },
		"parent note":           func(n int) string { return strings.Repeat("password: # ", n/12) },
		"nested values":         func(n int) string { return "password:\n" + strings.Repeat("  value: null\n", n/14) },
		"nested bare":           func(n int) string { return "password:\n" + strings.Repeat("  value:\n", n/9) },
		"nested quotes":         func(n int) string { return "password:\n" + strings.Repeat("  value: \"\n", n/11) },
		"nested flow":           func(n int) string { return "password:{" + strings.Repeat("value: # ", n/9) },
		"nested blanks":         func(n int) string { return "password:\n" + strings.Repeat("\n", n) + " value: x" },
		"values one line":       func(n int) string { return "password:\n  " + strings.Repeat("value: x # ", n/12) },
		"markdown emphasis":     func(n int) string { return strings.Repeat("**password:** ", n/14) },
		"markdown open singles": func(n int) string { return strings.Repeat("*a: ", n/4) },
		"markdown nested":       func(n int) string { return "a: " + strings.Repeat("*a ", n/6) + strings.Repeat("x* ", n/6) },
		"markdown joined keys": func(n int) string {
			return ": " + strings.Repeat("*a ", n/62) + strings.Repeat("-----BEGIN* PRIVATE"+" KEY-----\n-----END PRIVATE"+" KEY----- ", n/62)
		},
		"markdown merged ends":  func(n int) string { return "a: " + strings.Repeat("*a ", n/7) + strings.Repeat("x_* ", n/7) },
		"markdown escapes":      func(n int) string { return "a: " + strings.Repeat("[1;1m**", n/7) },
		"markdown stars":        func(n int) string { return "password:" + strings.Repeat("*", n) },
		"markdown rows":         func(n int) string { return strings.Repeat("| password | x1 |\n", n/19) },
		"markdown one row":      func(n int) string { return "|" + strings.Repeat(" password |", n/11) },
		"markdown cell slashes": func(n int) string { return "| password |" + strings.Repeat(`\|`, n/2) },
		"markdown pipes":        func(n int) string { return strings.Repeat("|", n) },
		"markdown row prefixes": func(n int) string { return strings.Repeat("> ", n/2) + "| password | x1 |" },
		"values blanks": func(n int) string {
			return "password:\n  " + strings.Repeat("value: x # ", n/24) + strings.Repeat("\n", n/2)
		},
		"values quoted": func(n int) string {
			return "password:\n  " + strings.Repeat(`value: "" `, n/10) + strings.Repeat("\n", n/2)
		},
		"values unsure": func(n int) string {
			return "password:\n  " + strings.Repeat(`value: # "x `, n/12) + strings.Repeat("\n    y", n/12)
		},
		"value trail": func(n int) string {
			return "password:\n  value: x #" + strings.Repeat(" value: y #", n/24) + strings.Repeat(" ", n/2)
		},
		"tab parents":     func(n int) string { return strings.Repeat("\t", n/2) + strings.Repeat("password:{", n/20) },
		"staircase":       func(n int) string { return staircase(n) },
		"stair bare":      func(n int) string { return staircaseOf("value:", n) },
		"stair block":     func(n int) string { return staircaseOf("value: |", n) },
		"stair note":      func(n int) string { return staircaseOf("value: # c", n) },
		"stair quoted":    func(n int) string { return staircaseOf(`"value":`, n) },
		"stair null":      func(n int) string { return staircaseOf("value: null", n) },
		"quoted keys":     func(n int) string { return strings.Repeat(`'a': `, n/5) },
		"quote colons":    func(n int) string { return strings.Repeat(`':`, n/2) },
		"quote blanks":    func(n int) string { return strings.Repeat(`' ':`+"\t \t ", n/8) },
		"name colons":     func(n int) string { return strings.Repeat(`\"a:`, n/4) },
		"bare words":      func(n int) string { return strings.Repeat(`\"password\": (x `, n/17) },
		"bare depths":     func(n int) string { return strings.Repeat(`\"password\": x \\\"password\\\": x `, n/35) },
		"nested array":    func(n int) string { return `\"tokens\": ` + strings.Repeat(`[`, n) },
		"dotted open":     func(n int) string { return strings.Repeat("a.password:\n", n/12) },
		"brace next":      func(n int) string { return strings.Repeat("password:\n{\n", n/12) },
		"brace blanks":    func(n int) string { return "password:\n" + strings.Repeat("\n", n) + "{" },
		"diff parents":    func(n int) string { return strings.Repeat("-password:\n+x:\n", n/14) },
		"list guard":      func(n int) string { return strings.Repeat(`\"tokens\": [[] `, n/16) },
		"colon bare":      func(n int) string { return strings.Repeat(`\"a:password\": x: `, n/20) },
		"colon depths":    func(n int) string { return strings.Repeat(`\"a:password\": x \\\"a:token\\\": y `, n/38) },
		"prose quoted":    func(n int) string { return strings.Repeat(`'\"password\": x:': `, n/20) },
		"sided blocks":    func(n int) string { return strings.Repeat("-password:\n+token:\n value: x\n", n/28) },
		"sided tabs":      func(n int) string { return "-x\n+" + strings.Repeat("\t", n/2) + strings.Repeat("password:{", n/20) },
		"sided bare":      func(n int) string { return strings.Repeat("-password:\n", n/11) },
		"false closes":    func(n int) string { return strings.Repeat(`password:"\" `, n/13) },
		"quoted bodies":   func(n int) string { return strings.Repeat(`'{"password":"`, n/14) },
		"quoted name esc": func(n int) string { return "'" + strings.Repeat(`name:a\,`, n/8) + "': y" },
		"quoted escapes":  func(n int) string { return "'" + strings.Repeat(`"password":"a\"`, n/15) + "': y" },
		"glued twice":     func(n int) string { return strings.Repeat(`\"password\": [MASKED][MASKED]x `, n/34) },
		"quoted colons":   func(n int) string { return strings.Repeat(`'a':`, n/4) },
		"quoted overlap":  func(n int) string { return "'" + strings.Repeat(`password:x\,`, n/12) + "': y" },
		"quoted pairs":    func(n int) string { return "'" + strings.Repeat(`{"name":"DB_PASSWORD","value":"x"}`, n/34) + "': y" },
		"quoted tags":     func(n int) string { return "'" + strings.Repeat("<password>x", n/11) + "': y" },
		"quoted nest": func(n int) string {
			return "password:\n  '" + strings.Repeat("value: x,", n/18) + "': y" + strings.Repeat(" ", n/2)
		},
		"nest no newline":       func(n int) string { return strings.Repeat("PASSWD:\n\\ value:", n/16) },
		"nest no newline text":  func(n int) string { return "password:\n" + strings.Repeat("\\ value: x\n", n/11) },
		"nest no newline quote": func(n int) string { return "password:\n" + strings.Repeat("\\ value: \"x\n", n/12) },
		"nest no newline null":  func(n int) string { return "password:\n" + strings.Repeat("\\ value: null\n\n", n/15) },
		"nest no newline deep": func(n int) string {
			return "password:\n" + strings.Repeat("\\ value: x\n\\ value:\n     y\n", n/28)
		},
		"quoted body lines": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: x': y\n", n/32) + strings.Repeat("     y\n", n/14)
		},
		"quoted body turns": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: x': y\n     y\n", n/24)
		},
		"quoted body diff": func(n int) string {
			return "@@ -0,0 +1,9 @@\n+'password:{': y\n" + strings.Repeat("+\\ 'value: x': y\n", n/34) + strings.Repeat("+     y\n", n/16)
		},
		"quoted body quotes": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: \"a': y\n", n/34) + strings.Repeat("     y\n", n/14)
		},
		"quoted body null": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: null, a': y\n", n/44) + strings.Repeat("     y\n", n/14)
		},
		"quoted body long line": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: x': y\n", n/32) + "     " + strings.Repeat("y", n/2)
		},
		"quoted body indent": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: x': y\n", n/32) + strings.Repeat(" ", n/2) + "y"
		},
		"quoted body marker": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: null': y\n", n/40) + "     [MASKED]\n" + strings.Repeat("y", n/2)
		},
		"quoted body tabs": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ \t'value: x': y\n\\      'value: x': y\n", n/76) + strings.Repeat("\t\t\ty\n", n/10)
		},
		"nest marker blanks": func(n int) string {
			return "password:\n" + strings.Repeat("\\ value:\n", n/18) + "     [MASKED]" + strings.Repeat(" ", n/2)
		},
		"nest marker blanks diff": func(n int) string {
			return "+password:\n" + strings.Repeat("+\\ value:\n", n/20) + "+     [MASKED]" + strings.Repeat(" ", n/2)
		},
		"quoted marker blanks": func(n int) string {
			return "'password:{': y\n" + strings.Repeat("\\ 'value: # a': y\n", n/36) + "     [MASKED]" + strings.Repeat(" ", n/2)
		},
		"quoted trailing blanks": func(n int) string {
			return "'password:{': y\n  " + strings.Repeat("'value: x': ", n/24) + strings.Repeat(" ", n/2)
		},
		"quoted one line": func(n int) string {
			return strings.Repeat("'password:{value: x': ", n/44) + strings.Repeat(" ", n/2)
		},
		"quoted flow":        func(n int) string { return "'" + strings.Repeat("password:{value: null, ", n/23) + "': y" },
		"quoted diff":        func(n int) string { return "+'" + strings.Repeat("password:{", n/10) + "': y" },
		"null comments":      func(n int) string { return strings.Repeat("password:\n  value: null # x\n    y\n", n/36) },
		"glued markers":      func(n int) string { return strings.Repeat(`\"password\": [MASKED]x `, n/25) },
		"cli password flags": func(n int) string { return strings.Repeat("--password ", n/len("--password ")) },
		"cli login flags":    func(n int) string { return strings.Repeat("docker login -p ", n/len("docker login -p ")) },
		"cli echo pipes":     func(n int) string { return strings.Repeat("echo a | ", n/len("echo a | ")) },
		"cli setenv":         func(n int) string { return strings.Repeat(`setenv("password", "`, n/len(`setenv("password", "`)) },
		"cli escaped blanks": func(n int) string { return strings.Repeat(`--token x\ `, n/len(`--token x\ `)) },
		"cli substitutions":  func(n int) string { return strings.Repeat("--token $( ", n/len("--token $( ")) },
		"cli quote words":    func(n int) string { return strings.Repeat(`docker "x\" `, n/len(`docker "x\" `)) },
		"cli npm names":      func(n int) string { return strings.Repeat(`_auth=x\ `, n/len(`_auth=x\ `)) },
		"cli subscripts":     func(n int) string { return strings.Repeat(`["token"]=x\ `, n/len(`["token"]=x\ `)) },
		"cli short names":    func(n int) string { return strings.Repeat("pwd: /a ", n/len("pwd: /a ")) },
		"cli stdin": func(n int) string {
			return strings.Repeat("echo x | --password-stdin ", n/len("echo x | --password-stdin "))
		},
		"cli token backslashes":     func(n int) string { return "--token " + strings.Repeat(`\`, n) },
		"cli auth backslashes":      func(n int) string { return "_auth=" + strings.Repeat(`\`, n) },
		"cli subscript backslashes": func(n int) string { return `["token"]=1` + strings.Repeat(`\`, n) },
		"cli echo backslashes":      func(n int) string { return "echo x" + strings.Repeat(`\`, n) + " | docker login --password-stdin" },
		"cli open quotes":           func(n int) string { return strings.Repeat("--password \"a\n", n/len("--password \"a\n")) },
		"cli single quotes":         func(n int) string { return strings.Repeat("echo 'a\n", n/len("echo 'a\n")) },
		"cli ansi quotes":           func(n int) string { return strings.Repeat("--token $'\\", n/len("--token $'\\")) },
		"cli document marks":        func(n int) string { return "--password-stdin " + strings.Repeat("<<E ", n/len("<<E ")) },
		"cli documents": func(n int) string {
			return "" + strings.Repeat("--password-stdin <<E ", n/len("--password-stdin <<E "))
		},
		"cli empty groups":    func(n int) string { return "" + strings.Repeat("--token $() ", n/len("--token $() ")) },
		"cli sshpass escapes": func(n int) string { return strings.Repeat(`sshpass -P \"`, n/len(`sshpass -P \"`)) },
		"cli redirects":       func(n int) string { return strings.Repeat("--password-stdin <<E\n", n/len("--password-stdin <<E\n")) },
		"cli here strings":    func(n int) string { return strings.Repeat("<<< x ", n/len("<<< x ")) },
		"cli glued groups":    func(n int) string { return strings.Repeat("docker $( ", n/len("docker $( ")) },
		"cli code spans":      func(n int) string { return strings.Repeat("`--password`, ", n/len("`--password`, ")) },
		"cli removed lines":   func(n int) string { return strings.Repeat("-  --password\n", n/len("-  --password\n")) },
		"cli comment items":   func(n int) string { return strings.Repeat("- --password #\n#\n", n/len("- --password #\n#\n")) },
		"cli comment blanks": func(n int) string {
			return strings.Repeat("- #a\n", n/10) + strings.Repeat(" ", n/2) + "'"
		},
		"cli list commands":  func(n int) string { return strings.Repeat("- docker\n\n", n/len("- docker\n\n")) },
		"cli quoted sshpass": func(n int) string { return strings.Repeat(`sshpass -P "a" `, n/len(`sshpass -P "a" `)) },
		"cli hash items":     func(n int) string { return strings.Repeat("- #a\n", n/len("- #a\n")) },
		"cli echo quotes": func(n int) string {
			return strings.Repeat(`echo a\" b | `, n/len(`echo a\" b | `)) + "x --password-stdin"
		},
		"cli escaped setenv": func(n int) string { return strings.Repeat(`_auth=setenv(\"pwd\", `, n/len(`_auth=setenv(\"pwd\", `)) },
		"cli changed sides": func(n int) string {
			return strings.Repeat("docker login \\\n- a\n+ -p x\n", n/len("docker login \\\n- a\n+ -p x\n"))
		},
		"cli escaped subscripts": func(n int) string { return strings.Repeat(`m[\"token\"]=`, n/len(`m[\"token\"]=`)) },
		"older code spans":       func(n int) string { return strings.Repeat("`password=x ", n/len("`password=x ")) },
		"older code open":        func(n int) string { return strings.Repeat("`password=\"", n/len("`password=\"")) },
		"older lists":            func(n int) string { return strings.Repeat(`"tokens":["x",`, n/len(`"tokens":["x",`)) },
		"older closed lists":     func(n int) string { return "-" + strings.Repeat(`"tokens":[]`, n/len(`"tokens":[]`)) },
		"older tags":             func(n int) string { return strings.Repeat("password: !a ", n/len("password: !a ")) },
		"older objects":          func(n int) string { return strings.Repeat(`value:x}name:A_KEY `, n/len(`value:x}name:A_KEY `)) },
		"older pair quotes":      func(n int) string { return strings.Repeat(`value:"\" name:A_KEY `, n/len(`value:"\" name:A_KEY `)) },
		"older entries":          func(n int) string { return strings.Repeat(" name: A_KEY\n  value: x\n", n/26) },
		"older dotted":           func(n int) string { return strings.Repeat(`a.password: "\" `, n/len(`a.password: "\" `)) },
		"older dotted values":    func(n int) string { return strings.Repeat(`a.password:\ `, n/len(`a.password:\ `)) },
		"older long names":       func(n int) string { return strings.Repeat("name: A_KEY]", n/len("name: A_KEY]")) },
		"older escaped names":    func(n int) string { return strings.Repeat(`}name:A_KEY\"`, n/len(`}name:A_KEY\"`)) },
		"older single names":     func(n int) string { return strings.Repeat(`}name:A_KEY\'`, n/len(`}name:A_KEY\'`)) },
		"older code names":       func(n int) string { return strings.Repeat("}name:A_KEY\\`", n/len("}name:A_KEY\\`")) },
		"older blank names":      func(n int) string { return strings.Repeat(" ", n/2) + strings.Repeat("name: A_KEY ", n/24) },
		"older quoted names":     func(n int) string { return strings.Repeat(`"name":"A_KEY"=`, n/len(`"name":"A_KEY"=`)) },
		"older name columns":     func(n int) string { return strings.Repeat(" name: A_KEY\n  name: A_KEY\n", n/28) },
		"older short names":      func(n int) string { return strings.Repeat(`a.pwd: x\ `, n/len(`a.pwd: x\ `)) },
		"older env":              func(n int) string { return strings.Repeat(`\"ENV A_KEY x`, n/len(`\"ENV A_KEY x`)) },
	}
	// Each size is built on its own: a cut off input has another shape.
	for name, build := range hostile {
		t.Run(name, func(t *testing.T) {
			checkGrowth(t, build(mib/4), build(mib), 7, 50*time.Millisecond)
		})
	}
}

// staircase is value lines, each deeper than the one before.
func staircase(size int) string { return staircaseOf("value: x", size) }

func staircaseOf(line string, size int) string {
	var b strings.Builder
	b.WriteString("password:\n")
	for depth := 1; b.Len() < size; depth++ {
		b.WriteString(strings.Repeat(" ", depth) + line + "\n")
	}
	return b.String()
}
