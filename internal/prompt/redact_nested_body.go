package prompt

import "strings"

// The deeper lines under a "value:" key are its body. Many keys can share one
// body: a "\ " line is not part of it and may hold a key, and so may quoted
// text, after which the scan goes on. So the lines are remembered and not read
// again for each key (#297).

// textLine is a line that belongs to a value or ends it: not blank and not a
// "\ No newline" line. After the last one, pos is past the end of the text.
type textLine struct {
	pos, next  int // starts of this line and of the next one
	start, end int // its text, without the indent and the CR
	in         indent
	item       bool // the text starts with "- "
	masked     bool // the text is only the marker
}

// under reports whether the line is part of the body of a key at column key.
// list also takes a list at the key's own column.
func (l textLine) under(key indent, list bool) bool {
	return l.in.deeper(key) || list && l.item && l.in == key
}

// lineCache holds the last answer of nextText.
type lineCache struct {
	from int
	line textLine
	set  bool
}

// nextText returns the first textLine at or after the line start pos.
func (m *extraMasker) nextText(c *lineCache, pos int) textLine {
	if c.set && pos >= c.from && pos <= c.line.pos {
		return c.line
	}
	*c = lineCache{from: pos, line: textLine{pos: len(m.s) + 1}, set: true}
	for pos < len(m.s) {
		end := lineEndAt(m.s, pos)
		line := m.s[pos:end]
		in, text := lineIndent(line)
		if text != "" && !strings.HasPrefix(text, `\ `) {
			stop := pos + len(strings.TrimSuffix(line, "\r"))
			c.line = textLine{pos: pos, next: end + 1, start: stop - len(text), end: stop, in: in, item: strings.HasPrefix(text, "- "), masked: strings.TrimSpace(text) == maskToken}
			break
		}
		pos = end + 1
	}
	return c.line
}

// readBody reads on from line while the lines are under key. It returns the end
// of the last one, or last when there is none, and the line that ends the body.
func (m *extraMasker) readBody(line textLine, key indent, list bool, last int) (int, textLine) {
	for line.pos < len(m.s) && line.under(key, list) {
		last = line.end
		line = m.nextText(&m.tail, line.next)
	}
	return last, line
}

// nestBody returns the [first, last) of the lines after lineEnd that are deeper
// than the value key; first is -1 when there are none. The caller jumps over
// them, so that no later key reads them again.
func (m *extraMasker) nestBody(k credKey, lineEnd int, list bool) (first, last int) {
	if !m.firstLook(lineEnd, list) {
		return -1, -1
	}
	line := m.nextText(&m.head, lineEnd+1)
	last, _ = m.readBody(line, m.keyColumn(k), list, -1)
	if last < 0 {
		return -1, -1
	}
	return line.start, last
}

// maskedBody is the body of the last value that was masked together with it.
type maskedBody struct {
	from, last int // the line after the value, and the end of the body
	key        indent
	stop       textLine // the line that ends it
}

// bodyEnd returns the end of the lines after lineEnd that are deeper than the
// value key, or -1. The caller masks from its value up to there. A key inside
// the last such body needs only what lies past it: for a key at least as deep
// that is nothing, and the end of the body is returned, since all of it is
// masked; another key reads on where the body ended.
func (m *extraMasker) bodyEnd(k credKey, lineEnd int) int {
	if !m.firstLook(lineEnd, false) {
		return -1
	}
	key := m.keyColumn(k)
	line := m.nextText(&m.head, lineEnd+1)
	if line.pos >= len(m.s) || !line.under(key, false) {
		return -1
	}
	last := -1
	if b := &m.body; lineEnd+1 > b.from && lineEnd+1 < b.last {
		if !b.key.deeper(key) {
			return b.last
		}
		line, last = b.stop, b.last
	}
	last, stop := m.readBody(line, key, false, last)
	m.body = maskedBody{from: lineEnd + 1, last: last, key: key, stop: stop}
	return last
}

// keyColumn is the column of the key k, with its quote.
func (m *extraMasker) keyColumn(k credKey) indent {
	if k.quoted {
		return m.column(k.start - 1)
	}
	return m.column(k.start)
}

// firstLook records that the lines after lineEnd are being looked at, and
// reports whether they were not before: the first key of a line is the
// shallowest, so its answer covers the later ones.
func (m *extraMasker) firstLook(lineEnd int, list bool) bool {
	slot := 0
	if list {
		slot = 1
	}
	seen := m.bodyDone[slot] == lineEnd+1
	m.bodyDone[slot] = lineEnd + 1
	return !seen
}

// plainEnd ends an unquoted value: the line end, without a " #" comment,
// trailing blanks and a trailing comma. The blanks are trimmed once for all
// values with the same end.
func (m *extraMasker) plainEnd(pos, lineEnd int) int {
	end := lineEnd
	for i := range m.comments {
		if j := m.comments[i].next(m.s, pos); j >= 0 {
			end = min(end, j)
		}
	}
	if m.trimmed.end != end {
		v := strings.TrimRight(m.s[:end], " \t\r")
		m.trimmed = span{len(strings.TrimRight(strings.TrimSuffix(v, ","), " \t")), end}
	}
	return max(pos, m.trimmed.start)
}
