package prompt

import "strings"

// extraMasker is the pass for escaped JSON and GitLab's expanded variables. It
// reads the text the variable pass reads and only collects spans to mask. It
// has its own state: the embedded variableMasker is its own instance, used for
// its column, line and name/value pair helpers, never to write.
type extraMasker struct {
	variableMasker
	nest nestBlock
	// sided is the block that lines of the other side of a diff do not end,
	// kept beside nest so that it only adds to what nest hides.
	sided nestBlock
	spans []span
	// Longer masks than the scan jumps over are searched for once each, past
	// the last one: looked for bare values and lists, colonDone for names with
	// ":", quotedDone for the insides of quoted keys.
	looked, colonDone, quotedDone int
	// glued is like looked, for a marker with text glued to it.
	glued int
	// pairDepth is the quote depth of the armed name of escaped JSON, and
	// pairUsed reports that a value of that depth has followed it.
	pairDepth int
	pairUsed  bool
	// Caches for one line: the ends of a parent's and of a value's line, and
	// the next " #" and "\t#" comment.
	parentLine, valueLine searchCache
	comments              [2]searchCache
	// bodyDone is the line end, plus one, whose deeper lines were already
	// looked at: [0] strictly deeper, [1] with a list at the key's column.
	bodyDone [2]int
	// head and tail find the first line of a body and the lines after it.
	head, tail lineCache
	body       maskedBody
	// trimmed ends an unquoted value: start is where its text ends, end where
	// the blanks after it end.
	trimmed span
	// skip is a masked block that the scan jumps over.
	skip span
	// quoted looks at plain keys inside quoted text.
	quoted quotedScan
	// lineStart, stamp, upto and tabs count the column of a key incrementally.
	lineStart, stamp, upto, tabs int
}

func newExtraMasker(s, marker string, rule nameRule) *extraMasker {
	cache := func(find func(string) int) searchCache { return searchCache{found: -2, find: find} }
	newline := func(r string) int { return strings.IndexByte(r, '\n') }
	m := &extraMasker{
		variableMasker: variableMasker{s: s, marker: marker, rule: rule, dash: cache(func(r string) int { return strings.IndexByte(r, '-') })},
		parentLine:     cache(newline),
		valueLine:      cache(newline),
		comments: [2]searchCache{
			cache(func(r string) int { return strings.Index(r, " #") }),
			cache(func(r string) int { return strings.Index(r, "\t#") }),
		},
	}
	for i := range m.lineEnds {
		m.lineEnds[i] = cache(newline)
	}
	return m
}

// extraSpans returns what the new rules hide in s. old are the replacements the
// variable pass made in s.
func extraSpans(s, marker string, old []edit, rule nameRule) []span {
	m := newExtraMasker(s, marker, rule)
	for _, e := range old {
		m.pastEscapedQuote(e.span)
	}
	for i := 0; i < len(s); {
		if i >= m.skip.start && i < m.skip.end {
			i = m.skip.end
			continue
		}
		i = m.scan(i)
	}
	found := append(append(m.quoted.spans(m.spans), cliSpans(s, marker)...), tableSpans(s, marker)...)
	if rule {
		return found // shortOlderSpans looks with the short names
	}
	return append(found, olderSpans(s, marker, rule)...)
}

// scan looks at position i and returns the next position to look at.
func (m *extraMasker) scan(i int) int {
	s := m.s
	if s[i] == '\\' {
		return m.stepEscaped(i)
	}
	k, ok := parseCredentialKey(s, i)
	if !ok {
		if parent, ok := parseDottedParent(s, i); ok {
			m.openParent(parent)
		}
		return nextScanPosition(s, i)
	}
	m.openParent(k)
	if k.quoted {
		m.insideQuoted(k)
		m.quoted.look(m.s, m.marker, m.rule, k)
	}
	if strings.EqualFold(k.name, "value") && !k.walrus && k.sep == ':' && m.inNest(k.start) {
		if next, ok := m.maskNested(k); ok {
			return max(k.end, next)
		}
	}
	return k.end
}

// insideQuoted looks for escaped JSON between two quotes of prose, which look
// like a quoted key. Where the scan of the text goes on does not change.
func (m *extraMasker) insideQuoted(k credKey) {
	i := max(k.start, m.quotedDone)
	for i < k.end {
		if m.s[i] == '\\' {
			i = m.stepEscaped(i)
		} else {
			i++
		}
	}
	m.quotedDone = max(m.quotedDone, i)
}

// add records s[start:end] unless it is empty or already the marker.
func (m *extraMasker) add(start, end int) bool {
	if end <= start || m.s[start:end] == m.marker || m.s[start:end] == maskToken {
		return false
	}
	m.spans = append(m.spans, span{start, end})
	return true
}

// pastEscapedQuote adds to a double quoted value of the variable pass that
// stopped at an escaped quote, as in "ab\"cd": up to the next quote of the line
// that is not escaped.
func (m *extraMasker) pastEscapedQuote(v span) {
	s := m.s
	if v.start == 0 || v.end >= len(s) || s[v.start-1] != '"' || s[v.end] != '"' || !escapedAt(s, v.end) {
		return
	}
	run := 0
	for i := v.end + 1; i < len(s) && s[i] != '\n'; i++ {
		switch s[i] {
		case '\\':
			run++
			continue
		case '"':
			if run%2 == 0 {
				m.add(v.start, i)
				return
			}
		}
		run = 0
	}
}

// escapedAt reports whether an odd number of backslashes stands before i.
func escapedAt(s string, i int) bool {
	n := 0
	for i-n > 0 && s[i-n-1] == '\\' {
		n++
	}
	return n%2 == 1
}
