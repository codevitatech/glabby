package prompt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The eval set of testdata/evals (see its README) judges changes to redaction:
// labelled samples, and per kind their number and the exact mistakes of today's
// code, by name.

const evalDir = "testdata/evals"

// leakWindow is how much of a secret in a row counts as a leak: a partly
// masked secret is a missed one.
const leakWindow = 6

var evalKinds = []string{
	"diff-config", "diff-go", "diff-json", "diff-shell", "diff-yaml",
	"trace-deploy", "trace-docker", "trace-go", "trace-java", "trace-node", "trace-python",
}

type evalLabel struct {
	line int    // line of the label in its file
	raw  string // as written, with placeholders
	text string // expanded
}

type evalSample struct {
	name          string
	line          int
	secrets, keep []evalLabel
	body          string
}

// evalScore is what baseline.json records per kind. A mistake is written
// "<sample name>: <label as written>", in file order.
type evalScore struct {
	Samples       int      `json:"samples"`
	MissedSecrets []string `json:"missed_secrets"`
	MaskedKeeps   []string `json:"masked_keeps"`
}

var (
	evalPlaceholder = regexp.MustCompile(`%[A-Z][A-Z0-9_]*%`)
	// goTestMarker lines start like a sample header but belong to a body.
	goTestMarker = regexp.MustCompile(`^=== (RUN|PAUSE|CONT|NAME) +(Test|Fuzz|Example)\S*$`)
)

// evalReplacer builds the fake secrets at run time (#244).
func evalReplacer() *strings.Replacer {
	const dashes = "-----"
	return strings.NewReplacer(
		"%GLPAT%", fakeGLPA,
		"%JWT%", fakeJWT,
		"%B64_48%", rndB64,
		"%HEX_40%", rndHex[:40],
		"%HEX_64%", rndHex,
		"%PW%", "hunter2"+"hunter2",
		"%KEY16%", "x9Qv7Lm2"+"Pq8Rt4Wz",
		"%AWSKEY%", "AKIA"+"IOSFODNN7EXAMPLE",
		"%AWSSECRET%", "wJalrXUtnFEMI/K7MDENG/"+"bPxRfiCYq8Zt3VnR0x",
		"%HEX_96%", rndHex+rndHex[:32],
		"%HEX_128%", rndHex+rndHex,
		"%B32_48%", "MZXW6YTBOI4DQNRSGQ3TKMJX"+"KRSXG5BAO5SWY3DPEHPK3PXP",
		"%LOW_48%", "k3j9x0qpz7vt2mhr8wbn4cyd"+"6fgs1lae5uio0r7tq2zxm9vd",
		"%LETTERS48%", "FmfHnEHIjPygQkvMXkQEoSfc"+"BZgoNlhUkPWPEVurVgeObKXa",
		"%LETTERS16%", "kJhGfDsQ"+"wRtYpLkZ",
		"%PW8%", "hunter"+"22",
		"%PW11%", "Zq7-vbn2"+"Lx4",
		"%PEM_BEGIN%", dashes+"BEGIN OPENSSH PRIVATE"+" KEY"+dashes,
		"%PEM_END%", dashes+"END OPENSSH PRIVATE"+" KEY"+dashes,
		"%SSH_BODY1%", "b3BlbnNzaC1rZXktdjEA"+"AAAABG5vbmUAAAAE",
		"%SSH_BODY2%", "QyNTUxOQAAACBqLw9KfY"+"b2HcJmP7sUa5DgEo",
		"%RSA_BEGIN%", dashes+"BEGIN RSA PRIVATE"+" KEY"+dashes,
		"%RSA_END%", dashes+"END RSA PRIVATE"+" KEY"+dashes,
		"%RSA_BODY1%", "MIIEowIBAAKCAQEA"+"z3Vd9fX2mNb7LpQ",
		"%RSA_BODY2%", "Xi1TeN4rBkQ6yWzC"+"tR8uVw2sZa5dFg7",
	)
}

func expandEval(s string) (string, error) {
	out := evalReplacer().Replace(s)
	if p := evalPlaceholder.FindString(out); p != "" {
		return "", fmt.Errorf("unknown placeholder %s", p)
	}
	return out, nil
}

func isEvalHeader(line string) bool {
	return strings.HasPrefix(line, "=== ") && !goTestMarker.MatchString(line)
}

// parseEvals reads the samples of one file.
func parseEvals(data string) ([]evalSample, error) {
	lines := strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n")
	var samples []evalSample
	names := map[string]bool{}
	for i := 0; i < len(lines); {
		if !isEvalHeader(lines[i]) {
			return nil, fmt.Errorf("line %d: want \"=== name\"", i+1)
		}
		sample, next, err := parseEval(lines, i)
		if err != nil {
			return nil, fmt.Errorf("sample %q: %w", sample.name, err)
		}
		if names[sample.name] {
			return nil, fmt.Errorf("sample %q: name used twice", sample.name)
		}
		names[sample.name] = true
		samples = append(samples, sample)
		i = next
	}
	return samples, nil
}

// parseEval reads the sample whose header is at lines[i] and returns the index
// of the next header.
func parseEval(lines []string, i int) (evalSample, int, error) {
	s := evalSample{name: strings.TrimSpace(lines[i][len("=== "):]), line: i + 1}
	if s.name == "" {
		return s, 0, fmt.Errorf("line %d: no name", s.line)
	}
	for i++; i < len(lines) && lines[i] != "---"; i++ {
		if err := s.addLabel(lines[i], i+1); err != nil {
			return s, 0, err
		}
	}
	if i >= len(lines) {
		return s, 0, fmt.Errorf("no \"---\" line")
	}
	start := i + 1
	i = start
	for i < len(lines) && !isEvalHeader(lines[i]) {
		i++
	}
	if err := checkBodyLines(lines[start:i], start); err != nil {
		return s, 0, err
	}
	body, err := expandEval(strings.TrimRight(strings.Join(lines[start:i], "\n"), "\n"))
	if err != nil {
		return s, 0, err
	}
	s.body = body
	return s, i, s.check()
}

// checkBodyLines rejects what looks like a mistyped header or a label out of
// place: either would hide a sample or a label inside a body.
func checkBodyLines(body []string, start int) error {
	for i, line := range body {
		label := strings.HasPrefix(line, "secret: ") || strings.HasPrefix(line, "keep: ")
		if label || strings.HasPrefix(line, "===") && !goTestMarker.MatchString(line) {
			return fmt.Errorf("line %d: a label or a mistyped header in a body", start+i+1)
		}
	}
	return nil
}

func (s *evalSample) addLabel(line string, number int) error {
	kind, raw, ok := strings.Cut(line, ": ")
	if !ok || strings.TrimSpace(raw) == "" || kind != "secret" && kind != "keep" {
		return fmt.Errorf("line %d: want \"secret: text\", \"keep: text\" or \"---\"", number)
	}
	text, err := expandEval(raw)
	if err != nil {
		return fmt.Errorf("line %d: %w", number, err)
	}
	label := evalLabel{line: number, raw: raw, text: text}
	if kind == "secret" {
		s.secrets = append(s.secrets, label)
	} else {
		s.keep = append(s.keep, label)
	}
	return nil
}

// check reports a sample without a label, or a label that does not fit the
// body: an absent text, or a keep text that occurs twice, where one masked copy
// would hide behind the other.
func (s *evalSample) check() error {
	if s.body == "" {
		return fmt.Errorf("empty body")
	}
	if len(s.secrets)+len(s.keep) == 0 {
		return fmt.Errorf("no label")
	}
	for _, l := range s.keep {
		if n := strings.Count(s.body, l.text); n != 1 {
			return fmt.Errorf("line %d: keep must occur once in the body, found %d", l.line, n)
		}
	}
	return s.checkSecrets()
}

// checkSecrets also rejects a secret of which a part occurs in the text around
// the secrets, or in another secret: it would count as leaked by accident.
func (s *evalSample) checkSecrets() error {
	texts := make([]string, 0, len(s.secrets))
	for _, l := range s.secrets {
		if !strings.Contains(s.body, l.text) {
			return fmt.Errorf("line %d: secret is not in the body", l.line)
		}
		texts = append(texts, l.text)
	}
	slices.SortFunc(texts, func(a, b string) int { return len(b) - len(a) })
	around := s.body
	for _, text := range texts {
		around = strings.ReplaceAll(around, text, "\x00")
	}
	for _, l := range s.secrets {
		if secretSurvives(around, l.text) {
			return fmt.Errorf("line %d: a part of the secret also occurs elsewhere in the body", l.line)
		}
		for _, other := range texts {
			if other != l.text && secretSurvives(other, l.text) {
				return fmt.Errorf("line %d: a part of the secret also occurs in another secret", l.line)
			}
		}
	}
	return nil
}

// secretSurvives reports whether out holds leakWindow characters in a row of
// secret, or all of a shorter secret.
func secretSurvives(out, secret string) bool {
	n := min(leakWindow, len(secret))
	for i := 0; i+n <= len(secret); i++ {
		if strings.Contains(out, secret[i:i+n]) {
			return true
		}
	}
	return false
}

// scoreEvals names the mistakes on samples, and notes where each one is.
func scoreEvals(file string, samples []evalSample, redact func(string) (string, int)) (evalScore, []string) {
	c := evalScore{Samples: len(samples), MissedSecrets: []string{}, MaskedKeeps: []string{}}
	var notes []string
	for _, s := range samples {
		out, _ := redact(s.body)
		for _, l := range s.secrets {
			if secretSurvives(out, l.text) {
				c.MissedSecrets = append(c.MissedSecrets, s.name+": "+l.raw)
				notes = append(notes, fmt.Sprintf("%s:%d %q: missed secret: %s", file, l.line, s.name, l.raw))
			}
		}
		for _, l := range s.keep {
			if !strings.Contains(out, l.text) {
				c.MaskedKeeps = append(c.MaskedKeeps, s.name+": "+l.raw)
				notes = append(notes, fmt.Sprintf("%s:%d %q: masked keep: %s", file, l.line, s.name, l.raw))
			}
		}
	}
	return c, notes
}

// evalDiff lists what got has and want does not, and the other way round.
func evalDiff(field string, got, want []string) []string {
	left := map[string]int{}
	for _, name := range want {
		left[name]++
	}
	var lines []string
	for _, name := range got {
		if left[name] > 0 {
			left[name]--
			continue
		}
		lines = append(lines, fmt.Sprintf("added to %s: %q", field, name))
	}
	for _, name := range want {
		if left[name] > 0 {
			left[name]--
			lines = append(lines, fmt.Sprintf("removed from %s: %q", field, name))
		}
	}
	return lines
}

func readEvalBaseline(t *testing.T) map[string]evalScore {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(evalDir, "baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline map[string]evalScore
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&baseline); err != nil {
		t.Fatalf("baseline.json: %v", err)
	}
	return baseline
}

// checkEvalFiles fails when the sample files or the baseline entries are not
// exactly evalKinds.
func checkEvalFiles(t *testing.T, baseline map[string]evalScore) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(evalDir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		files[i] = strings.TrimSuffix(filepath.Base(f), ".txt")
	}
	if !slices.Equal(files, evalKinds) {
		t.Fatalf("sample files %v, want %v", files, evalKinds)
	}
	for kind := range baseline {
		if !slices.Contains(evalKinds, kind) {
			t.Errorf("baseline.json: unknown kind %q", kind)
		}
	}
}

func TestRedactEvals(t *testing.T) {
	baseline := readEvalBaseline(t)
	checkEvalFiles(t, baseline)
	for _, kind := range evalKinds {
		t.Run(kind, func(t *testing.T) {
			want, ok := baseline[kind]
			if !ok {
				t.Fatalf("baseline.json has no entry for %q", kind)
			}
			file := kind + ".txt"
			data, err := os.ReadFile(filepath.Join(evalDir, file))
			if err != nil {
				t.Fatal(err)
			}
			samples, err := parseEvals(string(data))
			if err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			got, notes := scoreEvals(file, samples, Redact)
			if changes := evalChanges(got, want); len(changes) > 0 {
				t.Errorf("%s:\n%s\nall mistakes:\n%s\n"+
					"An added name is a regression. When the change is an intended improvement, edit baseline.json by hand.",
					kind, strings.Join(changes, "\n"), strings.Join(notes, "\n"))
			}
		})
	}
}

// evalChanges lists how got differs from the baseline entry want.
func evalChanges(got, want evalScore) []string {
	changes := append(evalDiff("missed_secrets", got.MissedSecrets, want.MissedSecrets),
		evalDiff("masked_keeps", got.MaskedKeeps, want.MaskedKeeps)...)
	if got.Samples != want.Samples {
		changes = append(changes, fmt.Sprintf("samples %d, baseline %d", got.Samples, want.Samples))
	}
	return changes
}

func TestEvalDiffNamesBothSides(t *testing.T) {
	got := evalDiff("missed_secrets", []string{"a: x", "c: z", "c: z"}, []string{"a: x", "b: y", "c: z"})
	want := []string{`added to missed_secrets: "c: z"`, `removed from missed_secrets: "b: y"`}
	if !slices.Equal(got, want) {
		t.Fatalf("evalDiff = %q, want %q", got, want)
	}
}

func TestParseEvalsRejectsMalformedSamples(t *testing.T) {
	tests := []struct{ name, input, want string }{
		{"no header", "body", "want \"=== name\""},
		{"no name", "=== \n---\nx", "no name"},
		{"misspelled label", "=== a\nsercet: x\n---\nx", "want \"secret: text\""},
		{"empty label", "=== a\nkeep: \n---\nx", "want \"secret: text\""},
		{"no separator", "=== a\nkeep: x", "no \"---\""},
		{"empty body", "=== a\n---\n", "empty body"},
		{"unknown placeholder in body", "=== a\n---\n%NOPE%", "unknown placeholder"},
		{"unknown placeholder in label", "=== a\nkeep: %NOPE%\n---\nx", "unknown placeholder"},
		{"absent secret", "=== a\nsecret: y\n---\nx", "secret is not in the body"},
		{"absent keep", "=== a\nkeep: y\n---\nx", "found 0"},
		{"keep twice", "=== a\nkeep: x\n---\nx x", "found 2"},
		{"name twice", "=== a\nkeep: x\n---\nx\n=== a\nkeep: x\n---\nx", "name used twice"},
		{"no label", "=== a\n---\nx", "no label"},
		{"header without a space", "=== a\nkeep: x\n---\nx\n===b\n---\ny", "mistyped header"},
		{"header like a go marker", "=== a\nkeep: x\n---\nx\n===  RUN b\n---\ny", "no label"},
		{"label in a body", "=== a\nkeep: x\n---\nx\nsecret: y", "mistyped header"},
		{"secret part around", "=== a\nsecret: abcdefgh\n---\nabcdefgh cdefgh", "occurs elsewhere"},
		{"secret part shared", "=== a\nsecret: abcdefgh\nsecret: cdefghij\n---\nabcdefgh cdefghij", "another secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseEvals(tt.input); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseEvals(%q) error = %v, want %q", tt.input, err, tt.want)
			}
		})
	}
}

func TestParseEvalsKeepsGoTestMarkersInTheBody(t *testing.T) {
	body := "=== RUN   TestX\n=== PAUSE TestX\n=== CONT  TestX\n=== NAME  TestX/y"
	samples, err := parseEvals("=== a\nkeep: ok\n---\n" + body + "\nok\n\n=== RUN b\nsecret: %PW%\n---\n%PW%\n")
	if err != nil || len(samples) != 2 {
		t.Fatalf("parseEvals = %d samples, %v", len(samples), err)
	}
	if samples[0].body != body+"\nok" || samples[1].body != "hunter2"+"hunter2" {
		t.Fatalf("bodies = %q, %q", samples[0].body, samples[1].body)
	}
}

func TestScoreEvalsCountsPartlyMaskedSecrets(t *testing.T) {
	tests := []struct {
		name, secret, out string
		missed            int
	}{
		{"masked", "abcdefghij", "k=[MASKED]", 0},
		{"whole", "abcdefghij", "k=abcdefghij", 1},
		{"first character masked", "abcdefghij", "k=[MASKED]bcdefghij", 1},
		{"six left", "abcdefghij", "k=[MASKED]efghij", 1},
		{"five left", "abcdefghij", "k=[MASKED]fghij", 0},
		{"short secret whole", "abc", "k=abc", 1},
		{"short secret partly", "abc", "k=[MASKED]bc", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			samples := []evalSample{{name: "a", secrets: []evalLabel{{text: tt.secret}}, keep: []evalLabel{{text: "k="}, {text: "gone"}}}}
			got, notes := scoreEvals("x.txt", samples, func(string) (string, int) { return tt.out, 0 })
			if got.Samples != 1 || len(got.MissedSecrets) != tt.missed || len(got.MaskedKeeps) != 1 || len(notes) != tt.missed+1 {
				t.Fatalf("scoreEvals = %+v %q, want %d missed and 1 masked keep", got, notes, tt.missed)
			}
		})
	}
}
