package prompt

import "strings"

func redactSensitiveVariables(s string, total int, marker string, t *tracker, rule nameRule) (string, int) {
	m := variableMasker{s: s, marker: marker, total: total, track: t, rule: rule}
	for i := range m.lineEnds {
		m.lineEnds[i] = searchCache{found: -2, find: func(r string) int { return strings.IndexByte(r, '\n') }}
	}
	m.dash = searchCache{found: -2, find: func(r string) int { return strings.IndexByte(r, '-') }}
	for i := 0; i < len(s); {
		i = m.step(i)
	}
	return m.finish()
}

// variableMasker replaces the values of credential assignments, XML elements
// and Dockerfile ENV lines with the marker, in one pass over s.
type variableMasker struct {
	s, marker string
	rule      nameRule
	out       strings.Builder
	last      int
	total     int
	track     *tracker
	pair      namePair
	// colPos and lineStart make column lookups amortised linear: positions
	// asked for never decrease.
	colPos, lineStart int
	// lineEnds finds the end of a line for startPair without rescanning it
	// for every pair on a long line: [0] for the name's line, [1] for the next,
	// [2] for a block scalar header, [3] and [4] for a pair kept armed in a diff.
	lineEnds [5]searchCache
	// dash finds the first "-" of the line after a name for startsListItem.
	dash searchCache
}

// namePair remembers a sensitive "name: DB_PASSWORD" so that the "value:" of
// the same entry (on the same line, or on the next line at the same or a deeper
// column) is masked whatever the key says (#273).
type namePair struct {
	col     int  // column of the "name" key
	lineEnd int  // end of the line that holds the name
	end     int  // end of the next line: the value key must start before it
	rearmed bool // armed again after a value in a diff: the next line must carry a marker
}

func (m *variableMasker) finish() (string, int) {
	if m.last == 0 {
		return m.s, m.total
	}
	m.out.WriteString(m.s[m.last:])
	return m.out.String(), m.total
}

// mask replaces s[start:end) with the marker; a non-zero quote wraps the
// marker in that quote (the range then holds the value's own quotes).
func (m *variableMasker) mask(start, end int, quote byte) {
	m.record(start, end, quote)
	m.out.WriteString(m.s[m.last:start])
	if quote != 0 {
		m.out.WriteByte(quote)
	}
	m.out.WriteString(m.marker)
	if quote != 0 {
		m.out.WriteByte(quote)
	}
	m.last = end
	m.total++
}

// record tracks the replacement of s[start:end]; quotes that stay as they are
// are not part of it.
func (m *variableMasker) record(start, end int, quote byte) {
	n := len(m.marker)
	switch {
	case quote == 0:
	case end-start >= 2 && m.s[end-1] == quote:
		start, end = start+1, end-1
	default: // an unclosed backtick: a quote is added
		n += 2
	}
	m.track.replaced(start, end, n)
}

// step looks at position i and returns the next position to look at.
func (m *variableMasker) step(i int) int {
	if next, ok := m.stepMarkup(i); ok {
		return next
	}
	s := m.s
	k, ok := parseCredentialKey(s, i)
	if !ok {
		return nextScanPosition(s, i)
	}
	armed := m.namePairKey(k)
	paired := strings.EqualFold(k.name, "value") && !k.walrus && m.inPair(k)
	if !paired && !m.rule.sensitive(k.name) {
		return k.end
	}
	if next, ok := m.blockScalar(k); ok {
		return next
	}
	valueEnd := credentialValueEnd(s, k.valueStart)
	if valueEnd <= k.valueStart || !isLiteralValue(s, k.valueStart, valueEnd, k.walrus || paired) {
		return k.end
	}
	if !paired && !armed && isReadable(s, k, valueEnd) {
		return k.end
	}
	if paired {
		m.afterPairedValue(k, valueEnd)
	}
	quote := byte(0)
	if isQuote(s[k.valueStart]) {
		quote = s[k.valueStart]
	}
	m.mask(k.valueStart, valueEnd, quote)
	return max(k.end, valueEnd)
}

// namePairKey arms the pair at a "name" or "key" key. It reports whether k
// stands inside a pair armed before it, as in {"name": "DB_PASSWORD", "key": …},
// where its value is judged like the rest of the pair.
func (m *variableMasker) namePairKey(k credKey) bool {
	if k.walrus || !strings.EqualFold(k.name, "name") && !strings.EqualFold(k.name, "key") {
		return false
	}
	armed := m.inPair(k)
	m.startPair(k)
	return armed
}

// maxPairName bounds the value of a name key: a variable name is short, and a
// value that runs on (name:a\,name:a\,…) must not be rescanned at every key.
const maxPairName = 256

// startPair arms the name/value pair when the value of a name key is sensitive.
func (m *variableMasker) startPair(k credKey) {
	m.pair = namePair{}
	limit := min(len(m.s), k.valueStart+maxPairName)
	valueEnd := credentialValueEnd(m.s[:limit], k.valueStart)
	if valueEnd <= k.valueStart || valueEnd == limit && limit < len(m.s) {
		return
	}
	v := strings.Trim(m.s[k.valueStart:valueEnd], "\"'")
	if v == maskToken || !m.rule.sensitive(v) {
		return
	}
	lineEnd := m.lineEnd(0, valueEnd)
	m.pair = namePair{col: m.col(k.start), lineEnd: lineEnd, end: m.lineEnd(1, lineEnd+1)}
}

// afterPairedValue ends the pair, except in a diff: a removed value line is
// followed by the added one at the same column, and both hold a secret.
func (m *variableMasker) afterPairedValue(k credKey, valueEnd int) {
	wasRearmed := m.pair.rearmed
	m.pair = namePair{}
	col := m.col(k.start)
	if wasRearmed || leadingMarker(m.s[k.start-col:]) == 0 {
		return
	}
	lineEnd := m.lineEnd(3, valueEnd)
	m.pair = namePair{col: col, lineEnd: lineEnd, end: m.lineEnd(4, lineEnd+1), rearmed: true}
}

// lineEnd is lineEndAt(s, from) through cache c.
func (m *variableMasker) lineEnd(c, from int) int {
	if from >= len(m.s) {
		return len(m.s)
	}
	if i := m.lineEnds[c].next(m.s, from); i >= 0 {
		return i
	}
	return len(m.s)
}

// inPair reports whether the value key k belongs to the armed name key: on the
// same line, or on the next line at the same or a deeper column.
func (m *variableMasker) inPair(k credKey) bool {
	p := m.pair
	if p.end == 0 || k.start >= p.end {
		return false
	}
	if k.start <= p.lineEnd {
		return true
	}
	next := p.lineEnd + 1
	if k.start-next < p.col { // the value key is on the next line
		return false
	}
	if p.rearmed {
		return leadingMarker(m.s[next:k.start]) == 1
	}
	return !m.startsListItem(next, k.start)
}

// startsListItem reports whether the text between the line start next and a
// key at keyStart opens a YAML list item ("- value:"), which is not a sibling of
// the previous line's key. A single "-" at the start of a line is also the
// marker of a removed line in a diff, so only "- " alone counts there. The "-"
// comes from a cache, so many value keys on one line do not rescan it.
func (m *variableMasker) startsListItem(next, keyStart int) bool {
	d := m.dash.next(m.s, next)
	if d < 0 || d >= keyStart {
		return false
	}
	i := d - next
	return i > 0 || i == 0 && keyStart-next == 2 && m.s[next+1] == ' '
}

// col is the offset of i from the start of its line. i must not decrease
// between calls.
func (m *variableMasker) col(i int) int {
	if i < m.colPos {
		return i - (strings.LastIndexByte(m.s[:i], '\n') + 1)
	}
	if j := strings.LastIndexByte(m.s[m.colPos:i], '\n'); j >= 0 {
		m.lineStart = m.colPos + j + 1
	}
	m.colPos = i
	return i - m.lineStart
}

// blockScalar masks the indented lines of "password: |" and "password: >-"
// (a YAML block scalar), leaving the marker character and the key in place.
func (m *variableMasker) blockScalar(k credKey) (int, bool) {
	s := m.s
	lineEnd, ok := m.blockScalarHeaderEnd(k.valueStart)
	if !ok {
		return 0, false
	}
	col := m.col(k.start)
	marked := leadingMarker(s[k.start-col:]) == 1
	keyCol := col
	if marked {
		keyCol--
	}
	first, last := blockScalarBody(s, lineEnd, keyCol, marked)
	if first < 0 {
		return 0, false
	}
	if strings.TrimSpace(s[first:last]) == maskToken {
		return last, true // already masked: the header stays as it is
	}
	m.mask(first, last, 0)
	return last, true
}

// maxHeaderTag bounds a tag or anchor before a block scalar indicator, so the
// header check stays bounded when many keys share one long line (#266).
const maxHeaderTag = 128

// blockScalarHeaderEnd returns the end of the line of a block scalar header at
// pos: an optional tag or anchor ("!!binary", "&a"), "|" or ">", an optional
// chomping or indentation indicator ("-", "+2"), blanks and an optional
// comment, then the end of the line. Only the bytes of the header are looked at
// (a tag at most maxHeaderTag), except a comment, whose line end comes from a
// cache.
func (m *variableMasker) blockScalarHeaderEnd(pos int) (int, bool) {
	s := m.s
	for n := 0; n < 2 && pos < len(s) && (s[pos] == '!' || s[pos] == '&'); n++ {
		var ok bool
		if pos, ok = headerTagEnd(s, pos); !ok {
			return 0, false
		}
		pos = skipSpaces(s, pos)
	}
	if pos >= len(s) || s[pos] != '|' && s[pos] != '>' {
		return 0, false
	}
	j := pos + 1
	for j < len(s) && (s[j] == '+' || s[j] == '-' || s[j] >= '0' && s[j] <= '9') {
		j++
	}
	return m.headerTail(j)
}

// headerTagEnd returns the end of a tag or anchor ("!!binary", "&a") at pos,
// looking at most maxHeaderTag bytes; a longer one is not a header.
func headerTagEnd(s string, pos int) (int, bool) {
	limit := min(len(s), pos+maxHeaderTag)
	for pos < limit && s[pos] != ' ' && s[pos] != '\t' && s[pos] != '\n' && s[pos] != '\r' {
		pos++
	}
	return pos, pos < limit || limit == len(s)
}

// headerTail checks what follows the indicators of a block scalar header at j:
// blanks, an optional comment, an optional carriage return, then the line end.
func (m *variableMasker) headerTail(j int) (int, bool) {
	s := m.s
	end := skipSpaces(s, j)
	if end < len(s) && s[end] == '#' && end > j {
		end = m.lineEnd(2, end)
		if s[end-1] == '\r' {
			end--
		}
	}
	if end < len(s) && s[end] == '\r' {
		end++
	}
	if end < len(s) && s[end] != '\n' {
		return 0, false
	}
	return end, true
}

// blockScalarBody returns the [first, last) of the text of the lines after
// lineEnd that are indented deeper than keyCol; first is -1 when there are none.
// When the header line carries a diff marker (marked), every body line does too,
// a context line with a space, so one leading byte is the marker.
func blockScalarBody(s string, lineEnd, keyCol int, marked bool) (first, last int) {
	first, last = -1, -1
	for pos := lineEnd + 1; pos < len(s); {
		end := lineEndAt(s, pos)
		line := s[pos:end]
		pre := bodyMarker(line, marked)
		text := strings.TrimLeft(line[pre:], " \t")
		if strings.TrimSpace(text) != "" {
			if len(line)-pre-len(text) <= keyCol {
				break
			}
			if first < 0 {
				first = pos + len(line) - len(text)
			}
			last = end - len(line) + len(strings.TrimSuffix(line, "\r")) // the line break stays
		}
		pos = end + 1
	}
	return first, last
}

// bodyMarker is the length of the diff marker of a block scalar body line: any
// of " ", "+", "-" when the header line has one, else "+" or "-".
func bodyMarker(line string, marked bool) int {
	if marked && line != "" && line[0] == ' ' {
		return 1
	}
	return leadingMarker(line)
}

// leadingMarker is 1 when line starts with a diff marker ("+" or "-"), else 0.
func leadingMarker(line string) int {
	if line != "" && (line[0] == '+' || line[0] == '-') {
		return 1
	}
	return 0
}

// stepMarkup masks the value of an XML element, a plist pair, an XML tag with
// key and value attributes, or a Dockerfile line "ENV DB_PASS x", that starts
// at i.
func (m *variableMasker) stepMarkup(i int) (int, bool) {
	s := m.s
	if s[i] == '<' {
		if next, ok := m.stepTag(i); ok {
			return next, true
		}
	}
	if i == 0 || s[i-1] == '\n' {
		if start, end, ok := dockerEnvValue(s, i, m.rule); ok {
			if end-start >= 2 && isQuote(s[start]) && s[end-1] == s[start] {
				start, end = start+1, end-1
			}
			m.mask(start, end, 0)
			return end, true
		}
	}
	return 0, false
}

// stepTag handles <password>x</password>, <key>API_TOKEN</key><string>x
// </string> and <add key="ApiKey" value="x" /> at the '<' at i.
func (m *variableMasker) stepTag(i int) (int, bool) {
	s := m.s
	if start, end, ok := xmlElementValue(s, i, m.rule); ok {
		m.mask(start, end, 0)
		return end, true
	}
	if start, end, ok := plistValue(s, i, m.rule); ok {
		m.mask(start, end, 0)
		return end, true
	}
	if start, end, tagEnd, ok := xmlTagValue(s, i, m.rule); ok {
		if end > start {
			m.mask(start, end, 0)
		}
		return tagEnd, true
	}
	return 0, false
}
