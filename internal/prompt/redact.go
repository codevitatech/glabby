package prompt

import (
	"regexp"
	"strings"
)

var (
	gitLabTokenPattern = regexp.MustCompile(`(?i)\b(?:(?:glpat|gloas|glrt|gldt|glptt|glft|glcbt|glimt|glsoat|glffct|glagent)-|gr1348941)[A-Za-z0-9_-]+`)
	headerPattern      = regexp.MustCompile(`(?i)\b(?:authorization|private-token)\s*:\s*[^\r\n]*`)
	privateKeyPattern  = regexp.MustCompile(`-----BEGIN [^-]*KEY-----[\s\S]*?-----END [^-]*KEY-----`)
	urlCredential      = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)?[^:/@\s]+:[^/@\s]+@([^/\s?#]+)`)
	encodedRunPattern  = regexp.MustCompile(`[A-Za-z0-9+/=_-]{40,}`)
)

const maskToken = "[MASKED]"

// sentinel stands for the marker while text is redacted and counted. Clean
// strips NUL, so a NUL in cleaned text is always a replacement made here, and
// the text of a trace that already holds "[MASKED]" is not counted.
const sentinel = "\x00"

// Redact replaces known credential patterns with [MASKED] and returns the
// number of replacements.
func Redact(s string) (string, int) {
	return redactWith(s, maskToken)
}

func redactWith(s, marker string) (string, int) {
	total := 0
	s, total = redactPrivateKeys(s, total, marker)
	s, total = replaceMatches(headerPattern, s, total, marker)
	s, total = redactSensitiveVariables(s, total, marker)
	for _, pattern := range []*regexp.Regexp{
		gitLabTokenPattern,
		privateKeyPattern,
	} {
		s, total = replaceMatches(pattern, s, total, marker)
	}
	s, total = redactURLUserinfo(s, total, marker)
	s, total = redactBasicAuthFlags(s, total, marker)
	s, total = replaceURLCredentials(s, total, marker)

	matches := encodedRunPattern.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s, total
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		start, end := match[0], match[1]
		value := s[start:end]
		if isCommitSHA(s, start, value) || isPathLike(value) {
			continue
		}
		out.WriteString(s[last:start])
		out.WriteString(marker)
		last = end
		total++
	}
	if last == 0 {
		return s, total
	}
	out.WriteString(s[last:])
	return out.String(), total
}

// credKey is a parsed "key<sep>value" start.
type credKey struct {
	start, end, valueStart int
	name                   string // the key without quotes
	sep                    byte   // '=' or ':'
	walrus                 bool   // a ":=" declaration
	quoted                 bool
}

// parseCredentialKey parses "key<sep>value" at start. walrus reports a ":="
// declaration, whose value counts only when it is a quoted literal. A
// comparison ("==") is not an assignment.
func parseCredentialKey(s string, start int) (credKey, bool) {
	if start > 0 && !isCredentialBoundary(s[start-1]) {
		return credKey{}, false
	}
	var k credKey
	var ok bool
	k.start, k.end, ok = parseKeyAfterPrefix(s, skipKeyPrefix(s, start))
	if !ok {
		return credKey{}, false
	}
	k.name = strings.Trim(s[k.start:k.end], "\"'")
	k.quoted = k.start > 0 && isQuote(s[k.start-1]) && k.end < len(s) && s[k.end-1] == s[k.start-1]
	i := skipSpaces(s, k.end)
	if !hasAssignmentSeparator(s, i) {
		return credKey{}, false
	}
	k.sep = s[i]
	next := byte(0)
	if i+1 < len(s) {
		next = s[i+1]
	}
	switch {
	case s[i] == '=' && next == '=':
		return credKey{}, false
	case s[i] == ':' && next == '=':
		k.walrus = true
		k.valueStart = skipSpaces(s, i+2)
		return k, true
	}
	k.valueStart = skipSpaces(s, i+1)
	if strings.Contains(k.name, ".") && !k.quoted {
		return dottedKey(s, k, i)
	}
	return k, true
}

// dottedKey applies the rule for a dotted bare key (a.b.password=x), a property
// or a flag: written without spaces it is accepted; written with spaces it must
// be the first token of a properties-style line, since "c.Token = tok" and
// "self.token: str" are code. The separator is at s[sep].
func dottedKey(s string, k credKey, sep int) (credKey, bool) {
	if sep == k.end && s[sep] == '=' {
		return k, true
	}
	if !isPropertyLine(s, k.start, k.name) {
		return credKey{}, false
	}
	// A dotted name is also Go and Python code ("t.token = tok", "c.cfg.token
	// = tok"): written "key = value" it counts only with a value that is not a
	// plain word; "key: value" with two dots counts always.
	if (strings.Count(k.name, ".") < 2 || s[sep] == '=') && !hasNonLetter(s[k.valueStart:credentialValueEnd(s, k.valueStart)]) {
		return credKey{}, false
	}
	k.walrus = true // a field access or a call is code, not a value
	return k, true
}

func hasNonLetter(v string) bool {
	for i := range len(v) {
		if c := v[i]; c < 'A' || c > 'Z' && c < 'a' || c > 'z' {
			return true
		}
	}
	return false
}

// isPropertyLine reports whether the dotted key at keyStart is the first token
// of its line (after a diff marker, indent and list dash) and looks like a
// property name: lower case segments, not a field of self or this.
func isPropertyLine(s string, keyStart int, name string) bool {
	for j := keyStart - 1; j >= 0 && s[j] != '\n'; j-- {
		if c := s[j]; c != ' ' && c != '\t' && c != '+' && c != '-' {
			return false
		}
	}
	if name != strings.ToLower(name) {
		return false
	}
	switch name[:strings.IndexByte(name, '.')] {
	case "self", "this", "cls", "me", "it", "args", "opts", "cfg", "conf", "config":
		return false
	}
	return true
}

// isSensitiveName judges a variable or key name; a dotted name by its last
// segment only (spring.session.timeout is a timeout, app.secret.key a key).
func isSensitiveName(name string) bool {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	return isSensitiveVariable(name)
}

func skipKeyPrefix(s string, i int) int {
	// A leading "+" marks an added line of a diff; treat it like "-".
	if i < len(s) && s[i] == '+' && (i == 0 || s[i-1] == '\n') {
		i++
	}
	i = skipSpaces(s, i)
	if strings.HasPrefix(s[i:], "export ") {
		i = skipSpaces(s, i+len("export"))
	}
	for i < len(s) && s[i] == '-' {
		i++
	}
	return i
}

func parseKeyAfterPrefix(s string, start int) (int, int, bool) {
	if start >= len(s) {
		return 0, 0, false
	}
	if s[start] == '"' || s[start] == '\'' {
		return parseQuotedKey(s, start)
	}
	end := start
	for end < len(s) && (isIdentifierByte(s[end]) || s[end] == '.' && end > start) {
		end++
	}
	return start, end, end > start
}

func parseQuotedKey(s string, start int) (int, int, bool) {
	quote := s[start]
	keyStart := start + 1
	end := strings.IndexByte(s[keyStart:], quote)
	// A key is on one line: pairing quotes across lines made prose such as
	// "':' or '='" look like a key (!252).
	if end < 0 || strings.IndexByte(s[keyStart:keyStart+end], '\n') >= 0 {
		return 0, 0, false
	}
	return keyStart, keyStart + end + 1, true
}

func skipSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func hasAssignmentSeparator(s string, i int) bool {
	return i < len(s) && (s[i] == '=' || s[i] == ':')
}

func credentialValueEnd(s string, start int) int {
	if start >= len(s) {
		return start
	}
	valueQuote := s[start]
	if isQuote(valueQuote) {
		if end := strings.IndexByte(s[start+1:], valueQuote); end >= 0 {
			return start + end + 2
		}
	}
	for end := start; end < len(s); end++ {
		if s[end] == '\\' && end+1 < len(s) && s[end+1] != '\n' && isCredentialBoundary(s[end+1]) {
			end++ // an escaped separator (a\,b) belongs to the value
			continue
		}
		if isCredentialBoundary(s[end]) {
			return end
		}
	}
	return len(s)
}

func isCredentialBoundary(b byte) bool {
	switch b {
	case 0, ' ', '\t', '\r', '\n', ';', '&', '|', ',', '(', ')', '{', '}', '[', ']', '"', '\'':
		return true
	default:
		return false
	}
}

func isIdentifierByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}

func replaceMatches(pattern *regexp.Regexp, s string, total int, marker string) (string, int) {
	matches := pattern.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s, total
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		out.WriteString(s[last:match[0]])
		out.WriteString(marker)
		last = match[1]
		total++
	}
	out.WriteString(s[last:])
	return out.String(), total
}

func replaceURLCredentials(s string, total int, marker string) (string, int) {
	matches := urlCredential.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s, total
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		if isMaskedPassword(s[match[0]:match[4]], marker) {
			continue // already masked: the text stays as it is
		}
		out.WriteString(s[last:match[0]])
		if match[2] >= 0 {
			out.WriteString(s[match[2]:match[3]])
		}
		out.WriteString(marker)
		out.WriteString(s[match[4]:match[5]])
		last = match[1]
		total++
	}
	out.WriteString(s[last:])
	return out.String(), total
}

// isMaskedPassword reports whether the password of "user:password@" (the text
// of a urlCredential match up to the host) is already the marker.
func isMaskedPassword(userinfo, marker string) bool {
	userinfo = strings.TrimSuffix(userinfo, "@")
	i := strings.LastIndexByte(userinfo, ':')
	return i >= 0 && (userinfo[i+1:] == marker || userinfo[i+1:] == maskToken)
}

func isCommitSHA(s string, start int, value string) bool {
	if len(value) != 40 {
		return false
	}
	for _, r := range value {
		if !isHex(r) {
			return false
		}
	}
	return commitSHAContext(s[:start])
}

// commitSHAContext reports whether prefix ends with the word
// commit or sha, then optional space, one optional ':' or '=', optional space.
// It looks only at the end of prefix, so a log of many hash lines stays linear
// (the regular expression scanned the whole prefix before every hash, #242).
func commitSHAContext(prefix string) bool {
	s := trimRightASCIISpace(prefix)
	if n := len(s); n > 0 && (s[n-1] == ':' || s[n-1] == '=') {
		s = trimRightASCIISpace(s[:n-1])
	}
	for _, word := range [...]string{"commit", "sha"} {
		n := len(s) - len(word)
		if n >= 0 && strings.EqualFold(s[n:], word) && (n == 0 || !isWordByte(s[n-1])) {
			return true
		}
	}
	return false
}

// trimRightASCIISpace trims what \s matches in Go regular expressions.
func trimRightASCIISpace(s string) string {
	return strings.TrimRight(s, " \t\n\f\r")
}

func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isHex(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

// Clean removes hidden control and directionality characters from CI text.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 && r != '\n' && r != '\t':
			return -1
		case r >= 0x7f && r <= 0x9f:
			return -1
		case r == 0x061c,
			r >= 0x200b && r <= 0x200f,
			r >= 0x202a && r <= 0x202e,
			r == 0x2028 || r == 0x2029,
			r >= 0x2060 && r <= 0x2069,
			r == 0xfeff:
			return -1
		default:
			return r
		}
	}, s)
}

// redactCounted is Redact for cleaned text, counting the markers that are left
// in the result: two patterns hitting one secret leave, and count, one.
func redactCounted(s string) (string, int) {
	redacted, _ := redactWith(s, sentinel)
	return strings.ReplaceAll(redacted, sentinel, maskToken), strings.Count(redacted, sentinel)
}

func cleanAndRedact(s string) (string, int) {
	return redactCounted(Clean(s))
}

// cleanAndRedactLines cleans and redacts s as one log block (so multi-line
// patterns such as PEM keys still match), then splits it into lines with the
// exact number of redactions made on each resulting line. Pre-existing literal
// "[MASKED]" text from GitLab traces is not counted.
func cleanAndRedactLines(s string) ([]string, []int) {
	redacted, _ := redactWith(Clean(s), sentinel)
	lines := strings.Split(redacted, "\n")
	counts := make([]int, len(lines))
	for i, line := range lines {
		if c := strings.Count(line, sentinel); c > 0 {
			counts[i] = c
			lines[i] = strings.ReplaceAll(line, sentinel, maskToken)
		}
	}
	return lines, counts
}

func cleanAndRedactInline(s string) (string, int) {
	s = Clean(s)
	s = strings.NewReplacer("\n", " ", "\r", " ").Replace(s)
	return redactCounted(s)
}

func cleanSHA(s string) (string, int) {
	s = Clean(s)
	if len(s) == 40 {
		isSHA := true
		for _, r := range s {
			if !isHex(r) {
				isSHA = false
				break
			}
		}
		if isSHA {
			return s, 0
		}
	}
	return redactCounted(s)
}
