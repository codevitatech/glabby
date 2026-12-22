package prompt

import "strings"

// How a value of redact_cli.go goes on over lines: continuations, lists and
// diffs.

// nextLineText returns where the text of the line at p starts: after a trace
// prefix, a diff marker and the indent.
func nextLineText(s string, p int) int {
	if p >= len(s) {
		return len(s)
	}
	p += traceStampLen(s[p:])
	if p < len(s) && (s[p] == '+' || s[p] == '-' && p+1 < len(s) && (isBlank(s[p+1]) || isQuote(s[p+1]))) {
		p++
	}
	return skipSpaces(s, p)
}

// nextListItem returns the text of the line at p when it is a YAML list item,
// also one of a diff.
func nextListItem(s string, p int) (int, bool) {
	if p >= len(s) {
		return 0, false
	}
	p += traceStampLen(s[p:])
	if p < len(s) && (s[p] == '+' || s[p] == '-') {
		if q := skipSpaces(s, p+1); strings.HasPrefix(s[q:], "- ") {
			return skipSpaces(s, q+2), true
		}
	}
	p = skipSpaces(s, p)
	if p < len(s) && s[p] == '+' {
		p = skipSpaces(s, p+1)
	}
	if !strings.HasPrefix(s[p:], "- ") {
		return 0, false
	}
	return skipSpaces(s, p+2), true
}

// maxItemPrefix bounds the dash, indent and trace prefix before a list item.
const maxItemPrefix = 80

// isListItem reports whether the word at i is the first of a YAML list item.
func isListItem(s string, i int) bool {
	from := max(0, i-maxItemPrefix)
	nl := strings.LastIndexByte(s[from:i], '\n')
	if nl < 0 && from > 0 {
		return false
	}
	line := s[from+nl+1 : i]
	line = strings.TrimRight(line[traceStampLen(line):], `"'`)
	rest := strings.TrimLeft(line, " \t+-")
	return rest == "" && strings.Contains(line, "- ")
}

// skipToValue returns where the value of the flag or name that ends at after
// starts. The value is on the same line, unless a backslash, a comma of a list
// or the next item of a list (item) leads to it.
func skipToValue(s string, after int, item bool) (int, bool) {
	j, closed := pastOwnQuote(s, after)
	comma := false
	for j < len(s) {
		switch {
		case isBlank(s[j]) || s[j] == '\r':
			j++
		case s[j] == ',':
			comma = true
			j++
		case s[j] == '=' && j+1 < len(s) && isBlank(s[j+1]):
			j++
		case s[j] == '\\' && j+1 < len(s) && (s[j+1] == '\n' || s[j+1] == '\r'):
			j = nextLineText(s, lineEndAt(s, j)+1)
		case s[j] == '\n' && comma:
			j = nextLineText(s, j+1)
		case item && isComment(s, j):
			j = lineEndAt(s, j)
		case s[j] == '\n' && item:
			next, ok := nextListItem(s, nextContentLine(s, j+1))
			if !ok {
				return 0, false
			}
			j, item = next, false
		case s[j] == '\n':
			return 0, false
		default:
			return j, !closed || !comma || !isVariableName(s, j)
		}
	}
	return 0, false
}

// pastOwnQuote skips the quote that closes a quoted flag, as in "-p", "x".
func pastOwnQuote(s string, i int) (int, bool) {
	n := backslashes(s, i)
	q := i + n
	if q < len(s) && isQuote(s[q]) && (n == 0 || s[q] == '"') &&
		(q+1 >= len(s) || strings.IndexByte(" \t\r\n,]", s[q+1]) >= 0) {
		return q + 1, true
	}
	return i, false
}

// isVariableName reports whether the word at i is a bare name without digits:
// after a quoted flag and a comma, that is code (append(args, "--token", tok)).
func isVariableName(s string, i int) bool {
	j := i
	for j < len(s) && (s[j] == '_' || s[j] == '.' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z') {
		j++
	}
	return j > i && (j >= len(s) || strings.IndexByte(" \t\r\n,)]}", s[j]) >= 0)
}

// isComment reports whether a YAML comment starts at j.
func isComment(s string, j int) bool {
	return s[j] == '#' && (j+1 >= len(s) || strings.IndexByte(" \t\r\n", s[j+1]) >= 0)
}

// nextContentLine returns the start of the first line from p that is neither
// blank nor a comment.
func nextContentLine(s string, p int) int {
	for p < len(s) {
		end := lineEndAt(s, p)
		line := s[p:end]
		text := line[traceStampLen(line):]
		text = strings.TrimSpace(text[leadingMarker(text):])
		if text != "" && text[0] != '#' {
			break
		}
		p = end + 1
	}
	return p
}

// maxRemovedRun bounds the removed lines between an old value and the new one.
const maxRemovedRun = 16

// newSide masks the new value of a diff that replaces the value at p.
func (c *cliScan) newSide(from, p int) {
	if v, ok := addedValue(c.s, from, p); ok {
		c.argument(v, false)
	}
}

// addedValue returns the start of the new value of a diff: when the value at p,
// found after from on a later line, is on a removed line, the added line that
// replaces it holds a value too.
func addedValue(s string, from, p int) (int, bool) {
	nl := strings.LastIndexByte(s[from:min(p, len(s))], '\n')
	if nl < 0 {
		return 0, false
	}
	line := from + nl + 1
	for n := 0; n <= maxRemovedRun && line < len(s); n++ {
		k := line + traceStampLen(s[line:])
		switch {
		case k < len(s) && s[k] == '-':
			line = lineEndAt(s, line) + 1
		case n > 0 && k < len(s) && s[k] == '+':
			v := skipSpaces(s, k+1)
			if strings.HasPrefix(s[v:], "- ") {
				v = skipSpaces(s, v+2)
			}
			return v, true
		default:
			return 0, false
		}
	}
	return 0, false
}

// lineSide returns the diff marker of the line at p, or 0.
func lineSide(s string, p int) byte {
	p = min(p, len(s))
	p += traceStampLen(s[p:])
	if p < len(s) && (s[p] == '-' || s[p] == '+') {
		return s[p]
	}
	return 0
}
