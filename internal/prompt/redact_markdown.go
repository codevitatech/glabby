package prompt

import (
	"strings"
	"unicode"
)

// Merge request texts write "**Password:** x" and "| password | x |" (#294).
// The rules of this file only collect spans. Emphasis is judged by the passes
// themselves: they run once more on the text without it, so that what
// "password: x" hides is hidden too.

// emphasisSpans returns what the passes hide of s without its emphasis, and how
// often they ran on such a text. Only redactTracked calls it, never runPasses:
// the run on the copy cannot start another, whatever its passes make of it.
func emphasisSpans(s string) ([]span, int) {
	plain, removed := withoutEmphasis(s)
	if len(removed) == 0 {
		return nil, 0
	}
	plain = strings.ReplaceAll(plain, sentinel, " ")
	out, _, t := runPasses(plain, sentinel, true, false, shortSpans(plain))
	var spans []span
	for _, v := range t.sources(out) {
		v = span{origin(removed, v.start, false), origin(removed, v.end, true)}
		// A value read up to the "]" of a marker takes the "]" with it.
		if v.end < len(s) && s[v.end] == ']' && v.end-v.start >= len(maskToken)-1 && strings.HasSuffix(s[:v.end+1], maskToken) {
			v.end++
		}
		if v.end > v.start && s[v.start:v.end] != maskToken {
			spans = append(spans, v)
		}
	}
	return spans, 1 + t.reruns
}

// emphasis collects the runs of "*" and "_" of a line that are emphasis. A run
// of two or more is one if a word is glued to it on one side only; a single
// one needs its partner on the line, which keeps the "*p = x" of code.
type emphasis struct {
	s    string
	runs []span
	drop []bool
	open [2]openRuns // of "*" and of "_"
}

// withoutEmphasis removes the emphasis of the lines that have a ":" or "=".
// The removals are edits of no length, or of one blank where an escape stands
// in front, so that "\n**key:**" does not become the name "nkey".
func withoutEmphasis(s string) (string, []edit) {
	e := &emphasis{s: s}
	var out strings.Builder
	var removed []edit
	last := 0
	for from := 0; from < len(s); {
		end := lineEndAt(s, from)
		if strings.ContainsAny(s[from:end], ":=") {
			for _, r := range e.line(from, end) {
				out.WriteString(s[last:r.start])
				v := edit{span: r, newStart: out.Len()}
				if afterEscape(s, r.start, from) {
					out.WriteByte(' ')
					v.n = 1
				}
				removed = append(removed, v)
				last = r.end
			}
		}
		from = end + 1
	}
	if len(removed) == 0 {
		return s, nil
	}
	out.WriteString(s[last:])
	return out.String(), removed
}

func isEmphasisByte(b byte) bool { return b == '*' || b == '_' }

// line returns the emphasis runs of s[from:end], left to right.
func (e *emphasis) line(from, end int) []span {
	e.runs, e.drop = e.runs[:0], e.drop[:0]
	for k := range e.open {
		e.open[k] = openRuns{runs: e.open[k].runs[:0]}
	}
	for i := from; i < end; i++ {
		if !isEmphasisByte(e.s[i]) {
			continue
		}
		j := i + 1
		for j < end && isEmphasisByte(e.s[j]) {
			j++
		}
		e.judge(span{i, j}, from, end)
		i = j - 1
	}
	var out []span
	for i, r := range e.runs {
		if e.drop[i] {
			out = append(out, r)
		}
	}
	return out
}

// judge notes the run r of the line [from, end).
func (e *emphasis) judge(r span, from, end int) {
	before, after := byte(' '), byte(' ')
	if r.start > from {
		before = e.s[r.start-1]
	}
	if r.end < end {
		after = e.s[r.end]
	}
	double := r.end-r.start > 1
	opens := (!isAlnumByte(before) || afterEscape(e.s, r.start, from)) && !isSpaceByte(after)
	// "**password:**x" closes too, though a word follows.
	closes := !isSpaceByte(before) && (!isAlnumByte(after) || before == ':' || before == '=')
	n := len(e.runs)
	e.runs = append(e.runs, r)
	e.drop = append(e.drop, double && (opens || closes))
	for k, c := range [...]byte{'*', '_'} {
		if strings.IndexByte(e.s[r.start:r.end], c) >= 0 {
			e.pair(&e.open[k], n, opens && !double, closes)
		}
	}
}

// pair notes that the run n opens or closes with the single runs of o.
func (e *emphasis) pair(o *openRuns, n int, opens, closes bool) {
	switch {
	case closes && o.seen:
		for _, at := range o.runs {
			e.drop[at] = true
		}
		o.runs = o.runs[:0]
		e.drop[n] = true
	case opens:
		o.runs, o.seen = append(o.runs, n), true
	}
}

// openRuns are the single runs of one byte that wait for an end; seen reports
// that the line had one. An end closes all of them, since a value may hold one.
type openRuns struct {
	runs []int
	seen bool
}

// maxColour bounds the digits of the "[0;32m" that is left of a colour.
const maxColour = 16

// afterEscape reports whether a written "\n", "\r" or "\t", or what is left of
// a colour, ends at i on the line that starts at from.
func afterEscape(s string, i, from int) bool {
	if i-from < 2 {
		return false
	}
	if s[i-2] == '\\' && strings.IndexByte("nrt", s[i-1]) >= 0 {
		return true
	}
	if s[i-1] != 'm' {
		return false
	}
	j := i - 1
	for j > from && i-j < maxColour && (s[j-1] >= '0' && s[j-1] <= '9' || s[j-1] == ';') {
		j--
	}
	return j > from && s[j-1] == '['
}

// isAlnumByte reports a letter or digit, of any script.
func isAlnumByte(b byte) bool { return isLetter(b) || b >= '0' && b <= '9' || b >= 0x80 }

func isSpaceByte(b byte) bool { return b == ' ' || b == '\t' || b == '\r' }

// maxNameWords is the most words a table cell that names a secret has.
const maxNameWords = 4

// tableSpans returns the cells that follow a cell holding only the name of a
// secret. A row starts with "|". The first row of a table, above "|---|", is its
// header, whose plain words and short cells stay.
func tableSpans(s, marker string) []span {
	var spans []span
	inTable := false
	for from := 0; from < len(s); {
		end := lineEndAt(s, from)
		at, ok := rowStart(s, from, end)
		if ok {
			shortest := 0
			// "| - | - |" further down is data, not a delimiter row.
			if !inTable && isDelimiterRow(s, end+1) {
				shortest = minSecretValue
			}
			for _, v := range rowSpans(s, marker, at, end) {
				if v.end-v.start >= shortest {
					spans = append(spans, v)
				}
			}
		}
		inTable = ok
		from = end + 1
	}
	return spans
}

// rowStart returns the "|" that starts the row of the line [from, end), behind
// a trace stamp and the markers of a diff, a quote or a list.
func rowStart(s string, from, end int) (int, bool) {
	i := from + traceStampLen(s[from:end])
	for i < end {
		switch c := s[i]; {
		case c == '|':
			return i, true
		case isSpaceByte(c) || strings.IndexByte("+->*.)", c) >= 0 || c >= '0' && c <= '9':
			i++
		default:
			return 0, false
		}
	}
	return 0, false
}

func isDelimiterRow(s string, from int) bool {
	if from >= len(s) {
		return false
	}
	end := lineEndAt(s, from)
	at, ok := rowStart(s, from, end)
	return ok && strings.Trim(s[at:end], "|-: \t\r") == "" && strings.Contains(s[at:end], "-")
}

// rowSpans reads the cells of the row that starts at the "|" at at.
func rowSpans(s, marker string, at, end int) []span {
	closed := strings.HasSuffix(strings.TrimRight(s[at:end], " \t\r"), "|")
	var spans []span
	name, start := "", at+1
	for i := at + 1; i <= end; i++ {
		if i < end && (s[i] != '|' || escapedAt(s, i)) {
			continue
		}
		if name != "" {
			if v, ok := cellValue(s, marker, name, span{start, i}); ok {
				spans = append(spans, v)
			}
		}
		name = cellName(s[start:i], closed)
		start = i + 1
	}
	return spans
}

// cellName returns the cell as the name of a secret, or "". In a row without a
// closing "|", which a shell pipe on its own line looks like, the name is one
// word.
func cellName(cell string, closed bool) string {
	const wrap = " \t\r*_`~\"'"
	v := strings.Trim(strings.TrimRight(strings.Trim(cell, wrap), ":="), wrap)
	if v == "" || len(v) > maxNameLookBack {
		return ""
	}
	for i := range len(v) {
		if c := v[i]; !isIdentifierByte(c) && c != '.' && !isSpaceByte(c) {
			return ""
		}
	}
	words := strings.Fields(v)
	if len(words) > maxNameWords || !closed && len(words) > 1 || !isSecretName(words[len(words)-1]) {
		return ""
	}
	return v
}

// cellValue returns what the cell hides after the cell called name.
func cellValue(s, marker, name string, cell span) (span, bool) {
	start, end := cell.start, cell.end
	for start < end && isSpaceByte(s[start]) {
		start++
	}
	for end > start && isSpaceByte(s[end-1]) {
		end--
	}
	// Emphasis and quotes around the value stay.
	for end-start >= 2 && s[start] == s[end-1] && strings.IndexByte("*_`~\"'", s[start]) >= 0 {
		start, end = start+1, end-1
	}
	v := s[start:end]
	if v == "" || v == marker || v == maskToken || isReference(v) || isPlainCell(v) {
		return span{}, false
	}
	at := strings.LastIndexAny(name, " \t") + 1
	if isPlainKeyValue(name[at:], v) && !isQualifiedKey(name, at) {
		return span{}, false
	}
	return span{start, end}, true
}

// isPlainCell reports whether a cell holds only plain words, as the parameter
// tables of documentation do, or a short mark without a letter or digit.
func isPlainCell(v string) bool {
	plain, mark := true, len(v) < minSecretValue
	for _, r := range v {
		letter := unicode.IsLetter(r)
		plain = plain && (letter || strings.ContainsRune(" \t-_./", r))
		mark = mark && !letter && !unicode.IsDigit(r)
	}
	return plain || mark
}
