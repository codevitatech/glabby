package prompt

import "strings"

// The values of redact_cli.go.

// mask records s[start:end], unless it holds no value.
func (c *cliScan) mask(start, end int) {
	if end <= start {
		return
	}
	v := c.s[start:end]
	if v == c.marker || v == maskToken || isReference(v) {
		return
	}
	c.spans = append(c.spans, span{start, end})
	c.done = max(c.done, end)
}

// isReference reports whether v only names where a value comes from: $NAME or
// ${NAME} in upper case, or $(cat file).
func isReference(v string) bool {
	name, ok := strings.CutPrefix(v, "$")
	if !ok || name == "" {
		return false
	}
	if inner, ok := strings.CutPrefix(name, "("); ok {
		inner, closed := strings.CutSuffix(inner, ")")
		return closed && (strings.HasPrefix(inner, "cat ") || strings.HasPrefix(inner, "< ")) &&
			!strings.ContainsAny(inner[2:], "\"'`|;&()$<>")
	}
	if inner, ok := strings.CutPrefix(name, "{"); ok {
		if name, ok = strings.CutSuffix(inner, "}"); !ok {
			return false
		}
	}
	return isUpperName(name)
}

// isUpperName reports whether v is a variable name in upper case.
func isUpperName(v string) bool {
	for i := range len(v) {
		if ch := v[i]; ch != '_' && (ch < 'A' || ch > 'Z') && (i == 0 || ch < '0' || ch > '9') {
			return false
		}
	}
	return v != ""
}

// value masks the shell word at i that follows a long flag or a name, unless it
// is a flag itself. It returns where the word ends.
func (c *cliScan) value(i int, stopMeta bool) int {
	if i < len(c.s) && c.s[i] == '-' {
		return i
	}
	return c.argument(i, stopMeta)
}

// argument masks the shell word at i, which may start with "-", unless it is an
// operator or a placeholder.
func (c *cliScan) argument(i int, stopMeta bool) int {
	s := c.s
	if i >= len(s) || strings.IndexByte("|&;>),", s[i]) >= 0 || isPlaceholder(s[i:]) {
		return i
	}
	return c.glued(i, stopMeta)
}

// glued masks the shell word at i whatever it starts with, as in -px: a quoted
// string, or everything up to a blank. With stopMeta a pipe, ";" or "&" also
// ends the word. It returns where the word ends.
func (c *cliScan) glued(i int, stopMeta bool) int {
	s := c.s
	if i >= len(s) || strings.IndexByte(" \t\r\n", s[i]) >= 0 {
		return i
	}
	if i < c.done {
		return c.done
	}
	if n := backslashes(s, i); n > 0 && i+n < len(s) && s[i+n] == '"' {
		end, _ := closingQuote(s, i+n+1, n) // a string inside a string
		c.mask(i+n+1, end)
		return end
	}
	switch {
	case isQuote(s[i]):
		return c.quoted(i, stopMeta)
	case strings.HasPrefix(s[i:], "$'"):
		return c.ansiQuoted(i, stopMeta)
	case strings.HasPrefix(s[i:], "$("):
		return c.substitution(i, stopMeta)
	}
	end := wordEnd(s, i, stopMeta)
	c.mask(i, i+len(trimPunctuation(s[i:end])))
	c.continued(end)
	return end
}

// quoted masks the quoted word at i.
func (c *cliScan) quoted(i int, stopMeta bool) int {
	s := c.s
	end, closed := quoteClose(s, i)
	if !closed || endsWord(s, end+1) {
		c.mask(i+1, end)
		return end + 1
	}
	word := wordEnd(s, end+1, stopMeta) // "a"b is one word
	c.mask(i+1, word)
	return word
}

// ansiQuoted masks $'…', in which a backslash escapes a quote.
func (c *cliScan) ansiQuoted(i int, stopMeta bool) int {
	s := c.s
	end := i + 2
	for end < len(s) && s[end] != '\'' && s[end] != '\n' {
		if s[end] == '\\' && end+1 < len(s) && s[end+1] != '\n' {
			end++
		}
		end++
	}
	after := end
	if end < len(s) && s[end] == '\'' {
		after++
		if !endsWord(s, after) {
			after = wordEnd(s, after, stopMeta)
			end = after
		}
	}
	c.mask(i+2, end)
	return after
}

// substitution masks $(…), with what is written onto it.
func (c *cliScan) substitution(i int, stopMeta bool) int {
	s := c.s
	var end int
	window := s[i:min(len(s), i+maxCallLookAhead)]
	// A second "(" is unsure, so the whole line goes. The line end is only
	// searched then, and the mask reaches it: this stays linear.
	if j := strings.IndexAny(window, ")\n"); j >= 0 && window[j] == ')' && !strings.ContainsRune(window[2:j], '(') {
		end = i + j + 1
		if !endsWord(s, end) {
			end = wordEnd(s, end, stopMeta)
		}
	} else {
		end = lineEndAt(s, i)
	}
	c.mask(i, end)
	return end
}

// continued masks the rest of a word that a backslash at end continues on the
// next line: it has no blank in front.
func (c *cliScan) continued(end int) {
	s := c.s
	if end+1 >= len(s) || s[end] != '\\' || s[end+1] != '\n' && s[end+1] != '\r' {
		return
	}
	next := lineEndAt(s, end) + 1
	if next >= len(s) {
		return
	}
	next += traceStampLen(s[next:])
	if next < len(s) && !isBlank(s[next]) && s[next] != '-' && s[next] != '+' {
		c.mask(next, next+len(trimPunctuation(s[next:wordEnd(s, next, false)])))
	}
}

// maxQuotedValue bounds how far the closing quote of a value is searched on
// later lines.
const maxQuotedValue = 512

// quoteClose is quoteEnd, which also looks for the closing quote of "…" and
// '…' on the next lines. Only a quote that ends a word counts there.
func quoteClose(s string, i int) (int, bool) {
	end, closed := quoteEnd(s, i)
	if closed || s[i] == '`' {
		return end, closed
	}
	for j := end; j < min(len(s), end+maxQuotedValue); j++ {
		switch {
		case s[j] == '\\' && s[i] == '"':
			j++
		case s[j] == s[i]:
			if endsWord(s, j+1) {
				return j, true
			}
			return end, false
		}
	}
	return end, false
}

// trimPunctuation drops the separators that end a word, and the brackets that
// close something around it: the "}" of ${NAME} stays.
func trimPunctuation(v string) string {
	var extra [3]int // closing brackets without an opening one
	const opening, closing = "([{", ")]}"
	for k := range extra {
		extra[k] = strings.Count(v, closing[k:k+1]) - strings.Count(v, opening[k:k+1])
	}
	for v != "" {
		last := v[len(v)-1]
		if k := strings.IndexByte(closing, last); k >= 0 && extra[k] > 0 {
			extra[k]--
		} else if strings.IndexByte(";&|,", last) < 0 {
			break
		}
		v = v[:len(v)-1]
	}
	return v
}

// isPlaceholder reports whether rest starts with a redirect or is a name in
// angle brackets without digits, as help texts write it: <token>.
func isPlaceholder(rest string) bool {
	if rest[0] != '<' {
		return false
	}
	if len(rest) == 1 || rest[1] == ' ' || rest[1] == '<' {
		return true
	}
	for i := 1; i < min(len(rest), 64); i++ {
		switch ch := rest[i]; {
		case ch == '>':
			return endsWord(rest, i+1) || isQuote(rest[i+1])
		case !isIdentifierByte(ch) || ch >= '0' && ch <= '9':
			return false
		}
	}
	return false
}

// quoteEnd returns the quote that closes the one at i on the same line, or the
// end of the line.
func quoteEnd(s string, i int) (int, bool) {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			if q == '"' && j+1 < len(s) && s[j+1] != '\n' {
				j++
			}
		case q:
			return j, true
		case '\n':
			return trimCR(s, i+1, j), false
		}
	}
	return trimCR(s, i+1, len(s)), false
}

// endsWord reports whether a quote before i closes a word, or the string
// around the command.
func endsWord(s string, i int) bool {
	return i >= len(s) || strings.IndexByte(" \t\r\n,]})|;&>", s[i]) >= 0
}

// wordEnd returns the end of the unquoted shell word at i.
func wordEnd(s string, i int, stopMeta bool) int {
	for i < len(s) {
		switch ch := s[i]; ch {
		case ' ', '\t', '\r', '\n':
			return i
		case '|', ';', '&':
			if stopMeta {
				return i
			}
			i++
		case '\\':
			next, ends := pastBackslashes(s, i)
			if ends {
				return next
			}
			i = next
		case '"', '\'', '`':
			if endsWord(s, i+1) {
				return i
			}
			end, closed := quoteEnd(s, i)
			if !closed {
				return end
			}
			i = end + 1
		default:
			i++
		}
	}
	return len(s)
}

// pastBackslashes looks at the run of backslashes at i, once. It returns where
// the word goes on, or where it ends: before the backslash that continues the
// line, or before those that escape the quote around the command.
func pastBackslashes(s string, i int) (next int, ends bool) {
	n := backslashes(s, i)
	switch {
	case i+n < len(s) && s[i+n] == '"' && endsWord(s, i+n+1):
		return i, true
	case n%2 == 1 && i+n < len(s) && (s[i+n] == '\n' || s[i+n] == '\r'):
		return i + n - 1, true
	}
	return min(len(s), i+n+n%2), false
}
