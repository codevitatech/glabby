package prompt

import "strings"

// GitLab's expanded variable form names the secret on a parent key and holds it
// under "value:" (#283):
//
//	DB_PASSWORD:
//	  description: "..."
//	  value: x
//
// A sensitive key with nothing after its colon opens a block: every "value:" on
// a deeper line of it is masked, up to the first other line with text.

// nestBlock is the open block of a sensitive parent key.
type nestBlock struct {
	open      bool
	indent    indent // column of the parent key
	parentEnd int    // end of the parent's line, or of its bracket line
	marker    byte   // the diff marker of the parent's line: '+', '-' or 0
	flow      bool   // "key: {" also covers the rest of its own line
	next      int    // start of the first line not yet looked at
}

// indent is a column, with a tab counted as one and as eight: mixed tabs and
// spaces are unsure, so a line is deeper when either count says so.
type indent struct{ bytes, wide int }

func (a indent) deeper(b indent) bool { return a.bytes > b.bytes || a.wide > b.wide }

func (a indent) add(c byte) indent {
	a.bytes++
	a.wide++
	if c == '\t' {
		a.wide += 7
	}
	return a
}

// openParent opens a block when k is a sensitive key with nothing after its
// colon: the end of the line, a comment, a tag or anchor alone, or an opening
// bracket of a flow collection. ":=" declares a variable and opens none.
func (m *extraMasker) openParent(k credKey) {
	sep := skipSpaces(m.s, k.end)
	if k.sep != ':' || strings.HasPrefix(m.s[sep:], ":=") || !m.rule.sensitive(k.name) {
		return
	}
	pos, ok := pastTags(m.s, k.valueStart)
	if !ok || pos < len(m.s) && !strings.ContainsRune("\r\n#{[", rune(m.s[pos])) {
		return
	}
	keyStart := k.start
	if k.quoted {
		keyStart--
	}
	m.openNest(keyStart, pos)
}

// pastTags skips a tag and an anchor ("!!map &p"), in either order.
func pastTags(s string, pos int) (int, bool) {
	for n := 0; n < 2 && pos < len(s) && (s[pos] == '!' || s[pos] == '&'); n++ {
		end, ok := headerTagEnd(s, pos)
		if !ok {
			return 0, false
		}
		pos = skipSpaces(s, end)
	}
	return pos, true
}

// parseDottedParent parses "a.b.password:", which parseCredentialKey rejects
// when nothing follows, to open a block with it.
func parseDottedParent(s string, i int) (credKey, bool) {
	if i > 0 && !isCredentialBoundary(s[i-1]) {
		return credKey{}, false
	}
	start, end, ok := parseKeyAfterPrefix(s, skipKeyPrefix(s, i))
	if !ok || strings.IndexByte(s[start:end], '.') < 0 {
		return credKey{}, false
	}
	sep := skipSpaces(s, end)
	if sep >= len(s) || s[sep] != ':' {
		return credKey{}, false
	}
	return credKey{start: start, end: end, valueStart: skipSpaces(s, sep+1), name: s[start:end], sep: ':'}, true
}

// openNest starts the block of the parent key at keyStart, whose value part is
// at rest, unless a shallower block already covers it. A flow collection is
// indented from its line, not from the column of its key; its bracket may also
// stand alone on the next line.
func (m *extraMasker) openNest(keyStart, rest int) {
	flow := rest < len(m.s) && (m.s[rest] == '{' || m.s[rest] == '[')
	covered := m.covers(&m.nest, keyStart)
	sided := m.covers(&m.sided, keyStart)
	col := m.column(keyStart)
	marker := diffMarker(m.s[m.lineStart+m.stamp:])
	// Only a line of a diff opens the sided block.
	sided = sided || marker == 0
	if covered {
		m.nest.flow = m.nest.flow || flow && keyStart <= m.nest.parentEnd
		if sided {
			return
		}
	}
	end := len(m.s)
	if i := m.parentLine.next(m.s, keyStart); i >= 0 {
		end = i
	}
	if flow {
		col, _ = lineIndent(m.s[m.lineStart:end])
	} else if e, ok := bracketLine(m.s, end+1, col); ok {
		end = e
	}
	b := nestBlock{open: true, indent: col, parentEnd: end, flow: flow, next: end + 1}
	if !covered {
		m.nest = b
	}
	if !sided {
		b.marker = marker
		m.sided = b
	}
}

// covers reports whether the open block b already holds the block of a parent
// key at keyStart. A key on the other side of a diff that is not deeper starts
// its own, so that the context lines under it are measured from it.
func (m *extraMasker) covers(b *nestBlock, keyStart int) bool {
	if !m.holds(b, keyStart) {
		return b.open && keyStart <= b.parentEnd
	}
	col := m.column(keyStart)
	return col.deeper(b.indent) || !otherSide(m.s[m.lineStart:], b.marker)
}

// bracketLine returns the end of the line at pos when it holds only "{" or "["
// at column col.
func bracketLine(s string, pos int, col indent) (int, bool) {
	if pos >= len(s) {
		return 0, false
	}
	end := lineEndAt(s, pos)
	in, text := lineIndent(s[pos:end])
	text = strings.TrimRight(text, " \t")
	return end, in == col && (text == "{" || text == "[")
}

// diffMarker is the diff marker of a line without its trace prefix, or 0.
func diffMarker(line string) byte {
	if leadingMarker(line) == 1 {
		return line[0]
	}
	return 0
}

// otherSide: a "+" line does not end a block opened on a "-" line, nor the
// reverse, since both versions of a renamed key own the lines below.
func otherSide(line string, marker byte) bool {
	c := diffMarker(line[traceStampLen(line):])
	return c != 0 && marker != 0 && c != marker
}

// inNest reports whether the key at pos lies in an open block. pos must not
// decrease between calls.
func (m *extraMasker) inNest(pos int) bool {
	plain := m.holds(&m.nest, pos)
	return m.holds(&m.sided, pos) || plain
}

// holds reports whether the key at pos lies in the block b.
func (m *extraMasker) holds(b *nestBlock, pos int) bool {
	if !b.open {
		return false
	}
	if pos <= b.parentEnd {
		return b.flow
	}
	for b.next <= pos {
		end := lineEndAt(m.s, b.next)
		line := m.s[b.next:end]
		in, text := lineIndent(line)
		if !isSkippedLine(text) && !deeperLine(in, text, b.indent) && !otherSide(line, b.marker) {
			b.open = false
			return false
		}
		b.next = end + 1
	}
	return true
}

// column is the indent of a key at pos, counted on from the last call.
func (m *extraMasker) column(pos int) indent {
	if pos < m.upto {
		m.lineStart, m.upto, m.tabs = strings.LastIndexByte(m.s[:pos], '\n')+1, 0, 0
		m.stamp = traceStampLen(m.s[m.lineStart:])
		m.upto = m.lineStart
	}
	passed := m.s[m.upto:pos]
	if i := strings.LastIndexByte(passed, '\n'); i >= 0 {
		m.lineStart, m.tabs = m.upto+i+1, 0
		m.stamp = traceStampLen(m.s[m.lineStart:])
		passed = passed[i+1:]
	} else if m.upto == 0 {
		m.stamp = traceStampLen(m.s)
	}
	m.tabs += strings.Count(passed, "\t")
	m.upto = pos
	n := max(0, pos-m.lineStart-m.stamp)
	return indent{n, n + 7*m.tabs}
}

// lineIndent returns the indent and the text of a line. A "+" or "-" in the
// first column is a diff marker and counts as a blank.
func lineIndent(line string) (indent, string) {
	line = strings.TrimSuffix(line[traceStampLen(line):], "\r")
	var in indent
	i := 0
	if leadingMarker(line) == 1 {
		in = in.add(' ')
		i = 1
	}
	for i < len(line) && isBlank(line[i]) {
		in = in.add(line[i])
		i++
	}
	return in, line[i:]
}

// isSkippedLine: blanks, YAML comments and a diff's "\ No newline" lines.
func isSkippedLine(text string) bool {
	return text == "" || text[0] == '#' || strings.HasPrefix(text, `\ `)
}

// deeperLine: a list may sit at the column of its parent key.
func deeperLine(in indent, text string, parent indent) bool {
	return in.deeper(parent) || in == parent && strings.HasPrefix(text, "- ")
}

// traceStampLen is the length of a runner's "<RFC3339> 01O " line prefix, or 0.
func traceStampLen(line string) int {
	const date = "0000-00-00T"
	if len(line) < len(date) {
		return 0
	}
	for i := range len(date) {
		if c := line[i]; date[i] == '0' && (c < '0' || c > '9') || date[i] != '0' && c != date[i] {
			return 0
		}
	}
	end := strings.IndexByte(line[:min(len(line), 40)], ' ')
	if end < 0 {
		return 0
	}
	// The stream and type ("01O", "00E") and a space or "+".
	if n := end + 5; n <= len(line) && (line[end+3] == 'O' || line[end+3] == 'E') {
		return n
	}
	return end + 1
}

// maskNested masks what a "value:" of an open block holds: a quoted string, or
// the rest of its line and the deeper lines (a block scalar, the next line).
func (m *extraMasker) maskNested(k credKey) (int, bool) {
	s := m.s
	pos := k.valueStart
	if _, ok := m.blockScalarHeaderEnd(pos); ok || pos >= len(s) || s[pos] == '\n' || s[pos] == '\r' || s[pos] == '#' {
		m.maskBody(k, m.valueLineEnd(pos))
		return pos, true
	}
	if s[pos] == '"' || s[pos] == '\'' {
		return m.maskQuoted(k)
	}
	lineEnd := m.valueLineEnd(pos)
	end := m.plainEnd(pos, lineEnd)
	switch s[pos:end] {
	case "true", "false", "nil", "null", "None", "True", "False", "~", maskToken, m.marker:
		// Nothing to hide here, but a deeper line may; a comment here is still read.
		first, last := m.nestBody(k, lineEnd, false)
		if first < 0 || !m.add(first, last) {
			return 0, false
		}
		m.skip = span{lineEnd + 1, last}
		return k.end, true
	}
	end = max(end, m.bodyEnd(k, lineEnd))
	m.add(pos, end)
	return end, true
}

func (m *extraMasker) valueLineEnd(pos int) int {
	if i := m.valueLine.next(m.s, min(pos, len(m.s))); i >= 0 {
		return i
	}
	return len(m.s)
}

// maskBody masks the deeper lines after a value key that holds nothing itself.
// The scan goes on along the key's line and jumps over them.
func (m *extraMasker) maskBody(k credKey, lineEnd int) {
	first, last := m.nestBody(k, lineEnd, true)
	if line := m.head.line; first >= 0 && (!line.masked || last != line.end) {
		m.add(first, last)
		// From the line start: a scan that stopped in the blanks before first
		// would jump to a key there and read the body again.
		m.skip = span{lineEnd + 1, last}
	}
}

// maskQuoted masks the inside of a quoted value that closes on its line. With
// no closing quote there, it masks the rest of the line and the deeper lines,
// never up to a quote further down.
func (m *extraMasker) maskQuoted(k credKey) (int, bool) {
	s := m.s
	pos := k.valueStart
	quote := s[pos]
	lineEnd := m.valueLineEnd(pos)
	for end := pos + 1; end < lineEnd; {
		i := strings.IndexByte(s[end:lineEnd], quote)
		if i < 0 {
			break
		}
		end += i + 1
		switch {
		case quote == '"' && escapedAt(s, end-1):
		case quote == '\'' && end < lineEnd && s[end] == '\'':
			end++ // '' is a quote inside the value
		default:
			m.add(pos+1, end-1)
			return end, true
		}
	}
	end := max(trimCR(s, pos+1, lineEnd), m.bodyEnd(k, lineEnd))
	return end, m.add(pos+1, end)
}
