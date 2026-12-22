package prompt

import (
	"slices"
	"strings"
)

// Forms that every pass above misses (#292): a key in a Markdown code span, the
// strings of a JSON list, a value behind a YAML tag, a value written before its
// name (redact_older_pairs.go), a dotted key in a sentence and "ENV" inside
// quotes. Like the rules of redact_cli.go they read the text on their own and
// only collect spans, so they add to what is hidden and change nothing else. A
// scan stays linear: it looks a bounded distance, or remembers how far it got.
type olderScan struct {
	s, marker string
	rule      nameRule
	spans     []span
	// lineStart is where the line of the position looked at starts.
	lineStart int
	// spanEnd finds the next backtick or line end, lineEnd the next line end,
	// quoteAt and listQuote the next quote of one kind that no backslash
	// escapes, for the rules and for the walk of a list.
	spanEnd, lineEnd   searchCache
	quoteAt, listQuote [3]searchCache
	// bare is the last value without quotes, listDone the end of the last list
	// walked.
	bare     span
	listDone int
	before   pairScan
}

// maxKeyName bounds the look back from a separator to its key.
const maxKeyName = 256

const quoteKinds = "\"'`"

func olderSpans(s, marker string, rule nameRule) []span {
	o := &olderScan{s: s, marker: marker, rule: rule}
	cache := func(find func(string) int) searchCache { return searchCache{found: -2, find: find} }
	o.spanEnd = cache(func(r string) int { return strings.IndexAny(r, "`\n") })
	o.lineEnd = cache(func(r string) int { return strings.IndexByte(r, '\n') })
	for i := range o.quoteAt {
		q := quoteKinds[i]
		o.quoteAt[i] = cache(func(r string) int { return closerIn(r, q) })
		o.listQuote[i] = o.quoteAt[i]
	}
	for i := range len(s) {
		o.look(i)
	}
	return o.spans
}

func (o *olderScan) look(i int) {
	switch o.s[i] {
	case '\n':
		o.lineStart = i + 1
	case '`':
		o.codeSpan(i)
	case '[':
		o.list(i)
	case '!', '&':
		o.tag(i)
	case ':':
		o.dotted(i)
		o.valueBeforeName(i)
	case '=':
		o.valueBeforeName(i)
	case '"', '\'':
		o.quotedEnv(i)
	}
}

// shortSpans returns what all rules hide of s when short names count too.
func shortSpans(s string) []span { return append(shortNameSpans(s), shortOlderSpans(s)...) }

// shortOlderSpans returns what these rules hide of s when short names (pwd)
// count too. Each span is judged as a directory on its own: joined to the mask
// of a password behind it, the two would be dropped together.
func shortOlderSpans(s string) []span {
	if !hasShortWord(s) {
		return nil
	}
	s = strings.ReplaceAll(s, sentinel, " ")
	found := olderSpans(s, sentinel, true)
	return slices.DeleteFunc(found, func(v span) bool { return isDirectory(s, v) })
}

// add records s[start:end] unless it is empty or already a marker.
func (o *olderScan) add(start, end int) {
	if end <= start || o.s[start:end] == o.marker || o.s[start:end] == maskToken {
		return
	}
	o.spans = append(o.spans, span{start, end})
}

// closerIn returns where the first q without a backslash of its own stands in r,
// or the line ends; -1 when neither does.
func closerIn(r string, q byte) int {
	run := 0
	for i := range len(r) {
		switch r[i] {
		case '\\':
			run++
			continue
		case '\n':
			return i
		case q:
			if run%2 == 0 {
				return i
			}
		}
		run = 0
	}
	return -1
}

// value masks the value at pos, which ends at limit at the latest: the inside
// of a quoted string, to the end of the line when it is cut there, or a bare
// word that is not code. walrus says that a field access is code here.
func (o *olderScan) value(pos, limit int, walrus bool) {
	if pos >= limit {
		return
	}
	if q := strings.IndexByte(quoteKinds, o.s[pos]); q >= 0 {
		o.inside(pos, limit, o.quoteAt[q].next(o.s, pos+1))
		return
	}
	o.bareValue(pos, limit, walrus)
}

// inside masks the string that opens at pos; end is where it closes, or -1.
func (o *olderScan) inside(pos, limit, end int) {
	if end < 0 || end > limit {
		end = limit
	}
	o.add(pos+1, pos+1+len(strings.TrimRight(o.s[pos+1:end], "\r")))
}

func (o *olderScan) bareValue(pos, limit int, walrus bool) {
	s := o.s
	if pos >= o.bare.start && pos < o.bare.end {
		o.add(pos, min(o.bare.end, limit)) // inside the value of an earlier key
		return
	}
	if rest, ok := o.pastMarkers(pos, limit); ok {
		o.add(pos, credentialValueEnd(s[:limit], rest)) // text glued to a marker
		return
	}
	end := credentialValueEnd(s[:limit], pos)
	o.bare = span{pos, end}
	if end > pos && isLiteralValue(s[:limit], pos, end, walrus) {
		o.add(pos, end)
	}
}

// pastMarkers returns where the markers at pos end, when there are any.
func (o *olderScan) pastMarkers(pos, limit int) (int, bool) {
	start := pos
	for _, mark := range [...]string{o.marker, maskToken} {
		for strings.HasPrefix(o.s[pos:limit], mark) {
			pos += len(mark)
		}
	}
	return pos, pos > start && pos < limit && !isCredentialBoundary(o.s[pos])
}

// codeSpan looks at the key directly after the backtick at i, as in
// `DB_PASSWORD=x`. The value ends at the closing backtick at the latest.
func (o *olderScan) codeSpan(i int) {
	s := o.s
	if i+1 >= len(s) || isBlank(s[i+1]) {
		return
	}
	end := o.spanEnd.next(s, i+1)
	if end < 0 {
		end = len(s)
	}
	k, ok := parseCredentialKey(s[i+1:end], 0)
	if !ok || !o.rule.sensitive(k.name) || isReadableSpanKey(s[:end], k, i+1) {
		return
	}
	o.value(i+1+k.valueStart, end, k.walrus)
}

// keyBefore returns the key that ends before the separator at sep and where it
// starts, its quote included. It looks back at most maxKeyName.
func keyBefore(s string, sep int) (name string, start int, quoted, ok bool) {
	j := sep
	for j > 0 && isBlank(s[j-1]) {
		j--
	}
	if j == 0 {
		return "", 0, false, false
	}
	low := max(0, j-maxKeyName)
	if q := s[j-1]; isQuote(q) {
		return quotedKeyBefore(s, j-1, low)
	}
	k := j
	for k > low && (isIdentifierByte(s[k-1]) || s[k-1] == '.') {
		k--
	}
	if k > 0 && !isCredentialBoundary(s[k-1]) && s[k-1] != '+' {
		return "", 0, false, false
	}
	for k < j && s[k] == '-' {
		k++
	}
	return s[k:j], k, false, k < j
}

// quotedKeyBefore is keyBefore for a key whose closing quote is at end.
func quotedKeyBefore(s string, end, low int) (name string, start int, quoted, ok bool) {
	for k := end - 1; k >= low && s[k] != '\n'; k-- {
		if s[k] == s[end] {
			return s[k+1 : end], k, true, true
		}
	}
	return "", 0, false, false
}

// dotted masks the value of "db.password: x" wherever it stands. A field of
// self and its like, and a type name after it, are code.
func (o *olderScan) dotted(colon int) {
	s := o.s
	if colon+1 >= len(s) || !isBlank(s[colon+1]) || colon == 0 || !isIdentifierByte(s[colon-1]) {
		return
	}
	name, _, _, ok := keyBefore(s, colon)
	name = strings.TrimRight(name, ".")
	if !ok || !isPropertyName(name) || !o.rule.sensitive(name) {
		return
	}
	pos := skipSpaces(s, colon+1)
	if pos < len(s) && s[pos] != '=' && s[pos] != ':' && !isTypeName(s[pos:min(len(s), pos+maxTypeName)]) {
		o.value(pos, len(s), true)
	}
}

// isPropertyName reports whether name is that of a property: dotted, lower
// case, not a field of self or this.
func isPropertyName(name string) bool {
	first, _, dotted := strings.Cut(name, ".")
	if !dotted || name != strings.ToLower(name) {
		return false
	}
	switch first {
	case "", "self", "this", "cls", "me", "it", "args", "opts", "cfg", "conf", "config":
		return false
	}
	return true
}

const maxTypeName = 16

// isTypeName reports whether v starts with a type of a declaration.
func isTypeName(v string) bool {
	n := 0
	for n < len(v) && isIdentifierByte(v[n]) {
		n++
	}
	switch v[:n] {
	case "str", "string", "String", "int", "bool", "bytes", "float", "number", "boolean", "any", "Any", "Optional", "SecretStr":
		return true
	}
	return false
}

// tag masks the value behind a YAML tag, as in "password: !!str x". A block
// scalar behind the tag is left to the variable pass.
func (o *olderScan) tag(i int) {
	s := o.s
	j := i
	for j > 0 && isBlank(s[j-1]) {
		j--
	}
	if j == 0 || s[j-1] != ':' {
		return
	}
	name, _, _, ok := keyBefore(s, j-1)
	if !ok || !o.rule.sensitive(name) {
		return
	}
	pos := i
	for n := 0; n < 2 && pos < len(s) && (s[pos] == '!' || s[pos] == '&'); n++ {
		end, short := headerTagEnd(s, pos)
		if !short || strings.ContainsAny(s[pos:end], quoteKinds+"\\") {
			return // code, or the end of a string
		}
		pos = skipSpaces(s, end)
	}
	if pos < len(s) && (strings.IndexByte("|>[{#\r\n", s[pos]) < 0 || strings.HasPrefix(s[pos:], maskToken)) {
		o.value(pos, len(s), false)
	}
}

// quotedEnv masks the value of "ENV DB_PASS x" inside quotes.
func (o *olderScan) quotedEnv(i int) {
	s := o.s
	if !strings.HasPrefix(s[i+1:], "ENV ") {
		return
	}
	head := s[i+1 : min(len(s), i+1+maxPairName)]
	nameEnd, ok := dockerEnvName(head, 0, o.rule)
	if !ok {
		return
	}
	start := skipSpaces(s, i+1+nameEnd)
	var end int
	if escapedAt(s, i) {
		// The closing quote is escaped too: the next one ends the text.
		if end = strings.IndexByte(s[start:], s[i]); end < 0 {
			end = len(s) - start
		}
		end = lineEndAt(s[:start+end], start)
	} else {
		end = o.quoteAt[strings.IndexByte(quoteKinds, s[i])].next(s, i+1)
		if end < 0 {
			end = len(s)
		}
	}
	if end <= start || s[start] == '=' {
		return
	}
	v := strings.TrimRight(s[start:end], " \t\r\\")
	if len(v) >= 2 && isQuote(v[0]) && v[len(v)-1] == v[0] {
		o.add(start+1, start+len(v)-1)
		return
	}
	o.add(start, start+len(v))
}
