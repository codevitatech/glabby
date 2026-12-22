package prompt

import (
	"strconv"
	"strings"
)

// JSON inside a JSON string writes a quote as backslashes and '"': one deep as
// \", two deep as \\\", three deep as seven backslashes (#278). The number of
// backslashes is the depth of the quote. Other numbers are judged the same way,
// since an unsure value is masked. Every scan here starts at a backslash or a
// quote and stops at the next one, or ends in a mask that is jumped over, so
// the pass stays linear.

// sameDepth reports whether a quote after run backslashes closes a string that
// a quote of depth d opened. Each literal backslash in front of the closing
// quote adds 2d+2 backslashes to it; a deeper quote does not fit.
func sameDepth(run, d int) bool { return run%(2*d+2) == d }

// backslashes returns the number of backslashes at i.
func backslashes(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == '\\' {
		n++
	}
	return n
}

// closingQuote finds the quote of depth d that closes the string starting at
// from, on the same line. It returns where that quote's d backslashes start,
// or else the end of the line.
func closingQuote(s string, from, d int) (int, bool) {
	run := 0
	for i := from; i < len(s); i++ {
		switch s[i] {
		case '\\':
			run++
			continue
		case '"':
			if sameDepth(run, d) {
				return i - d, true
			}
		case '\n':
			return trimCR(s, from, i), false
		}
		run = 0
	}
	return trimCR(s, from, len(s)), false
}

func trimCR(s string, from, end int) int {
	if end > from && s[end-1] == '\r' {
		return end - 1
	}
	return end
}

// escapedKey is a "key": between quotes of depth d.
type escapedKey struct {
	start      int // the first byte of the name
	name       string
	d          int
	valueStart int
}

// stepEscaped handles the backslashes at i: a key of escaped JSON and its
// value, or nothing, and then the whole run is skipped.
func (m *extraMasker) stepEscaped(i int) int {
	s := m.s
	n := backslashes(s, i)
	if i+n >= len(s) || s[i+n] != '"' {
		return i + n
	}
	k, ok := parseEscapedKey(s, i+n+1, n)
	if !ok {
		return i + n + 1
	}
	// A ":" in a name makes keys out of text that may hold other keys, so the
	// scan goes on into their values.
	if strings.Contains(k.name, ":") {
		m.colonValue(k)
		return i + n + 1
	}
	if next, ok := m.escapedValue(k); ok {
		return next
	}
	return i + n + 1
}

func (m *extraMasker) colonValue(k escapedKey) {
	if k.valueStart < m.colonDone {
		return // the mask of an earlier such name reaches here
	}
	if next, ok := m.escapedValue(k); ok {
		m.colonDone = next
	}
}

// parseEscapedKey reads `name\":` from start; open is the number of backslashes
// before the opening quote.
func parseEscapedKey(s string, start, open int) (escapedKey, bool) {
	end := start
	// A name holds no "=", "?" or "&": such text is an assignment or a URL
	// inside a string, not a key. A ":" is part of names like "Smtp:Password".
	for end < len(s) && strings.IndexByte("\\\"\n=?&", s[end]) < 0 {
		end++
	}
	d := backslashes(s, end)
	q := end + d
	if end == start || d == 0 || q >= len(s) || s[q] != '"' || !sameDepth(open, d) {
		return escapedKey{}, false
	}
	colon := skipWrittenBlanks(s, q+1)
	if colon >= len(s) || s[colon] != ':' {
		return escapedKey{}, false
	}
	return escapedKey{start: start, name: s[start:end], d: d, valueStart: skipWrittenBlanks(s, colon+1)}, true
}

// skipWrittenBlanks skips spaces, tabs and the written out \n, \r and \t of
// pretty printed JSON inside a string.
func skipWrittenBlanks(s string, i int) int {
	for i < len(s) {
		if s[i] == ' ' || s[i] == '\t' {
			i++
			continue
		}
		n := backslashes(s, i)
		if n == 0 || i+n >= len(s) || !strings.ContainsRune("nrt", rune(s[i+n])) {
			return i
		}
		i += n + 1
	}
	return i
}

// escapedValue masks the value of a sensitive key, arms the name/value pair,
// or opens the block of the expanded variable form written on one line.
func (m *extraMasker) escapedValue(k escapedKey) (int, bool) {
	s := m.s
	armed := false // the key stands inside a pair that an earlier name armed
	if strings.EqualFold(k.name, "name") || strings.EqualFold(k.name, "key") {
		armed = !m.pairUsed && m.inPair(credKey{start: k.start})
		m.armEscapedPair(k)
	}
	isValue := strings.EqualFold(k.name, "value")
	paired := isValue && m.inPair(credKey{start: k.start})
	nested := isValue && m.inNest(k.start)
	if paired && k.d == m.pairDepth {
		m.pairUsed = true
	}
	if !paired && !nested && !m.rule.sensitive(k.name) {
		return 0, false
	}
	if k.valueStart >= len(s) {
		return 0, false
	}
	switch s[k.valueStart] {
	case '{':
		m.openNest(k.start, k.valueStart)
		return 0, false
	case '[':
		return m.maskList(k)
	}
	start, end, unsure := escapedSpan(s, k.valueStart, k.d)
	if !paired && !nested && !armed && isPlainEscaped(s, k, start, end) {
		return 0, false
	}
	if unsure && start >= m.looked {
		// 'x', (x) or "Bearer x": everything up to the next quote of this depth
		// goes. The scan goes on behind the word, so a key in there keeps its
		// own mask.
		m.looked, _ = closingQuote(s, start, k.d)
		m.add(start, m.looked)
	}
	return m.maskSpan(start, end)
}

// isPlainEscaped reports whether the value at [start, end) of a bare "key" is a
// harmless string between two quotes of the key's depth.
func isPlainEscaped(s string, k escapedKey, start, end int) bool {
	return start == k.valueStart+k.d+1 && backslashes(s, end) == k.d &&
		end+k.d < len(s) && s[end+k.d] == '"' && isPlainKeyValue(k.name, s[start:end]) &&
		!isQualifiedKey(s, k.start)
}

// maskList masks a list up to the bracket that matches its first one. The scan
// goes on behind the first "]", as the lists in it may hold keys.
func (m *extraMasker) maskList(k escapedKey) (int, bool) {
	s := m.s
	if rest, ok := strings.CutPrefix(s[k.valueStart:], maskToken); ok {
		m.maskGlued(k, rest) // not a list: the marker
		return 0, false
	}
	start := k.valueStart + 1
	if start >= m.looked {
		m.looked = arrayEnd(s, start, k.d, true)
		m.add(start, m.looked)
	}
	return m.maskSpan(start, arrayEnd(s, start, k.d, false))
}

// maskGlued masks a marker with text glued to it, rest, up to the next quote
// of the key's depth. Several markers in a row count as one.
func (m *extraMasker) maskGlued(k escapedKey, rest string) {
	for strings.HasPrefix(rest, maskToken) {
		rest = rest[len(maskToken):]
	}
	if !isGlued(rest) {
		return
	}
	// Not m.looked: a mask of this depth must not stand in for the longer one
	// of a deeper quote that follows.
	if start := len(m.s) - len(rest); start >= m.glued {
		m.glued, _ = closingQuote(m.s, start, k.d)
		m.add(k.valueStart, m.glued)
	}
}

// isGlued reports whether the value goes on in rest, the text after a marker. It
// ends at a blank, a bracket or a quote, and at other punctuation only when
// one of these, or the backslash of an escaped quote, follows it.
func isGlued(rest string) bool {
	n := backslashes(rest, 0)
	if rest == "" || strings.IndexByte(" \t\r\n\"}]", rest[0]) >= 0 || n > 0 && n < len(rest) && rest[n] == '"' {
		return false
	}
	if !isCredentialBoundary(rest[0]) {
		return true
	}
	return len(rest) > 1 && strings.IndexByte(" \t\r\n\"}]\\", rest[1]) < 0
}

// maskSpan adds s[start:end) and returns where the scan goes on.
func (m *extraMasker) maskSpan(start, end int) (int, bool) {
	return end, m.add(start, end)
}

// escapedSpan returns the span of the value at pos of a key of depth d: the
// inside of a quoted string, or a bare word. unsure reports a bare value that
// is neither a number nor a constant, and so may go on after the word.
func escapedSpan(s string, pos, d int) (start, end int, unsure bool) {
	n := backslashes(s, pos)
	if pos+n < len(s) && s[pos+n] == '"' {
		if n != 0 && !sameDepth(n, d) {
			// Mixed depths: unsure, so everything up to a quote of depth d goes.
			end, _ := closingQuote(s, pos+n+1, d)
			return pos, end, false
		}
		start := pos + n + 1
		if n == 0 {
			end, _ := closingQuote(s, start, 0)
			return start, end, false
		}
		end, _ := closingQuote(s, start, d)
		return start, end, false
	}
	end = bareEnd(s, pos)
	word := s[pos:end]
	if i := strings.IndexByte(word, '\\'); i >= 0 {
		word = word[:i]
	}
	switch word {
	case "true", "false", "nil", "null", "None", "True", "False", "~":
		return pos, pos, false
	}
	if strings.HasSuffix(word, ":") || strings.HasSuffix(word, "=") {
		// The value is itself a key, so the secret follows it.
		return pos, trimCR(s, pos, lineEndAt(s, pos)), false
	}
	_, err := strconv.ParseFloat(word, 64)
	return pos, end, err != nil
}

// bareEnd ends a value without quotes at a separator or before an escaped quote.
func bareEnd(s string, pos int) int {
	for pos < len(s) {
		if n := backslashes(s, pos); n > 0 {
			if pos+n < len(s) && s[pos+n] == '"' {
				return pos
			}
			pos += n
			continue
		}
		if isCredentialBoundary(s[pos]) {
			return pos
		}
		pos++
	}
	return pos
}

// arrayEnd returns the "]" that closes the list starting at pos, or the end of
// the line; a bracket inside a string of depth d does not count. With nested
// false the first "]" closes it.
func arrayEnd(s string, pos, d int, nested bool) int {
	run, open, inString := 0, 0, false
	for i := pos; i < len(s); i++ {
		switch s[i] {
		case '\\':
			run++
			continue
		case '"':
			inString = inString != sameDepth(run, d)
		case '\n':
			return trimCR(s, pos, i)
		default:
			if !inString {
				if open += bracketStep(s[i]); open < 0 || !nested && s[i] == ']' {
					return i
				}
			}
		}
		run = 0
	}
	return trimCR(s, pos, len(s))
}

// bracketStep is how c changes the depth of nested lists.
func bracketStep(c byte) int {
	switch c {
	case '[':
		return 1
	case ']':
		return -1
	}
	return 0
}

// armEscapedPair arms the name/value pair from `name\":\"DB_PASSWORD\"`. A
// name deeper than the armed one is inside a string of the same entry, so it
// never ends the pair.
func (m *extraMasker) armEscapedPair(k escapedKey) {
	armed := m.pair.end != 0 && k.start < m.pair.end
	end, ok := sensitiveEscapedName(m.s, k, m.rule)
	if !ok {
		if !armed || m.endsPair(k) {
			m.pair = namePair{}
		}
		return
	}
	lineEnd := m.lineEnd(0, end)
	col, depth := m.col(k.start), k.d
	if armed && depth > m.pairDepth {
		col, depth = min(col, m.pair.col), m.pairDepth
	}
	m.pair = namePair{col: col, lineEnd: lineEnd, end: m.lineEnd(1, lineEnd+1)}
	m.pairDepth, m.pairUsed = depth, false
}

// endsPair reports whether a harmless name or key ends the armed pair: at its
// depth, a "name", or either once the pair's value has been seen (the next
// entry of a list). A "key" before the value is a sibling of the name.
func (m *extraMasker) endsPair(k escapedKey) bool {
	return k.d == m.pairDepth && (m.pairUsed || strings.EqualFold(k.name, "name"))
}

// sensitiveEscapedName returns the end of the quoted value of a name key when
// it names a secret.
func sensitiveEscapedName(s string, k escapedKey, rule nameRule) (int, bool) {
	start := k.valueStart + k.d + 1
	if start > len(s) || backslashes(s, k.valueStart) != k.d || s[start-1] != '"' {
		return 0, false
	}
	limit := min(len(s), start+maxPairName)
	end, ok := closingQuote(s[:limit], start, k.d)
	return end, ok && s[start:end] != maskToken && rule.sensitive(s[start:end])
}
