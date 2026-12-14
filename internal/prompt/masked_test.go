package prompt

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestMaskedSecretOutsideTailNotCounted(t *testing.T) {
	tokA := "glpat" + "-aaaaaaaaaaaaaaaaaaaa"
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = fmt.Sprintf("ordinary output %d", i)
	}
	lines[10] = "export EARLY_TOKEN=" + tokA

	in := testInput()
	in.SectionLines = lines
	in.TotalLines = len(lines)

	res := Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if strings.Contains(res.Text, "[MASKED]") || strings.Contains(res.Text, tokA) {
		t.Fatalf("unexpected secret or mask in text:\n%s", res.Text)
	}
	if res.Masked != 0 {
		t.Fatalf("Masked = %d, want 0 for secret outside tail window", res.Masked)
	}
}

func TestMaskedSecretInsideTailCounted(t *testing.T) {
	tokA := "glpat" + "-aaaaaaaaaaaaaaaaaaaa"
	tokB := "glpat" + "-bbbbbbbbbbbbbbbbbbbb"
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = fmt.Sprintf("ordinary output %d", i)
	}
	lines[10] = "export EARLY_TOKEN=" + tokA
	lines[180] = "export LATE_TOKEN=" + tokB

	in := testInput()
	in.SectionLines = lines
	in.TotalLines = len(lines)

	res := Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if res.Masked != 1 {
		t.Fatalf("Masked = %d, want 1 for secret inside tail window", res.Masked)
	}
	if got := strings.Count(res.Text, "[MASKED]"); got != 1 {
		t.Fatalf("[MASKED] count in text = %d, want 1", got)
	}
}

func TestMaskedErrorRangeLineCountedOnce(t *testing.T) {
	tokA := "glpat" + "-aaaaaaaaaaaaaaaaaaaa"
	in := testInput()
	in.SectionLines = []string{
		"ordinary before",
		"fatal error: TOKEN=" + tokA,
		"ordinary after",
	}
	in.TotalLines = len(in.SectionLines)

	both := Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if both.Masked != 1 {
		t.Fatalf("Tail+ErrorLines Masked = %d, want 1", both.Masked)
	}
	errOnly := Build(in, Options{Tail: false, ErrorLines: true, MaxTokens: 4000})
	if errOnly.Masked != 1 {
		t.Fatalf("ErrorLines-only Masked = %d, want 1", errOnly.Masked)
	}
}

func TestMaskedLiteralFromGitLabTraceNotCounted(t *testing.T) {
	tokA := "glpat" + "-aaaaaaaaaaaaaaaaaaaa"
	in := testInput()
	in.SectionLines = []string{
		"Deploying with variable [MASKED]",
		"error: authentication failed for [MASKED]",
	}
	in.TotalLines = len(in.SectionLines)

	res := Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if !strings.Contains(res.Text, "[MASKED]") {
		t.Fatalf("expected literal [MASKED] to stay in text:\n%s", res.Text)
	}
	if res.Masked != 0 {
		t.Fatalf("Masked = %d, want 0 for literal [MASKED] already in trace", res.Masked)
	}

	in.SectionLines = append(in.SectionLines, "export LEAKED_TOKEN="+tokA)
	res = Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if res.Masked != 1 {
		t.Fatalf("Masked = %d, want 1 when one real secret accompanies literal [MASKED]", res.Masked)
	}
}

func TestFitTrimmingDropsMaskCount(t *testing.T) {
	tokEarly := "glpat" + "-11111111111111111111"
	tokLate := "glpat" + "-22222222222222222222"

	lines := make([]string, 120)
	for i := range lines {
		lines[i] = fmt.Sprintf("log output padding line %03d %s", i, strings.Repeat("x", 30))
	}
	lines[5] = "export EARLY_TAIL_TOKEN=" + tokEarly
	lines[115] = "export LATE_TAIL_TOKEN=" + tokLate

	in := testInput()
	in.CIDefinition = ""
	in.ChangedFiles = nil
	in.SectionLines = lines
	in.TotalLines = len(lines)

	opt := Options{Tail: true, ErrorLines: false, MaxTokens: 4000}
	if full := Build(in, opt); full.Masked != 2 {
		t.Fatalf("full Build().Masked = %d, want 2", full.Masked)
	}

	limit := len(Build(in, Options{Tail: true, MaxTokens: 450}).Text)
	fitted, err := Fit(in, opt, limit)
	if err != nil {
		t.Fatal(err)
	}
	if !fitted.Trimmed || strings.Contains(fitted.Text, "EARLY_TAIL_TOKEN") || !strings.Contains(fitted.Text, "LATE_TAIL_TOKEN=[MASKED]") {
		t.Fatalf("unexpected trimmed window:\n%s", fitted.Text)
	}
	if fitted.Masked != 1 {
		t.Fatalf("Fit().Masked = %d, want 1 after early secret was trimmed", fitted.Masked)
	}
}

func TestSectionHeaderAndDroppedErrorGroupMasks(t *testing.T) {
	tokA := "glpat" + "-11111111111111111111"
	tokB := "glpat" + "-22222222222222222222"

	in := testInput()
	in.CIDefinition = ""
	in.ChangedFiles = nil
	in.FailedSection = "step_script SECRET_TOKEN=" + tokA
	in.SectionLines = []string{"ordinary output"}
	in.TotalLines = 1

	if got := Build(in, Options{Tail: true, MaxTokens: 4000}); got.Masked != 1 {
		t.Fatalf("rendered section header Masked = %d, want 1", got.Masked)
	}
	if got := Build(in, Options{Tail: true, MaxTokens: 1}); strings.Contains(got.Text, "### Failed section") || got.Masked != 0 {
		t.Fatalf("trimmed-out section header Masked = %d, want 0:\n%s", got.Masked, got.Text)
	}

	// Two separate error groups: dropping the first drops its mask count too.
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = fmt.Sprintf("context padding %02d %s", i, strings.Repeat("y", 35))
	}
	lines[2] = "compile error FIRST_TOKEN=" + tokA
	lines[25] = "compile error SECOND_TOKEN=" + tokB
	in.FailedSection = "step_script"
	in.SectionLines = lines
	in.TotalLines = len(lines)

	fullErr := Build(in, Options{ErrorLines: true, MaxTokens: 4000})
	if fullErr.Masked != 2 {
		t.Fatalf("two error groups Masked = %d, want 2", fullErr.Masked)
	}
	oneGroup := Build(in, Options{ErrorLines: true, MaxTokens: fullErr.Tokens - 15})
	if strings.Contains(oneGroup.Text, "FIRST_TOKEN") || !strings.Contains(oneGroup.Text, "SECOND_TOKEN=[MASKED]") {
		t.Fatalf("expected first error group dropped and second kept:\n%s", oneGroup.Text)
	}
	if oneGroup.Masked != 1 {
		t.Fatalf("after dropping first error group Masked = %d, want 1", oneGroup.Masked)
	}
}

func TestMaskedMultilinePrivateKeyInWindow(t *testing.T) {
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = fmt.Sprintf("ordinary output %d", i)
	}
	lines[5] = "-----BEGIN RSA PRIVATE KEY-----"
	lines[6] = "MIIEpAIBAAKCAQEAtestpayload"
	lines[7] = "-----END RSA PRIVATE KEY-----"

	in := testInput()
	in.SectionLines = lines
	in.TotalLines = len(lines)

	outside := Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if outside.Masked != 0 || strings.Contains(outside.Text, "PRIVATE KEY") {
		t.Fatalf("outside window Masked = %d, want 0:\n%s", outside.Masked, outside.Text)
	}

	lines[190] = lines[5]
	lines[191] = lines[6]
	lines[192] = lines[7]
	in.SectionLines = lines
	inside := Build(in, Options{Tail: true, ErrorLines: true, MaxTokens: 4000})
	if inside.Masked != 1 || strings.Contains(inside.Text, "PRIVATE KEY") {
		t.Fatalf("inside window Masked = %d, want 1:\n%s", inside.Masked, inside.Text)
	}
}

// Whatever the options and size limits, the count is the number of markers in
// the text, on the Build path and on every Fit path (trim, drop sections).
func TestMaskedMatchesMarkersInEveryBuildAndFit(t *testing.T) {
	p := Prepare(preparedInput())
	check := func(what string, opt Options, res Result) {
		t.Helper()
		if got := strings.Count(res.Text, "[MASKED]"); res.Masked != got {
			t.Errorf("%s %+v: Masked = %d, markers in text = %d", what, opt, res.Masked, got)
		}
	}
	for mask := range 16 {
		opt := Options{Tail: mask&1 != 0, ErrorLines: mask&2 != 0, CIDefinition: mask&4 != 0, ChangedFiles: mask&8 != 0}
		for _, tokens := range []int{4000, 600, 200, 60, 1} {
			o := opt
			o.MaxTokens = tokens
			check("Build", o, p.Build(o))
		}
		for _, limit := range []int{200000, 6000, 3000, 2000, 1500, 1200} {
			o := opt
			o.MaxTokens = 4000
			if res, err := p.Fit(o, limit); err == nil {
				check(fmt.Sprintf("Fit(%d)", limit), o, res)
			}
		}
	}
}

// Two patterns can hit the same secret (a token in URL user info): one marker
// is left in the text, so one is counted.
func TestMaskedOverlappingPatternsCountOneMarker(t *testing.T) {
	in := "https://u:" + "glpat" + "-abcdefghijklmnop@host.test/x"
	for name, fn := range map[string]func(string) (string, int){"block": cleanAndRedact, "inline": cleanAndRedactInline} {
		got, n := fn(in)
		if want := strings.Count(got, "[MASKED]"); n != want || n != 1 {
			t.Errorf("%s: (%q, %d), want one marker counted once", name, got, n)
		}
	}
	if _, n := cleanSHA("glpat" + "-abcdefghijklmnop"); n != 1 {
		t.Errorf("cleanSHA count = %d, want 1", n)
	}
}

// The count uses NUL as the marker while redacting; that must not change the
// text, or adjacent markers could merge into one.
func TestRedactCountingLeavesTextUnchanged(t *testing.T) {
	parts := []string{
		"glpat" + "-abcdefghij", "TOKEN=", "SECRET: ", "x", " ", ";", ",", "(", "\n", "[MASKED]",
		"Authorization: ", "https://u:p@h/", "-----BEGIN KEY-----", "-----END KEY-----", "PASS=a", "\"", "'",
	}
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed seed makes the test repeatable
	for range 3000 {
		var b strings.Builder
		for range 1 + rnd.IntN(8) {
			b.WriteString(parts[rnd.IntN(len(parts))])
		}
		s := b.String()
		want, _ := Redact(Clean(s))
		if got, _ := cleanAndRedact(s); got != want {
			t.Fatalf("cleanAndRedact(%q) = %q, want %q", s, got, want)
		}
		lines, _ := cleanAndRedactLines(s)
		if got := strings.Join(lines, "\n"); got != want {
			t.Fatalf("cleanAndRedactLines(%q) = %q, want %q", s, got, want)
		}
	}
}
