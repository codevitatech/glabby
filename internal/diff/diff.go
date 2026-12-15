// Package diff parses unified diffs into terminal-safe lines and hunks.
package diff

import (
	"math"
	"strings"

	"gitlab.com/codevita-solutions/glabby/internal/textsafe"
)

const tabWidth = 4

// Kind classifies a line in a parsed unified diff.
type Kind uint8

const (
	// Context is an unchanged line or preamble text before the first hunk.
	Context Kind = iota
	// Add is an added line (+).
	Add
	// Del is a deleted line (-).
	Del
	// Header is a hunk header line (@@ ... @@).
	Header
	// Note is a diff metadata note such as "\ No newline at end of file".
	Note
)

// Line is one parsed, terminal-safe line of a unified diff.
type Line struct {
	Kind Kind
	Old  int
	New  int
	Text string
}

// Hunk locates a hunk header inside the parsed line slice.
type Hunk struct {
	Header string
	Start  int
}

// Parse splits a unified diff into terminal-safe lines and hunk locations.
// It never panics, caps line numbers at math.MaxInt32, starts numbering at 1
// for headers with unparsable or overflowing numbers, and keeps text before
// the first @@ header as unnumbered Context lines.
func Parse(text string) (lines []Line, hunks []Hunk) {
	text = trimTrailingNewline(text)
	if text == "" {
		return nil, nil
	}

	rawLines := strings.Split(text, "\n")
	lines = make([]Line, 0, len(rawLines))
	inHunk := false
	oldLine, newLine := 1, 1

	for _, raw := range rawLines {
		raw = strings.TrimSuffix(raw, "\r")
		if strings.HasPrefix(raw, "@@") {
			hdr := cleanLine(raw)
			hunks = append(hunks, Hunk{Header: hdr, Start: len(lines)})
			lines = append(lines, Line{Kind: Header, Text: hdr})
			oldLine, newLine = parseHunkHeader(raw)
			inHunk = true
			continue
		}
		if !inHunk {
			lines = append(lines, Line{Kind: Context, Text: cleanLine(raw)})
			continue
		}
		var line Line
		line, oldLine, newLine = parseHunkLine(raw, oldLine, newLine)
		lines = append(lines, line)
	}
	return lines, hunks
}

func trimTrailingNewline(text string) string {
	if strings.HasSuffix(text, "\r\n") {
		return text[:len(text)-2]
	}
	return strings.TrimSuffix(text, "\n")
}

func parseHunkLine(raw string, oldLine, newLine int) (Line, int, int) {
	if raw == "" {
		return Line{Kind: Context, Old: oldLine, New: newLine}, nextLineNum(oldLine), nextLineNum(newLine)
	}
	switch raw[0] {
	case '+':
		return Line{Kind: Add, New: newLine, Text: cleanLine(raw[1:])}, oldLine, nextLineNum(newLine)
	case '-':
		return Line{Kind: Del, Old: oldLine, Text: cleanLine(raw[1:])}, nextLineNum(oldLine), newLine
	case ' ':
		return Line{Kind: Context, Old: oldLine, New: newLine, Text: cleanLine(raw[1:])}, nextLineNum(oldLine), nextLineNum(newLine)
	case '\\':
		return Line{Kind: Note, Text: cleanLine(raw)}, oldLine, newLine
	default:
		return Line{Kind: Context, Old: oldLine, New: newLine, Text: cleanLine(raw)}, nextLineNum(oldLine), nextLineNum(newLine)
	}
}

func parseHunkHeader(raw string) (int, int) {
	rest := strings.TrimPrefix(raw, "@@")
	end := strings.Index(rest, "@@")
	if end < 0 {
		return 1, 1
	}
	fields := strings.Fields(rest[:end])
	if len(fields) != 2 || !strings.HasPrefix(fields[0], "-") || !strings.HasPrefix(fields[1], "+") {
		return 1, 1
	}
	oldStart, okOld := parseRangeStart(fields[0][1:])
	newStart, okNew := parseRangeStart(fields[1][1:])
	if !okOld || !okNew {
		return 1, 1
	}
	return oldStart, newStart
}

func parseRangeStart(s string) (int, bool) {
	startStr, countStr, hasComma := strings.Cut(s, ",")
	start, ok := parseUint31(startStr)
	if !ok {
		return 0, false
	}
	if hasComma {
		if _, ok := parseUint31(countStr); !ok {
			return 0, false
		}
	}
	if start == 0 {
		return 1, true
	}
	return start, true
}

func parseUint31(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := range len(s) {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := int(c - '0')
		if n > (math.MaxInt32-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}

func nextLineNum(n int) int {
	if n >= math.MaxInt32 {
		return math.MaxInt32
	}
	return n + 1
}

// cleanLine strips terminal escapes, control bytes, invalid UTF-8 and hidden
// Unicode characters, and expands tabs to four-column tab stops.
func cleanLine(s string) string {
	clean := textsafe.Clip(s)
	if !strings.ContainsRune(clean, '\t') && !strings.ContainsFunc(clean, textsafe.Hidden) {
		return clean
	}
	var b strings.Builder
	b.Grow(len(clean))
	col := 0
	for _, r := range clean {
		switch {
		case r == '\t':
			spaces := tabWidth - (col % tabWidth)
			for range spaces {
				b.WriteByte(' ')
			}
			col += spaces
		case textsafe.Hidden(r):
			continue
		default:
			b.WriteRune(r)
			col++
		}
	}
	return b.String()
}
