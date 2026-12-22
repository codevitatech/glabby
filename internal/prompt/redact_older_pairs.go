package prompt

import (
	"slices"
	"strings"
)

// A value written before its name: {"value":"x","name":"DB_PASSWORD"}, and a
// YAML entry with "value:" above "name:" (#292). From a sensitive name the text
// is read backwards, inside its own object or list entry only.

const (
	maxPairBack  = 8192 // how far the value may stand before the name
	maxPairLines = 64   // and how many lines of a YAML entry
	maxPairDepth = 16   // nested objects between the two
	maxPairs     = 8    // "value" keys of one object
)

type pairScan struct {
	// quotes are, per kind, the places of its quotes and of the line ends,
	// read once when the first name needs them.
	quotes [3][]int
	// last is the previous sensitive name and col its column. names are the
	// places of those before; a walk that reaches one has seen what is left.
	last, col int
	names     []pairName
	// line is one past the start of the last line inEntry read: only the first
	// name of a line can open it.
	line int
}

// pairName is a sensitive name; found says that it stood in an object.
type pairName struct {
	at    int
	found bool
}

// reached returns the last name that the walk back is at or past, nil when it
// is not there yet. The first maxPairs names that it jumped over stand in a
// string or a nested object and do not count.
func (p *pairScan) reached(j int, jumped *int) *pairName {
	n := len(p.names) - *jumped
	for ; n > 0 && j < p.names[n-1].at && *jumped < maxPairs; n-- {
		*jumped++
	}
	if n <= 0 || j > p.names[n-1].at {
		return nil
	}
	return &p.names[n-1]
}

// valueBeforeName looks at the separator at sep of a "name" or "key" whose value
// names a secret.
func (o *olderScan) valueBeforeName(sep int) {
	s := o.s
	name, start, _, ok := keyBefore(s, sep)
	if !ok || !strings.EqualFold(name, "name") && !strings.EqualFold(name, "key") || !o.namesSecret(sep+1) {
		return
	}
	found := o.inObject(start)
	col := o.inEntry(start)
	o.before.names = append(o.before.names, pairName{start, found})
	o.before.last, o.before.col = start, col
}

// namesSecret reports whether the value at pos is the name of a secret.
func (o *olderScan) namesSecret(pos int) bool {
	s := o.s
	pos = skipSpaces(s, pos)
	limit := min(len(s), pos+maxPairName)
	end := credentialValueEnd(s[:limit], pos)
	if end <= pos || end == limit && limit < len(s) {
		return false
	}
	v := strings.Trim(s[pos:end], "\"'`")
	return v != maskToken && o.rule.sensitive(v)
}

// inObject masks the "value" keys before at of the object that holds it, and
// reports whether an object holds it.
func (o *olderScan) inObject(at int) bool {
	w := backWalk{olderScan: o, at: at}
	low := max(0, at-maxPairBack)
	for j := at - 1; j >= low && !w.done && w.depth <= maxPairDepth; j-- {
		if w.depth == 0 {
			if name := o.before.reached(j, &w.jumped); name != nil {
				w.found = name.found
				break
			}
		}
		j = w.step(j, low)
	}
	if w.found {
		for _, sep := range w.values {
			o.valueBack(skipBlankLines(o.s, sep+1), at)
		}
	}
	return w.found
}

// backWalk is the state of inObject: depth counts the closed objects it is
// in, done is set where it ends and found that it ended at an open "{".
type backWalk struct {
	*olderScan
	at, depth, jumped int
	found, done       bool
	values            []int
}

// step looks at position j and returns where it has read back to.
func (w *backWalk) step(j, low int) int {
	s := w.s
	switch s[j] {
	case '"', '\'', '`':
		return w.openingQuote(j, low)
	case '}':
		w.depth++
	case '{':
		w.found = w.depth == 0
		w.done = w.found
		w.depth--
	case '\n':
		w.done = strings.HasPrefix(s[j+1:], "@@ ") // another hunk of a diff
	case ':', '=':
		if w.depth == 0 && len(w.values) < maxPairs && isValueKey(s, j) && w.sameColumn(j, w.at) {
			w.values = append(w.values, j)
		}
	}
	return j
}

// valueBack is value for a value that stands before what was read last: it
// searches no further than limit, which is near, and leaves the caches of the
// forward rules alone.
func (o *olderScan) valueBack(pos, limit int) {
	if pos >= limit {
		return
	}
	if q := o.s[pos]; isQuote(q) {
		end := closerIn(o.s[pos+1:limit], q)
		if end >= 0 {
			end += pos + 1
		}
		o.inside(pos, limit, end)
		return
	}
	o.bareValue(pos, limit, true)
}

// isValueKey reports whether s[sep] assigns to "value"; "==" and ":=" are
// code.
func isValueKey(s string, sep int) bool {
	if sep+1 < len(s) && s[sep+1] == '=' {
		return false
	}
	name, _, _, ok := keyBefore(s, sep)
	return ok && strings.EqualFold(name, "value")
}

func skipBlankLines(s string, i int) int {
	for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
		i++
	}
	return i
}

// openingQuote returns where the string that the quote at j closes opens, on the
// same line and not before low; j when there is none, so it is plain text.
func (o *olderScan) openingQuote(j, low int) int {
	s := o.s
	kind := strings.IndexByte(quoteKinds, s[j])
	if o.before.quotes[kind] == nil {
		o.before.quotes[kind] = quotePlaces(s, s[j])
	}
	places := o.before.quotes[kind]
	n, found := slices.BinarySearch(places, j)
	if !found || n == 0 || s[places[n-1]] == '\n' || places[n-1] < low {
		return j
	}
	return places[n-1]
}

// quotePlaces returns the places of the unescaped q and of the line ends.
func quotePlaces(s string, q byte) []int {
	places := []int{} // not nil: that means not read yet
	run := 0
	for i := range len(s) {
		switch s[i] {
		case '\\':
			run++
			continue
		case '\n':
			places = append(places, i)
		case q:
			if run%2 == 0 {
				places = append(places, i)
			}
		}
		run = 0
	}
	return places
}

// yamlLine is a line of a YAML entry: col is where its first word stands, past
// indentation, list dashes and diff markers.
type yamlLine struct {
	line, start, text, end, col int // start is past a trace stamp of line
}

func readYAMLLine(s string, start, end int) yamlLine {
	l := yamlLine{line: start, start: start, end: end}
	l.start += traceStampLen(s[start:end])
	l.text = l.start
	for l.text < end && strings.IndexByte(" \t+-", s[l.text]) >= 0 {
		l.text++
	}
	l.col = l.text - l.start
	return l
}

// opensEntry reports whether the line starts a list entry whose keys stand at
// col.
func (l yamlLine) opensEntry(s string, col int) bool {
	return l.col == col && col >= 2 && s[l.start+col-2:l.start+col] == "- "
}

// opensLine returns the line of the name at at when the name is its first word
// and does not open its entry. A line is read once.
func (o *olderScan) opensLine(at int) (yamlLine, bool) {
	if o.before.line == o.lineStart+1 {
		return yamlLine{}, false
	}
	o.before.line = o.lineStart + 1
	name := readYAMLLine(o.s, o.lineStart, at) // up to the name only: a line may be long
	return name, name.text == at && !name.opensEntry(o.s, name.col)
}

// inEntry masks the "value:" lines above the "name:" at at, when the name is
// the first word of its line and does not open its entry. It returns the column
// of the name, or -1.
func (o *olderScan) inEntry(at int) int {
	s := o.s
	name, ok := o.opensLine(at)
	if !ok {
		return -1
	}
	low := max(0, at-maxPairBack)
	var deeper []span
	next := o.lineStart
	for n := 0; n < maxPairLines && next > low; n++ {
		start := strings.LastIndexByte(s[low:next-1], '\n') + low + 1
		l := readYAMLLine(s, start, next-1)
		next = start
		if l.text >= l.end || s[l.text] == '#' || s[l.text] == '\r' {
			continue
		}
		if l.col > name.col {
			deeper = append(deeper, span{l.text, l.end})
			continue
		}
		if l.col < name.col || o.entryLine(l, name.col, deeper) {
			break
		}
		deeper = deeper[:0]
		if o.before.col == name.col && start <= o.before.last {
			break
		}
	}
	return name.col
}

// entryLine masks the value of a "value:" line, with its deeper lines when it
// has none of its own, and reports whether the entry starts here. The added
// line of a diff may follow a removed one that starts it too.
func (o *olderScan) entryLine(l yamlLine, col int, deeper []span) bool {
	s := o.s
	k, ok := parseCredentialKey(s[l.text:l.end], 0)
	if ok && !k.walrus && strings.EqualFold(k.name, "value") {
		pos := l.text + k.valueStart
		if pos >= l.end || strings.IndexByte("|>\r", s[pos]) >= 0 {
			for _, d := range deeper {
				o.add(d.start, d.start+len(strings.TrimRight(s[d.start:d.end], "\r")))
			}
		} else {
			o.valueBack(pos, l.end)
		}
	}
	if !l.opensEntry(s, col) {
		return false
	}
	return s[l.start] != '+' || !removedBefore(s, l.line)
}

// removedBefore reports whether the line before the one at line is a removed
// line of a diff.
func removedBefore(s string, line int) bool {
	if line < 2 {
		return false
	}
	before := s[strings.LastIndexByte(s[:line-1], '\n')+1 : line-1]
	return strings.HasPrefix(before[traceStampLen(before):], "-")
}

// sameColumn reports whether the "value" key before sep can be a sibling of the
// name at at: when both open their line without quotes they stand at one
// column. An object left open above, by a cut diff, holds other text too.
func (o *olderScan) sameColumn(sep, at int) bool {
	s := o.s
	_, start, quoted, _ := keyBefore(s, sep)
	if quoted || isQuote(s[at]) {
		return true
	}
	low := max(0, start-maxKeyName)
	line := strings.LastIndexByte(s[low:start], '\n') + low + 1
	if line == low && low > 0 {
		return true
	}
	if at-o.lineStart > maxKeyName {
		return true
	}
	value, name := readYAMLLine(s, line, start), readYAMLLine(s, o.lineStart, at)
	return value.text != start || name.text != at || value.col == name.col
}
