package prompt

import (
	"slices"
	"strings"
)

// maxCallLookAhead bounds how far a call is searched for its closing parenthesis.
const maxCallLookAhead = 256

func isQuote(b byte) bool { return b == '"' || b == '\'' || b == '`' }

// isLiteralValue reports whether the value at [start, end) can be a secret: a
// quoted string, or a bare word. Code is not: a call (helperSession(ctx),
// os.Getenv("X")), a dotted field access after ":=" (cfg.Token), or one of the
// constants true, false, nil, null, None, True and False.
func isLiteralValue(s string, start, end int, walrus bool) bool {
	if isQuote(s[start]) {
		return true
	}
	switch s[start:end] {
	case "true", "false", "nil", "null", "None", "True", "False":
		return false
	}
	if walrus && isFieldAccess(s[start:end]) {
		return false
	}
	return !isCallValue(s, start, end)
}

// isCallValue reports whether the value is a call of a code-looking function:
// a lowercase name with a dot, underscore or camel-case step, and a call text
// (up to the closing parenthesis on the same line) without digits.
func isCallValue(s string, start, end int) bool {
	if end >= len(s) || s[end] != '(' || s[start] < 'a' || s[start] > 'z' || !isCodeIdentifier(s[start:end]) {
		return false
	}
	// The look-ahead is bounded so one long line stays linear; no ")" in the
	// window means not a call, which is the masking (safe) side.
	window := s[end:min(len(s), end+maxCallLookAhead)]
	closing := strings.IndexAny(window, ")\n")
	if closing < 0 || window[closing] != ')' {
		return false
	}
	return !strings.ContainsAny(s[start:end+closing], "0123456789")
}

// isFieldAccess reports whether v is a.b or a.b.c made of identifiers.
func isFieldAccess(v string) bool {
	if !strings.Contains(v, ".") {
		return false
	}
	for _, part := range strings.Split(v, ".") {
		if part == "" || part[0] >= '0' && part[0] <= '9' {
			return false
		}
		for i := range len(part) {
			if c := part[i]; !isIdentifierByte(c) || c == '-' {
				return false
			}
		}
	}
	return true
}

// isCodeIdentifier reports whether v looks like a function name rather than a
// word: it has a dot or underscore, or a lower-to-upper camel-case step.
func isCodeIdentifier(v string) bool {
	for i := range len(v) {
		switch {
		case v[i] == '.' || v[i] == '_':
			return true
		case i > 0 && v[i] >= 'A' && v[i] <= 'Z' && v[i-1] >= 'a' && v[i-1] <= 'z':
			return true
		case !isIdentifierByte(v[i]):
			return false
		}
	}
	return false
}

// isPathLike reports whether an encoded run is a file or import path: at least
// two slashes, no base64 padding or plus, and every segment a short lowercase
// or Capitalised word. A random 40-character secret fails on its segment, and
// a run with no letter or digit (a "-----" rule) holds no secret at all.
func isPathLike(run string) bool {
	hasAlnum := false
	for i := range len(run) {
		c := run[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			hasAlnum = true
			break
		}
	}
	if !hasAlnum {
		return true
	}
	run = strings.Trim(run, "/-_")
	if strings.Count(run, "/") < 2 || strings.ContainsAny(run, "+=") {
		return false
	}
	for _, seg := range strings.Split(run, "/") {
		if !isWordSegment(seg) {
			return false
		}
	}
	return true
}

// isHexID reports whether seg is a hex identifier (a webhook id, a hash): 16 or
// more of [0-9a-f] with at least one digit and one letter.
func isHexID(seg string) bool {
	if len(seg) < 16 {
		return false
	}
	digit, letter := false, false
	for i := range len(seg) {
		switch c := seg[i]; {
		case c >= '0' && c <= '9':
			digit = true
		case c >= 'a' && c <= 'f':
			letter = true
		default:
			return false
		}
	}
	return digit && letter
}

func isWordSegment(seg string) bool {
	if seg == "" {
		return false
	}
	if len(seg) > 24 || isHexID(seg) {
		return false
	}
	for i := range len(seg) {
		c := seg[i]
		upperOK := i == 0 && c >= 'A' && c <= 'Z'
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' && !upperOK {
			return false
		}
	}
	return true
}

// nextScanPosition advances past a failed parse at i. Every position inside a
// whitespace run parses to the same key (skipKeyPrefix jumps to the run end),
// so after one failed attempt in the run the rest is skipped: linear, not
// quadratic.
func nextScanPosition(s string, i int) int {
	if i > 0 && isBlank(s[i]) && isBlank(s[i-1]) {
		return skipSpaces(s, i)
	}
	return i + 1
}

func isBlank(b byte) bool { return b == ' ' || b == '\t' }

var (
	// sensitiveWords match a whole word of the name (CI_KEY, apiKey, keys).
	sensitiveWords = map[string]bool{
		"TOKEN": true, "PASSWORD": true, "PASSWD": true, "PASS": true, "SECRET": true,
		"KEY": true, "PRIVATE": true, "CREDENTIAL": true, "AUTH": true, "JWT": true,
		"COOKIE": true, "SESSION": true, "CERT": true, "PASSPHRASE": true,
	}
	// sensitiveSuffixes match the end of a word, for glued names (SSHPASS,
	// DEPLOYKEY, NPMAUTH).
	sensitiveSuffixes = []string{"KEY", "PASS", "AUTH", "CERT", "SESSION", "COOKIE", "JWT"}
	// notSensitive are ordinary words that end in a sensitive suffix.
	notSensitive = map[string]bool{
		"MONKEY": true, "DONKEY": true, "TURKEY": true, "HOCKEY": true, "JOCKEY": true,
		"WHISKEY": true, "BYPASS": true, "COMPASS": true, "SURPASS": true,
		"TRESPASS": true, "ENCOMPASS": true, "OVERPASS": true, "UNDERPASS": true,
		"OBSESSION": true, "POSSESSION": true, "CONCERT": true,
	}
	// sensitiveParts match inside a word, for names written without
	// separators (GITLABTOKEN, apikey).
	sensitiveParts = []string{"TOKEN", "PASSWORD", "PASSWD", "SECRET", "CREDENTIAL", "PASSPHRASE", "PASSCODE", "APIKEY", "PRIVATEKEY", "PRIVKEY", "ACCESSKEY", "AUTHORIZATION", "SESSIONID", "SESSIONKEY"}
)

// isSensitiveVariable reports whether a variable name holds a credential. The
// name is split into words at non-alphanumerics and camel-case steps; trailing
// digits and a plural S are ignored. "keyring", "monkey" and "authorship" do
// not match but "API_KEY2", "apiKey", "k.KEY" and "SSHPASS" do.
func isSensitiveVariable(name string) bool {
	for _, word := range nameWords(name) {
		word = strings.TrimRight(strings.ToUpper(word), "0123456789")
		if isSensitiveWord(word) || isSensitiveWord(strings.TrimSuffix(word, "S")) {
			return true
		}
	}
	return false
}

func isSensitiveWord(word string) bool {
	if word == "" || notSensitive[word] {
		return false
	}
	if sensitiveWords[word] {
		return true
	}
	for _, part := range sensitiveParts {
		if strings.Contains(word, part) {
			return true
		}
	}
	for _, suffix := range sensitiveSuffixes {
		if strings.HasSuffix(word, suffix) {
			return true
		}
	}
	return false
}

func nameWords(name string) []string {
	var words []string
	start := 0
	flush := func(end int) {
		if end > start {
			words = append(words, name[start:end])
		}
	}
	isUpper := func(b byte) bool { return b >= 'A' && b <= 'Z' }
	isLower := func(b byte) bool { return b >= 'a' && b <= 'z' }
	for i := range len(name) {
		c := name[i]
		if !isUpper(c) && !isLower(c) && (c < '0' || c > '9') {
			flush(i)
			start = i + 1
			continue
		}
		if i > start && isUpper(c) && (isLower(name[i-1]) || isUpper(name[i-1]) && i+1 < len(name) && isLower(name[i+1])) {
			flush(i)
			start = i
		}
	}
	flush(len(name))
	return words
}

// nameRule says which names count as credentials. short adds the names that
// hold "pwd" or "pw" (#286), which only the run of shortNameSpans uses: what
// the passes hide without them stays as it is.
type nameRule bool

// sensitive is isSensitiveName under the rule.
func (short nameRule) sensitive(name string) bool {
	return isSensitiveName(name) || bool(short) && isShortName(name)
}

// isShortName reports whether "pwd" or "pw" is a whole word of the name (Pwd,
// db_pwd, PW, PWD, OLDPWD).
func isShortName(name string) bool {
	name = name[strings.LastIndexByte(name, '.')+1:]
	if name == "OLDPWD" {
		return true
	}
	for _, word := range nameWords(name) {
		word = strings.TrimRight(strings.ToUpper(word), "0123456789")
		if word = strings.TrimSuffix(word, "S"); word == "PW" || word == "PWD" {
			return true
		}
	}
	return false
}

// shortNameSpans returns what the passes hide of s when short names count too.
// The passes run again with them, so that pairs, blocks and tags know them, and
// the result can only add to what is hidden.
func shortNameSpans(s string) []span {
	if !hasShortWord(s) {
		return nil
	}
	s = strings.ReplaceAll(s, sentinel, " ")
	out, _, t := runPasses(s, sentinel, true, true, nil)
	found := t.sources(out)
	return slices.DeleteFunc(found, func(v span) bool { return isDirectory(s, v) })
}

func hasShortWord(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i]|0x20 == 'p' && s[i+1]|0x20 == 'w' {
			return true
		}
	}
	return false
}

// maxKeyPrefix bounds the look back from a value to its key.
const maxKeyPrefix = 32

// isWorkingDirectory reports whether name is that of the working directory and
// value a path: /x, C:\x, ~x or $x.
func isWorkingDirectory(name, value string) bool {
	if name != "PWD" && name != "OLDPWD" && name != "pwd" {
		return false
	}
	value = strings.TrimLeft(value, "\\\"'")
	if len(value) > 2 && value[1] == ':' && (value[2] == '\\' || value[2] == '/') {
		return true
	}
	return value != "" && strings.IndexByte("/~$", value[0]) >= 0
}

// isDirectory reports whether the value at v stands under the name of the
// working directory, outside a connection string, whose parts ";" separates.
func isDirectory(s string, v span) bool {
	before := strings.TrimRight(s[max(0, v.start-maxKeyPrefix):v.start], " \t:=\"'\\")
	n := len(before)
	for n > 0 && (isIdentifierByte(before[n-1]) || before[n-1] == '.') {
		n--
	}
	lead := strings.TrimRight(before[:n], " \t\"'\\")
	after := strings.TrimLeft(s[v.end:min(len(s), v.end+maxKeyPrefix)], "\"'\\")
	value := s[v.start:v.end]
	if (strings.HasSuffix(lead, ";") || strings.HasPrefix(after, ";")) && !isUpperReference(value) {
		return false
	}
	return isWorkingDirectory(before[n:], value)
}

// isUpperReference reports whether v is $NAME in upper case, which holds no
// value of its own.
func isUpperReference(v string) bool {
	name, ok := strings.CutPrefix(strings.Trim(v, "\\\"'"), "$")
	return ok && name != "" && strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZ_") == ""
}
