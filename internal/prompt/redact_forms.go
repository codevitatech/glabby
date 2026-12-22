package prompt

import (
	"regexp"
	"strings"
)

// The scanners in this file mask the forms of #266 to #269. Each one makes a
// single left-to-right pass: the work done at a position is bounded by the
// distance to the next candidate, or cached and reused, so a hostile input
// (a megabyte of "://", "@", "<" or "-----BEGIN") cannot make them quadratic.

var (
	privateKeyBegin = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY[A-Z ]*-----`)
	privateKeyEnd   = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY[A-Z ]*-----`)
)

// redactPrivateKeys masks every private key block from its BEGIN line through
// the matching END line. A block that is cut off (a truncated diff or log, a
// missing END) is masked through its last body line: base64 lines, armor
// headers ("Comment: x") and blank lines, each with an optional diff prefix.
func redactPrivateKeys(s string, total int, marker string, t *tracker) (string, int) {
	headers := privateKeyBegin.FindAllStringIndex(s, -1)
	if len(headers) == 0 {
		return s, total
	}
	var out strings.Builder
	last := 0
	for _, h := range headers {
		if h[0] < last {
			continue // inside a block that was already masked
		}
		end := privateKeyBlockEnd(s, h[1])
		out.WriteString(s[last:h[0]])
		out.WriteString(marker)
		t.replaced(h[0], end, len(marker))
		last = end
		total++
	}
	out.WriteString(s[last:])
	return out.String(), total
}

// privateKeyBlockEnd returns where the block whose BEGIN marker ends at pos
// stops.
func privateKeyBlockEnd(s string, pos int) int {
	// The rest of the BEGIN line belongs to the block: a JSON string holds the
	// whole key on one line.
	lineEnd := lineEndAt(s, pos)
	if loc := privateKeyEnd.FindStringIndex(s[pos:lineEnd]); loc != nil {
		return pos + loc[1]
	}
	end := lineEnd
	for end < len(s) {
		next := lineEndAt(s, end+1)
		line := s[end+1 : next]
		if loc := privateKeyEnd.FindStringIndex(line); loc != nil {
			return end + 1 + loc[1]
		}
		if !isKeyBodyLine(line) {
			return end
		}
		end = next
	}
	return len(s)
}

// lineEndAt returns the index of the newline that ends the line holding from,
// or len(s).
func lineEndAt(s string, from int) int {
	if from >= len(s) {
		return len(s)
	}
	if i := strings.IndexByte(s[from:], '\n'); i >= 0 {
		return from + i
	}
	return len(s)
}

func isKeyBodyLine(line string) bool {
	line = strings.TrimSpace(line)
	if line != "" && (line[0] == '+' || line[0] == '-') {
		line = strings.TrimSpace(line[1:])
	}
	line = unquoteKeyLine(line)
	if line == "" {
		return true
	}
	if i := strings.Index(line, ": "); i > 0 && isHeaderName(line[:i]) {
		return true
	}
	for i := range len(line) {
		c := line[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=' {
			continue
		}
		return false
	}
	return true
}

// unquoteKeyLine strips the source-code dress of a key line: a Go string
// concatenation ("MIIE...\n" +), a list element or a JSON string. Only
// characters around the base64 go, so the check of the body stays strict.
func unquoteKeyLine(line string) string {
	line = strings.TrimRight(line, " \t+,")
	if line != "" && isQuote(line[0]) {
		line = line[1:]
		if line != "" && isQuote(line[len(line)-1]) {
			line = line[:len(line)-1]
		} else if i := strings.IndexAny(line, "\"'`"); i >= 0 {
			line = line[:i]
		}
	}
	line = strings.TrimSuffix(line, `\r\n`)
	line = strings.TrimSuffix(line, `\n`)
	return strings.TrimSpace(line)
}

// isHeaderName matches armor and PEM header names (Comment, Proc-Type, DEK-Info).
func isHeaderName(name string) bool {
	for i := range len(name) {
		c := name[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// userinfoScanner finds credentials in the userinfo of URLs. The caches keep it
// linear: next '@' and next token end are searched forward only.
type userinfoScanner struct {
	s       string
	at, tok searchCache
	// extended memoises, per "@", the last "@" of the authority after it, so
	// many "://" that find the same far "@" scan its host once.
	extendedFrom, extendedTo int
}

// searchCache remembers the first match at or after from, for from values that
// never decrease.
type searchCache struct {
	from, found int // found: index of the match, -1 none, -2 empty cache
	find        func(s string) int
}

func (c *searchCache) next(s string, from int) int {
	if c.found != -2 && from >= c.from && (c.found == -1 || from <= c.found) {
		return c.found
	}
	c.from = from
	if i := c.find(s[from:]); i >= 0 {
		c.found = from + i
	} else {
		c.found = -1
	}
	return c.found
}

// redactURLUserinfo masks "user:password" (the user may be empty) in
// "scheme://user:password@host" together with the "@". The password may hold "/", "?", "#" and "@":
// the end of the userinfo is the last "@" of the authority, else the first "@"
// of the same token when the text before it is "user:password" and not
// "host:port".
func redactURLUserinfo(s string, total int, marker string, t *tracker) (string, int) {
	if !strings.Contains(s, "://") {
		return s, total
	}
	sc := userinfoScanner{
		s:   s,
		at:  searchCache{found: -2, find: func(r string) int { return strings.IndexByte(r, '@') }},
		tok: searchCache{found: -2, find: func(r string) int { return strings.IndexAny(r, " \t\r\n\"'`<>") }},
	}
	var out strings.Builder
	last := 0
	for p := 0; p < len(s); {
		k := strings.Index(s[p:], "://")
		if k < 0 {
			break
		}
		start := p + k + 3
		p = start
		atPos, ok := sc.userinfoEnd(start)
		if !ok {
			continue
		}
		out.WriteString(s[last:start])
		out.WriteString(marker)
		t.replaced(start, atPos+1, len(marker))
		last = atPos + 1 // the marker stands for "user:password@", as before
		total++
		p = last
	}
	if last == 0 {
		return s, total
	}
	out.WriteString(s[last:])
	return out.String(), total
}

// userinfoEnd returns the "@" that ends the credentials starting at start.
func (sc *userinfoScanner) userinfoEnd(start int) (int, bool) {
	s := sc.s
	if start >= len(s) || s[start] == '[' {
		return 0, false
	}
	authEnd := authorityEnd(s, start)
	atPos := -1
	if i := strings.LastIndexByte(s[start:authEnd], '@'); i >= 0 {
		atPos = start + i
	} else if at := sc.at.next(s, authEnd); at >= 0 {
		if tok := sc.tok.next(s, authEnd); tok == -1 || at < tok {
			atPos = at
		}
	}
	if atPos < 0 {
		return 0, false
	}
	colon := strings.IndexByte(s[start:atPos], ':')
	if colon < 0 || colon == atPos-start-1 || strings.ContainsAny(s[start:start+colon], "/?#") {
		return 0, false
	}
	if s[start+colon+1:atPos] == maskToken {
		return 0, false
	}
	// A password with "@" and "/" ends at the last "@" before the path:
	// user:ab/cd@ef@host/x.
	atPos = sc.extend(atPos)
	if authEnd < atPos && isPort(s[start+colon+1:authEnd]) {
		return 0, false // host:port/path@x, not user:password
	}
	return atPos, true
}

// extend returns the last "@" of the authority that follows the "@" at atPos,
// or atPos. The answer is memoised for the last atPos asked.
func (sc *userinfoScanner) extend(atPos int) int {
	if sc.extendedTo != 0 && sc.extendedFrom == atPos {
		return sc.extendedTo
	}
	to := atPos
	end := authorityEnd(sc.s, atPos+1)
	if i := strings.LastIndexByte(sc.s[atPos+1:end], '@'); i >= 0 {
		to = atPos + 1 + i
	}
	sc.extendedFrom, sc.extendedTo = atPos, to
	return to
}

// authorityEnd returns where the authority that starts at from stops.
func authorityEnd(s string, from int) int {
	for from < len(s) && !isAuthorityEnd(s[from]) {
		from++
	}
	return from
}

func isAuthorityEnd(b byte) bool {
	switch b {
	case '/', '?', '#', ' ', '\t', '\r', '\n', '"', '\'', '`', '<', '>':
		return true
	}
	return false
}

func isPort(v string) bool {
	if v == "" {
		return false
	}
	for i := range len(v) {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return true
}

// redactBasicAuthFlags masks the password of "-u USER:PASS" and
// "--user USER:PASS" on the lines of an HTTP command (curl, wget, httpie), and
// on the continuation lines of one. Elsewhere "-u 1000:1000" is a docker user.
func redactBasicAuthFlags(s string, total int, marker string, t *tracker) (string, int) {
	if !strings.Contains(s, "-u") && !strings.Contains(s, "--user") {
		return s, total
	}
	var out strings.Builder
	last := 0
	httpContext := false
	for pos := 0; pos < len(s); {
		end := lineEndAt(s, pos)
		line := s[pos:end]
		httpContext = hasHTTPCommand(line) || httpContext && continuesLine(s[:pos])
		if httpContext {
			for _, v := range flagPasswords(line) {
				out.WriteString(s[last : pos+v[0]])
				out.WriteString(marker)
				t.replaced(pos+v[0], pos+v[1], len(marker))
				last = pos + v[1]
				total++
			}
		}
		pos = end + 1
	}
	if last == 0 {
		return s, total
	}
	out.WriteString(s[last:])
	return out.String(), total
}

// hasHTTPCommand reports whether a word of line is the command curl, wget or
// httpie (http, https), not a URL or a path that merely contains the name.
func hasHTTPCommand(line string) bool {
	for _, word := range strings.Fields(line) {
		if strings.Contains(word, "://") {
			continue
		}
		word = strings.Trim(word, "+\"'`(;|&$")
		if i := strings.LastIndexByte(word, '/'); i >= 0 {
			word = word[i+1:]
		}
		switch word {
		case "curl", "wget", "http", "https":
			return true
		}
	}
	return false
}

// continuesLine reports whether the text before a line ends in a backslash
// continuation.
func continuesLine(before string) bool {
	before = strings.TrimSuffix(before, "\n")
	before = strings.TrimSuffix(before, "\r")
	return strings.HasSuffix(before, "\\")
}

// flagPasswords returns the [start, end) of the password in each -u/--user flag
// of line.
func flagPasswords(line string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(line); i++ {
		if line[i] != '-' || i > 0 && line[i-1] != ' ' && line[i-1] != '\t' {
			continue
		}
		valueStart, valueEnd, ok := flagValue(line, i)
		if !ok {
			continue
		}
		i = valueEnd
		colon := strings.IndexByte(line[valueStart:valueEnd], ':')
		if colon < 0 || valueStart+colon+1 >= valueEnd {
			continue
		}
		user, pass := line[valueStart:valueStart+colon], line[valueStart+colon+1:valueEnd]
		if pass == maskToken || isDigits(user) && isDigits(pass) {
			continue // already masked, or a numeric uid:gid
		}
		spans = append(spans, [2]int{valueStart + colon + 1, valueEnd})
	}
	return spans
}

func isDigits(v string) bool {
	if v == "" {
		return false
	}
	for i := range len(v) {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return true
}

// flagValue parses "-u VALUE", "-uVALUE", "--user VALUE" or "--user=VALUE" at
// the dash at i and returns the [start, end) of VALUE without its quotes.
func flagValue(line string, i int) (start, end int, ok bool) {
	j := i + 1
	glued := false
	switch {
	case strings.HasPrefix(line[j:], "-user"):
		j += len("-user")
	case strings.HasPrefix(line[j:], "u"):
		j++
		glued = j < len(line) && line[j] != ' ' && line[j] != '\t' && line[j] != '='
	default:
		return 0, 0, false
	}
	if j >= len(line) || !glued && line[j] != ' ' && line[j] != '\t' && line[j] != '=' {
		return 0, 0, false
	}
	start = j
	if !glued {
		start = skipSpaces(line, j+1)
	}
	if start >= len(line) {
		return 0, 0, false
	}
	stop := func(b byte) bool { return b == ' ' || b == '\t' || b == '\r' }
	if isQuote(line[start]) {
		quote := line[start]
		start++
		stop = func(b byte) bool { return b == quote }
	}
	end = start
	for end < len(line) && !stop(line[end]) {
		end++
	}
	if glued && strings.ContainsAny(line[start:end], "=/") {
		return 0, 0, false // -url=http://a:b is not a credential
	}
	return start, end, true
}
