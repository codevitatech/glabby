package prompt

import "strings"

// The strings of a list under a sensitive quoted key are secrets, those of
// nested lists too: {"passwords":["x","y"]}. An object in the list is read for
// sensitive keys with lists of their own. A list of names stays, as nothing
// sensitive stands over it.

// listFrame is an open "[" or "{"; hide says that the strings of a list are
// secrets.
type listFrame struct {
	object, hide bool
	// plain is the name of a bare "key" or "keys" over the list, whose harmless
	// strings stay.
	plain string
}

type listWalk struct {
	*olderScan
	open []listFrame
	// next says that the last key of an object is sensitive.
	next bool
	// lineStart is that of the walk; resumed that it went on into the added
	// lines of a diff.
	line    int
	resumed bool
	// ended is set where the text stops being a list.
	ended bool
}

// list walks the list that opens at i when a sensitive quoted key stands over
// it, once.
func (o *olderScan) list(i int) {
	if i < o.listDone {
		return
	}
	name, keyStart, ok := o.keyedList(i)
	if !ok {
		return
	}
	top := listFrame{hide: true}
	if !isQualifiedKey(o.s, keyStart) {
		top.plain = name
	}
	w := &listWalk{olderScan: o, open: []listFrame{top}, line: o.lineStart}
	j := i + 1
	for j < len(o.s) && len(w.open) > 0 && !w.ended {
		j = w.step(j)
	}
	o.listDone = j
}

// keyedList reports whether "key": stands before the "[" at i, also on an
// earlier line, and returns the name and where it starts.
func (o *olderScan) keyedList(i int) (string, int, bool) {
	s := o.s
	j := i
	for j > 0 {
		if n, ok := stampStart(s, j); ok {
			j = n
			continue
		}
		c := s[j-1]
		marker := (c == '+' || c == '-') && (j == 1 || s[j-2] == '\n')
		if !isBlank(c) && c != '\n' && c != '\r' && !marker {
			break
		}
		j--
	}
	if j == 0 || s[j-1] != ':' && s[j-1] != '=' {
		return "", 0, false
	}
	name, start, quoted, ok := keyBefore(s, j-1)
	// A backslash before the closing quote is escaped JSON, which has its own
	// rule for lists.
	return name, start, ok && quoted && !strings.HasSuffix(name, `\`) && o.rule.sensitive(name)
}

// stampStart returns where the line starts when only a trace stamp, with its
// diff marker and blanks, stands before j on it.
func stampStart(s string, j int) (int, bool) {
	low := max(0, j-maxStampedLine)
	k := strings.LastIndexByte(s[low:j], '\n')
	if k < 0 && low > 0 {
		return 0, false
	}
	start := low + k + 1
	n := traceStampLen(s[start:j])
	if n == 0 || strings.TrimLeft(s[start+n:j], " \t+-") != "" {
		return 0, false
	}
	return start, true
}

// maxStampedLine bounds a line that holds only a stamp and blanks.
const maxStampedLine = 64

// step looks at position i of the list and returns the next position.
func (w *listWalk) step(i int) int {
	s := w.s
	top := w.open[len(w.open)-1]
	switch c := s[i]; c {
	case '"', '\'':
		return w.text(i, top)
	case '[':
		// An object has no plain name, so its lists have none either.
		w.open = append(w.open, listFrame{hide: top.hide && !top.object || top.object && w.next, plain: top.plain})
	case '{':
		w.open = append(w.open, listFrame{object: true})
	case ']', '}':
		return w.close(i, c == '}')
	case '\n':
		w.line = i + 1
		w.ended = !isListLine(s, i+1)
	}
	return i + 1
}

// text reads the string that opens at i: a key, or a secret of the list.
func (w *listWalk) text(i int, top listFrame) int {
	s := w.s
	end := w.listQuote[strings.IndexByte(quoteKinds, s[i])].next(s, i+1)
	if end < 0 {
		end = len(s)
	}
	cut := end >= len(s) || s[end] != s[i]
	after := end
	if !cut {
		after = skipSpaces(s, end+1)
	}
	isKey := after < len(s) && s[after] == ':'
	switch {
	case isKey:
		w.next = top.object && w.rule.sensitive(s[i+1:end])
		if !top.object && !w.isBareKey(i, end) {
			w.open[len(w.open)-1].plain = ""
		}
	case top.hide:
		if cut || !isPlainKeyValue(top.plain, s[i+1:end]) {
			w.add(i+1, i+1+len(strings.TrimRight(s[i+1:end], "\r")))
		}
	case cut:
		w.ended = true // the quotes are not those of JSON
	}
	if cut {
		return end
	}
	return end + 1
}

// isBareKey reports whether the key in quotes at i is a bare "key" or "keys". In
// a list that never closed, or on the added line of a diff, any other key ends
// what the plain name allows, for good: "keys" does not speak for "passwords",
// and a list that was "passwords" stays hidden under its new name.
func (w *listWalk) isBareKey(i, end int) bool {
	return isPlainKeyValue(w.s[i+1:end], "") && !isQualifiedKey(w.s, i)
}

// close ends a list or an object; one that does not fit ends the walk. In a
// diff the removed and the added line may both close the list.
func (w *listWalk) close(i int, object bool) int {
	top := w.open[len(w.open)-1]
	if top.object != object {
		w.ended = true
		return i
	}
	w.open = w.open[:len(w.open)-1]
	line := w.line + traceStampLen(w.s[w.line:i])
	if len(w.open) == 0 && !w.resumed && w.s[line] == '-' {
		end := w.lineEnd.next(w.s, i)
		if next := end + 1; end >= 0 && isAddedLine(w.s[next:min(len(w.s), next+maxStampedLine)]) {
			w.open = append(w.open, top)
			w.resumed = true
			return next
		}
	}
	return i + 1
}

// isListLine reports whether the line at i can be part of a list: it starts
// like JSON or ends with a comma. A line of a log does not.
func isListLine(s string, i int) bool {
	end := lineEndAt(s, i)
	line := s[i:end]
	line = strings.Trim(line[traceStampLen(line):], " \t\r+-")
	if line == "" || strings.HasSuffix(line, ",") || strings.IndexByte("\"'[]{},#/0123456789", line[0]) >= 0 {
		return true
	}
	return strings.HasPrefix(line, "null") || strings.HasPrefix(line, "true") || strings.HasPrefix(line, "false")
}

// isAddedLine reports whether the line that starts head is an added one of a
// diff, behind a trace stamp.
func isAddedLine(head string) bool {
	return strings.HasPrefix(head[traceStampLen(head):], "+")
}
